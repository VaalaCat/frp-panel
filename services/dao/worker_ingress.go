package dao

import (
	"errors"
	"fmt"
	"reflect"
	"slices"

	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"gorm.io/gorm"
)

func (q *frpClientQueryImpl) ListWorkerIngresses(userInfo models.UserInfo, workerID string) ([]*models.FRPClientProxy, error) {
	if userInfo == nil || !userInfo.Valid() || workerID == "" {
		return nil, fmt.Errorf("invalid worker ingress query")
	}
	db := q.db().WithContext(requestDBContext(q.ctx))
	worker := &models.Worker{}
	if err := db.Where("id = ? AND tenant_id = ? AND user_id = ?", workerID, userInfo.GetTenantID(), userInfo.GetUserID()).First(worker).Error; err != nil {
		return nil, err
	}
	proxies := []*models.FRPClientProxy{}
	err := db.Model(&models.FRPClientProxy{}).Select("frp_client_proxies.*").
		Joins("JOIN frp_clients ON frp_clients.frp_client_id = frp_client_proxies.frp_client_id AND frp_clients.tenant_id = frp_client_proxies.tenant_id").
		Where("frp_client_proxies.worker_id = ? AND frp_clients.tenant_id = ? AND frp_clients.owner_user_id = ?", workerID, userInfo.GetTenantID(), userInfo.GetUserID()).
		Order("frp_client_proxies.frp_client_proxy_id ASC").Find(&proxies).Error
	return proxies, err
}

var ErrWorkerIngressExists error = &app.RespError{Code: pb.RespCode_RESP_CODE_CONFLICT, Message: "worker already has an ingress on this connector"}

// requireWorkerIngressFree 保证同一连接器上，这个 Worker 没有别的服务占着入口；proxyID 自己除外。
func requireWorkerIngressFree(tx *gorm.DB, tenantID int, clientID, workerID, proxyID string) error {
	var occupied int64
	if err := tx.Model(&models.FRPClientProxy{}).
		Where("tenant_id = ? AND frp_client_id = ? AND worker_id = ? AND frp_client_proxy_id <> ?", tenantID, clientID, workerID, proxyID).
		Count(&occupied).Error; err != nil {
		return err
	}
	if occupied > 0 {
		return ErrWorkerIngressExists
	}
	return nil
}

// CreateWorkerIngress 在同一 FRPClient 版本事务内创建或更新 Worker 的唯一入口。
func (m *frpClientMutationImpl) CreateWorkerIngress(userInfo models.UserInfo, workerID, clientID string, expectedVersion int64, proxy *models.FRPClientProxy) (*models.FRPClient, error) {
	if workerID == "" {
		return nil, fmt.Errorf("worker id is required")
	}
	if err := validateFRPClientProxy(proxy); err != nil {
		return nil, err
	}
	record := *proxy
	record.FRPClientID, record.WorkerID = clientID, &workerID
	client, err := m.mutateClientConfig(userInfo, clientID, expectedVersion, func(tx *gorm.DB) error {
		record.TenantID = userInfo.GetTenantID()
		if err := setWorkerIngressConfig(tx, userInfo, clientID, &record); err != nil {
			return err
		}
		existing := &models.FRPClientProxy{}
		err := tx.Where("tenant_id = ? AND frp_client_id = ? AND worker_id = ?", record.TenantID, clientID, workerID).First(existing).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return tx.Create(&record).Error
		}
		if err != nil {
			return err
		}
		record.FRPClientProxyID = existing.FRPClientProxyID
		if err := tx.Model(existing).Updates(map[string]any{
			"name": record.Name, "proxy_type": record.ProxyType, "typed_config": record.TypedConfig,
			"raw_config": record.RawConfig, "config_format": record.ConfigFormat,
		}).Error; err != nil {
			return err
		}
		return tx.Where("frp_client_proxy_id = ?", record.FRPClientProxyID).First(&record).Error
	})
	if err == nil {
		*proxy = record
	}
	return client, err
}

