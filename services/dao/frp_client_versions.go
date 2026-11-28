package dao

import (
	"fmt"
	"gorm.io/gorm"

	"github.com/VaalaCat/frp-panel/models"
)

// ListFRPClientVersions 返回已认证 Agent 的完整轻量版本清单。
func (q *frpClientQueryImpl) ListFRPClientVersions(agent *models.Agent) ([]*models.FRPClient, error) {
	if agent == nil || agent.AgentID == "" {
		return nil, fmt.Errorf("invalid agent frp client query")
	}
	clients := []*models.FRPClient{}
	err := q.db().WithContext(requestDBContext(q.ctx)).Select("frp_client_id", "version").
		Where("agent_id = ? AND tenant_id = ? AND owner_user_id = ?", agent.AgentID, agent.TenantID, agent.OwnerUserID).
		Order("frp_client_id ASC").Find(&clients).Error
	if err != nil {
		return nil, err
	}
	return clients, nil
}

func (q *frpClientQueryImpl) GetFRPClientForAgent(agent *models.Agent, id string) (*models.FRPClient, error) {
	if agent == nil || agent.AgentID == "" || id == "" {
		return nil, fmt.Errorf("invalid agent frp client query")
	}
	client := &models.FRPClient{}
	err := q.db().WithContext(requestDBContext(q.ctx)).
		Where("agent_id = ? AND tenant_id = ? AND owner_user_id = ? AND frp_client_id = ?", agent.AgentID, agent.TenantID, agent.OwnerUserID, id).
		First(client).Error
	if err != nil {
		return nil, err
	}
	return client, nil
}

// 同一读取事务取得父版本及全部成员，避免把不同提交的内容标为同一个目标版本。
func (q *frpClientQueryImpl) GetFRPClientTargetSnapshot(agent *models.Agent, id string) (*models.FRPClient, []*models.FRPClientProxy, []*models.FRPClientVisitor, error) {
	if agent == nil || agent.AgentID == "" || id == "" {
		return nil, nil, nil, fmt.Errorf("invalid agent frp client query")
	}
	client := &models.FRPClient{}
	proxies := []*models.FRPClientProxy{}
	visitors := []*models.FRPClientVisitor{}
	err := q.db().WithContext(requestDBContext(q.ctx)).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("agent_id = ? AND tenant_id = ? AND owner_user_id = ? AND frp_client_id = ?", agent.AgentID, agent.TenantID, agent.OwnerUserID, id).First(client).Error; err != nil {
			return err
		}
		if err := tx.Where("tenant_id = ? AND frp_client_id = ?", agent.TenantID, id).Order("frp_client_proxy_id ASC").Find(&proxies).Error; err != nil {
			return err
		}
		workerIDs := []string{}
		for _, proxy := range proxies {
			if proxy.WorkerID != nil && len(proxy.RawConfig) > 0 {
				workerIDs = append(workerIDs, *proxy.WorkerID)
			}
		}
		if len(workerIDs) > 0 {
			workers := []*models.Worker{}
			if err := tx.Select("workers.id", "workers.socket").Model(&models.Worker{}).
				Joins("JOIN worker_agents ON worker_agents.worker_id = workers.id").
				Where("workers.id IN ? AND workers.tenant_id = ? AND workers.user_id = ? AND worker_agents.agent_agent_id = ?", workerIDs, agent.TenantID, agent.OwnerUserID, agent.AgentID).
				Find(&workers).Error; err != nil {
				return err
			}
			byID := make(map[string]*models.Worker, len(workers))
			for _, worker := range workers {
				byID[worker.ID] = worker
			}
			for _, proxy := range proxies {
				if proxy.WorkerID == nil || len(proxy.RawConfig) == 0 {
					continue
				}
				proxy.WorkerTarget = byID[*proxy.WorkerID]
				if proxy.WorkerTarget == nil {
					return fmt.Errorf("worker proxy has no assigned target")
				}
			}
		}
		return tx.Where("tenant_id = ? AND frp_client_id = ?", agent.TenantID, id).Order("frp_client_visitor_id ASC").Find(&visitors).Error
	})
	if err != nil {
		return nil, nil, nil, err
	}
	return client, proxies, visitors, nil
}