// setWorkerIngressConfig 用当前事务中的归属和 Agent 分配校验 Worker 后端。
func setWorkerIngressConfig(tx *gorm.DB, userInfo models.UserInfo, clientID string, proxy *models.FRPClientProxy) error {
	client := &models.FRPClient{}
	if err := tx.Where("tenant_id = ? AND owner_user_id = ? AND frp_client_id = ?", userInfo.GetTenantID(), userInfo.GetUserID(), clientID).First(client).Error; err != nil {
		return err
	}
	if client.AgentID == nil {
		return fmt.Errorf("worker ingress requires an agent-managed frp client")
	}
	worker := &models.Worker{}
	if err := tx.Model(&models.Worker{}).
		Joins("JOIN worker_agents ON worker_agents.worker_id = workers.id").
		Where("workers.id = ? AND workers.tenant_id = ? AND workers.user_id = ? AND worker_agents.agent_agent_id = ?",
			*proxy.WorkerID, userInfo.GetTenantID(), userInfo.GetUserID(), *client.AgentID).
		First(worker).Error; err != nil {
		return err
	}
	if len(proxy.RawConfig) > 0 {
		if proxy.ProxyType != "tcp" && proxy.ProxyType != "http" {
			return fmt.Errorf("worker ingress supports tcp or http proxies")
		}
		_, err := models.WorkerIngressSocketPath(worker)
		return err
	}
	return proxy.SetWorkerIngressConfig(worker)
}

// updateWorkerIngresses 在 Worker 的事务内维护入口，每个受影响的 Client 只增加一版。
func updateWorkerIngresses(tx *gorm.DB, userInfo models.UserInfo, worker *models.Worker, socketChanged bool) ([]*models.FRPClient, error) {
	var proxies []*models.FRPClientProxy
	if err := tx.Model(&models.FRPClientProxy{}).Select("frp_client_proxies.*").
		Joins("JOIN frp_clients ON frp_clients.frp_client_id = frp_client_proxies.frp_client_id AND frp_clients.tenant_id = frp_client_proxies.tenant_id").
		Where("frp_client_proxies.worker_id = ? AND frp_clients.tenant_id = ? AND frp_clients.owner_user_id = ?", worker.ID, userInfo.GetTenantID(), userInfo.GetUserID()).
		Order("frp_client_proxies.frp_client_id ASC").Find(&proxies).Error; err != nil {
		return nil, err
	}
	clients := make([]*models.FRPClient, 0, len(proxies))
	for _, proxy := range proxies {
		client := &models.FRPClient{}
		if err := tx.Where("frp_client_id = ? AND tenant_id = ? AND owner_user_id = ?", proxy.FRPClientID, userInfo.GetTenantID(), userInfo.GetUserID()).First(client).Error; err != nil {
			return nil, err
		}
		assigned := client.AgentID != nil && slices.ContainsFunc(worker.Agents, func(agent models.Agent) bool { return agent.AgentID == *client.AgentID })
		if !assigned {
			if slices.Contains(client.CommonConfig.Data().Start, proxy.Name) {
				return nil, fmt.Errorf("frp client start references removed worker ingress")
			}
			if err := tx.Delete(proxy).Error; err != nil {
				return nil, err
			}
		} else {
			if len(proxy.RawConfig) > 0 {
				if !socketChanged {
					continue
				}
				if _, err := models.WorkerIngressSocketPath(worker); err != nil {
					return nil, err
				}
			} else {
				previous := proxy.TypedConfig.Data()
				if err := setWorkerIngressConfig(tx, userInfo, client.FRPClientID, proxy); err != nil {
					return nil, err
				}
				if reflect.DeepEqual(previous, proxy.TypedConfig.Data()) {
					continue
				}
				if err := tx.Model(proxy).Update("typed_config", proxy.TypedConfig).Error; err != nil {
					return nil, err
				}
			}
		}
		// 同一 Worker/Client 的入口由唯一索引约束，因此这里不会重复增加版本。
		if err := tx.Model(client).Update("version", gorm.Expr("version + ?", 1)).Error; err != nil {
			return nil, err
		}
		saved, err := validateFRPClientAggregate(tx, userInfo, client.FRPClientID)
		if err != nil {
			return nil, err
		}
		clients = append(clients, saved)
	}
	return clients, nil
}
