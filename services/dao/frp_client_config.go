package dao

import (
	"fmt"
	"slices"
	"strings"

	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/frpconfig"
	"github.com/VaalaCat/frp-panel/utils"
	v1 "github.com/fatedier/frp/pkg/config/v1"
	"gorm.io/datatypes"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type FRPClientProxyFilter struct {
	ServiceOnly bool
	ServerID    string
	ServerIDs   []string
	ClientID    string
	AgentIDs    []string
	ProxyType   string
	WorkerID    string
	Keyword     string
	Page        int
	PageSize    int
	Sort        *pb.ListSort
}

var frpClientProxySortColumns = sortColumns{
	"name":    "LOWER(frp_client_proxies.name)",
	"node":    frpClientNodeNameSQL,
	"gateway": frpClientGatewayNameSQL,
}

type FRPClientConfigQuery interface {
	GetFRPClientProxySnapshot(models.UserInfo, string, string) (*models.FRPClientProxy, *models.FRPClient, error)
	SearchFRPClientProxies(userInfo models.UserInfo, filter FRPClientProxyFilter) (proxies []*models.FRPClientProxy, total int64, err error)
	ListWorkerIngresses(userInfo models.UserInfo, workerID string) (proxies []*models.FRPClientProxy, err error)
	GetFRPClientProxy(userInfo models.UserInfo, clientID, proxyID string) (proxy *models.FRPClientProxy, err error)
	ListFRPClientProxies(userInfo models.UserInfo, clientID string) (proxies []*models.FRPClientProxy, err error)
	GetFRPClientVisitor(userInfo models.UserInfo, clientID, visitorID string) (visitor *models.FRPClientVisitor, err error)
	ListFRPClientVisitors(userInfo models.UserInfo, clientID string) (visitors []*models.FRPClientVisitor, err error)
}

type FRPClientConfigMutation interface {
	UpdateFRPClientProxyPublicURL(models.UserInfo, string, string, int64, string) (*models.FRPClientProxy, *models.FRPClient, error)
	CreateWorkerIngress(userInfo models.UserInfo, workerID, clientID string, expectedVersion int64, proxy *models.FRPClientProxy) (client *models.FRPClient, err error)
	UpdateFRPClientCommonConfig(userInfo models.UserInfo, clientID string, expectedVersion int64, common v1.ClientCommonConfig) (client *models.FRPClient, err error)
	CreateFRPClientProxy(userInfo models.UserInfo, clientID string, expectedVersion int64, proxy *models.FRPClientProxy) (client *models.FRPClient, err error)
	UpdateFRPClientProxy(userInfo models.UserInfo, clientID string, expectedVersion int64, proxy *models.FRPClientProxy, publicURL *string) (client *models.FRPClient, err error)
	DeleteFRPClientProxy(userInfo models.UserInfo, clientID, proxyID string, expectedVersion int64) (client *models.FRPClient, err error)
	CreateFRPClientVisitor(userInfo models.UserInfo, clientID string, expectedVersion int64, visitor *models.FRPClientVisitor) (client *models.FRPClient, err error)
	UpdateFRPClientVisitor(userInfo models.UserInfo, clientID string, expectedVersion int64, visitor *models.FRPClientVisitor) (client *models.FRPClient, err error)
	DeleteFRPClientVisitor(userInfo models.UserInfo, clientID, visitorID string, expectedVersion int64) (client *models.FRPClient, err error)
}

type FRPServerConfigMutation interface {
	UpdateFRPServerStructuredConfig(userInfo models.UserInfo, serverID string, expectedVersion int64, config v1.ServerConfig) (server *models.FRPServer, err error)
}

func (q *frpClientQueryImpl) GetFRPClientProxy(userInfo models.UserInfo, clientID, proxyID string) (*models.FRPClientProxy, error) {
	if err := validateFRPClientConfigQuery(userInfo, clientID); err != nil || proxyID == "" {
		if err == nil {
			err = fmt.Errorf("frp client proxy id is required")
		}
		return nil, err
	}
	db := q.db().WithContext(requestDBContext(q.ctx))
	if err := requireOwnedFRPClient(db, userInfo, clientID); err != nil {
		return nil, err
	}
	proxy := &models.FRPClientProxy{}
	if err := db.Where("tenant_id = ? AND frp_client_id = ? AND frp_client_proxy_id = ?", userInfo.GetTenantID(), clientID, proxyID).First(proxy).Error; err != nil {
		return nil, err
	}
	return proxy, nil
}

// 显式父接口也返回同一读事务中的配置与父版本，供编辑 CAS 使用。
func (q *frpClientQueryImpl) GetFRPClientProxySnapshot(user models.UserInfo, parentID, id string) (*models.FRPClientProxy, *models.FRPClient, error) {
	if err := validateFRPClientConfigQuery(user, parentID); err != nil {
		return nil, nil, err
	}
	proxy, client := &models.FRPClientProxy{}, &models.FRPClient{}
	err := q.db().WithContext(requestDBContext(q.ctx)).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("tenant_id = ? AND owner_user_id = ? AND frp_client_id = ?", user.GetTenantID(), user.GetUserID(), parentID).First(client).Error; err != nil {
			return err
		}
		return tx.Where("tenant_id = ? AND frp_client_id = ? AND frp_client_proxy_id = ?", user.GetTenantID(), parentID, id).First(proxy).Error
	})
	if err != nil {
		return nil, nil, err
	}
	return proxy, client, nil
}

func (q *frpClientQueryImpl) ListFRPClientProxies(userInfo models.UserInfo, clientID string) ([]*models.FRPClientProxy, error) {
	if err := validateFRPClientConfigQuery(userInfo, clientID); err != nil {
		return nil, err
	}
	db := q.db().WithContext(requestDBContext(q.ctx))
	if err := requireOwnedFRPClient(db, userInfo, clientID); err != nil {
		return nil, err
	}
	proxies := []*models.FRPClientProxy{}
	if err := db.Where("tenant_id = ? AND frp_client_id = ?", userInfo.GetTenantID(), clientID).Order("frp_client_proxy_id ASC").Find(&proxies).Error; err != nil {
		return nil, err
	}
	return proxies, nil
}

// SearchFRPClientProxies 从父 Client 的 owner/tenant 关系检索代理，分页与 total 使用相同条件。
func (q *frpClientQueryImpl) SearchFRPClientProxies(userInfo models.UserInfo, filter FRPClientProxyFilter) ([]*models.FRPClientProxy, int64, error) {
	if userInfo == nil || !userInfo.Valid() || filter.Page < 0 || filter.PageSize < 0 || filter.PageSize > 100 {
		return nil, 0, fmt.Errorf("invalid frp client proxy list request")
	}
	if filter.Page == 0 {
		filter.Page = 1
	}
	if filter.PageSize == 0 {
		filter.PageSize = 20
	}
	db := q.db().WithContext(requestDBContext(q.ctx))
	if filter.ClientID != "" {
		if err := requireOwnedFRPClient(db, userInfo, filter.ClientID); err != nil {
			return nil, 0, err
		}
	}
	serverIDs := slices.Clone(filter.ServerIDs)
	if filter.ServerID != "" {
		serverIDs = append(serverIDs, filter.ServerID)
	}
	slices.Sort(serverIDs)
	serverIDs = slices.Compact(serverIDs)
	if len(serverIDs) > 0 {
		var owned int64
		if err := db.Model(&models.FRPServer{}).Where("tenant_id = ? AND owner_user_id = ? AND frp_server_id IN ?", userInfo.GetTenantID(), userInfo.GetUserID(), serverIDs).Count(&owned).Error; err != nil {
			return nil, 0, err
		}
		if owned != int64(len(serverIDs)) {
			return nil, 0, gorm.ErrRecordNotFound
		}
	}
	if filter.WorkerID != "" {
		if err := db.Where("id = ? AND tenant_id = ? AND user_id = ?", filter.WorkerID, userInfo.GetTenantID(), userInfo.GetUserID()).First(&models.Worker{}).Error; err != nil {
			return nil, 0, err
		}
	}
	db = db.Model(&models.FRPClientProxy{}).
		Joins("JOIN frp_clients ON frp_clients.frp_client_id = frp_client_proxies.frp_client_id AND frp_clients.tenant_id = frp_client_proxies.tenant_id").
		Where("frp_clients.tenant_id = ? AND frp_clients.owner_user_id = ?", userInfo.GetTenantID(), userInfo.GetUserID())
	if filter.ClientID != "" {
		db = db.Where("frp_clients.frp_client_id = ?", filter.ClientID)
	}
	if filter.ServiceOnly {
		db = db.Scopes(structuredFRPServices)
	}
	if len(serverIDs) > 0 {
		db = db.Where("frp_clients.frp_server_id IN ?", serverIDs)
	}
	if len(filter.AgentIDs) > 0 {
		db = db.Where("frp_clients.agent_id IN ?", filter.AgentIDs)
	}
	if filter.ProxyType != "" {
		db = db.Where("frp_client_proxies.proxy_type = ?", filter.ProxyType)
	}
	if filter.WorkerID != "" {
		db = db.Where("frp_client_proxies.worker_id = ?", filter.WorkerID)
	}
	if filter.Keyword != "" {
		db = db.Where("frp_client_proxies.name LIKE ? ESCAPE '!'", literalLikePattern(filter.Keyword))
	}
	var total int64
	if err := db.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	db, err := applyListSort(db, filter.Sort, frpClientProxySortColumns, "LOWER(frp_client_proxies.name)", "frp_client_proxies.frp_client_proxy_id")
	if err != nil {
		return nil, 0, err
	}
	proxies := []*models.FRPClientProxy{}
	if err := db.Select("frp_client_proxies.*").Offset((filter.Page - 1) * filter.PageSize).Limit(filter.PageSize).Find(&proxies).Error; err != nil {
		return nil, 0, err
	}
	return proxies, total, nil
}

func (q *frpClientQueryImpl) GetFRPClientVisitor(userInfo models.UserInfo, clientID, visitorID string) (*models.FRPClientVisitor, error) {
	if err := validateFRPClientConfigQuery(userInfo, clientID); err != nil || visitorID == "" {
		if err == nil {
			err = fmt.Errorf("frp client visitor id is required")
		}
		return nil, err
	}
	db := q.db().WithContext(requestDBContext(q.ctx))
	if err := requireOwnedFRPClient(db, userInfo, clientID); err != nil {
		return nil, err
	}
	visitor := &models.FRPClientVisitor{}
	if err := db.Where("tenant_id = ? AND frp_client_id = ? AND frp_client_visitor_id = ?", userInfo.GetTenantID(), clientID, visitorID).First(visitor).Error; err != nil {
		return nil, err
	}
	return visitor, nil
}

func (q *frpClientQueryImpl) ListFRPClientVisitors(userInfo models.UserInfo, clientID string) ([]*models.FRPClientVisitor, error) {
	if err := validateFRPClientConfigQuery(userInfo, clientID); err != nil {
		return nil, err
	}
	db := q.db().WithContext(requestDBContext(q.ctx))
	if err := requireOwnedFRPClient(db, userInfo, clientID); err != nil {
		return nil, err
	}
	visitors := []*models.FRPClientVisitor{}
	if err := db.Where("tenant_id = ? AND frp_client_id = ?", userInfo.GetTenantID(), clientID).Order("frp_client_visitor_id ASC").Find(&visitors).Error; err != nil {
		return nil, err
	}
	return visitors, nil
}

func (m *frpClientMutationImpl) UpdateFRPClientCommonConfig(userInfo models.UserInfo, clientID string, expectedVersion int64, common v1.ClientCommonConfig) (*models.FRPClient, error) {
	copied, _, _, err := utils.CloneClientConfig(&common, nil, nil)
	if err != nil {
		return nil, err
	}
	return m.mutateClientConfig(userInfo, clientID, expectedVersion, func(tx *gorm.DB) error {
		return tx.Model(&models.FRPClient{}).Where("tenant_id = ? AND owner_user_id = ? AND frp_client_id = ?", userInfo.GetTenantID(), userInfo.GetUserID(), clientID).
			Update("common_config", datatypes.NewJSONType(*copied)).Error
	})
}

func (m *frpClientMutationImpl) CreateFRPClientProxy(userInfo models.UserInfo, clientID string, expectedVersion int64, proxy *models.FRPClientProxy) (*models.FRPClient, error) {
	if err := validateFRPClientProxy(proxy); err != nil {
		return nil, err
	}
	if err := frpconfig.ValidateServiceAccessURL(proxy.PublicURL, proxy.ProxyType); err != nil {
		return nil, err
	}
	if proxy.WorkerID != nil {
		return nil, fmt.Errorf("worker proxy must be created through worker ingress")
	}
	record := *proxy
	record.FRPClientID = clientID
	client, err := m.mutateClientConfig(userInfo, clientID, expectedVersion, func(tx *gorm.DB) error {
		record.TenantID = userInfo.GetTenantID()
		parent := &models.FRPClient{}
		if err := tx.Where("tenant_id = ? AND frp_client_id = ?", record.TenantID, clientID).First(parent).Error; err != nil {
			return err
		}
		if err := validateServiceListeners(tx, userInfo, &record, parent); err != nil {
			return err
		}
		return tx.Create(&record).Error
	})
	if err == nil {
		*proxy = record
	}
	return client, err
}

// 公网访问地址由平台管理，事务只更新代理元数据，不推进 FRPC 运行版本。
func (m *frpClientMutationImpl) UpdateFRPClientProxyPublicURL(user models.UserInfo, clientID, proxyID string, expectedVersion int64, publicURL string) (*models.FRPClientProxy, *models.FRPClient, error) {
	if err := validateFRPClientConfigQuery(user, clientID); err != nil {
		return nil, nil, err
	}
	if proxyID == "" || expectedVersion < 1 {
		return nil, nil, fmt.Errorf("proxy identity and version are required")
	}
	proxy, client := &models.FRPClientProxy{}, &models.FRPClient{}
	err := m.ctx.GetApp().GetDBManager().GetDefaultDB().WithContext(requestDBContext(m.ctx)).Transaction(func(tx *gorm.DB) error {
		// 与运行配置修改按相同的父行顺序互斥，保留编辑时的身份与版本校验。
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("tenant_id = ? AND owner_user_id = ? AND frp_client_id = ?", user.GetTenantID(), user.GetUserID(), clientID).First(client).Error; err != nil {
			return err
		}
		if client.Version != expectedVersion {
			return ErrFRPClientVersionConflict
		}
		if err := tx.Where("tenant_id = ? AND frp_client_id = ? AND frp_client_proxy_id = ?", user.GetTenantID(), clientID, proxyID).First(proxy).Error; err != nil {
			return err
		}
		if err := frpconfig.ValidateServiceAccessURL(publicURL, proxy.ProxyType); err != nil {
			return err
		}
		if err := tx.Model(proxy).Update("public_url", publicURL).Error; err != nil {
			return err
		}
		proxy.PublicURL = publicURL
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	return proxy, client, nil
}

func (m *frpClientMutationImpl) UpdateFRPClientProxy(userInfo models.UserInfo, clientID string, expectedVersion int64, proxy *models.FRPClientProxy, publicURL *string) (*models.FRPClient, error) {
	if err := validateFRPClientProxy(proxy); err != nil {
		return nil, err
	}
	record := *proxy
	record.FRPClientID = clientID
	client, err := m.mutateClientConfig(userInfo, clientID, expectedVersion, func(tx *gorm.DB) error {
		record.TenantID = userInfo.GetTenantID()
		existing := &models.FRPClientProxy{}
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("tenant_id = ? AND frp_client_id = ? AND frp_client_proxy_id = ?", record.TenantID, clientID, record.FRPClientProxyID).First(existing).Error; err != nil {
			return err
		}
		record.PublicURL = existing.PublicURL
		if publicURL != nil {
			record.PublicURL = *publicURL
		}
		if err := frpconfig.ValidateServiceAccessURL(record.PublicURL, record.ProxyType); err != nil {
			return err
		}
		// 关联只在 ingress 创建时写入，配置编辑沿用已有 Worker。
		record.WorkerID = existing.WorkerID
		if record.WorkerID != nil {
			if err := setWorkerIngressConfig(tx, userInfo, clientID, &record); err != nil {
				return err
			}
		}
		parent := &models.FRPClient{}
		if err := tx.Where("tenant_id = ? AND frp_client_id = ?", record.TenantID, clientID).First(parent).Error; err != nil {
			return err
		}
		if err := validateServiceListeners(tx, userInfo, &record, parent); err != nil {
			return err
		}
		updates := map[string]any{
			"name": record.Name, "proxy_type": record.ProxyType, "typed_config": record.TypedConfig, "stopped": record.Stopped,
			"raw_config": record.RawConfig, "config_format": record.ConfigFormat,
		}
		if publicURL != nil {
			updates["public_url"] = record.PublicURL
		}
		if err := tx.Model(existing).Updates(updates).Error; err != nil {
			return err
		}
		return tx.Where("frp_client_proxy_id = ?", record.FRPClientProxyID).First(&record).Error
	})
	if err == nil {
		*proxy = record
	}
	return client, err
}

func (m *frpClientMutationImpl) DeleteFRPClientProxy(userInfo models.UserInfo, clientID, proxyID string, expectedVersion int64) (*models.FRPClient, error) {
	if proxyID == "" {
		return nil, fmt.Errorf("frp client proxy id is required")
	}
	return m.mutateClientConfig(userInfo, clientID, expectedVersion, func(tx *gorm.DB) error {
		result := tx.Where("tenant_id = ? AND frp_client_id = ? AND frp_client_proxy_id = ?", userInfo.GetTenantID(), clientID, proxyID).
			Delete(&models.FRPClientProxy{})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return gorm.ErrRecordNotFound
		}
		return nil
	})
}

func (m *frpClientMutationImpl) CreateFRPClientVisitor(userInfo models.UserInfo, clientID string, expectedVersion int64, visitor *models.FRPClientVisitor) (*models.FRPClient, error) {
	if err := validateFRPClientVisitor(visitor); err != nil {
		return nil, err
	}
	record := *visitor
	record.FRPClientID = clientID
	client, err := m.mutateClientConfig(userInfo, clientID, expectedVersion, func(tx *gorm.DB) error {
		record.TenantID = userInfo.GetTenantID()
		return tx.Create(&record).Error
	})
	if err == nil {
		*visitor = record
	}
	return client, err
}

func (m *frpClientMutationImpl) UpdateFRPClientVisitor(userInfo models.UserInfo, clientID string, expectedVersion int64, visitor *models.FRPClientVisitor) (*models.FRPClient, error) {
	if err := validateFRPClientVisitor(visitor); err != nil {
		return nil, err
	}
	record := *visitor
	record.FRPClientID = clientID
	return m.mutateClientConfig(userInfo, clientID, expectedVersion, func(tx *gorm.DB) error {
		record.TenantID = userInfo.GetTenantID()
		result := tx.Model(&models.FRPClientVisitor{}).
			Where("tenant_id = ? AND frp_client_id = ? AND frp_client_visitor_id = ?", record.TenantID, clientID, record.FRPClientVisitorID).
			Updates(map[string]any{"name": record.Name, "visitor_type": record.VisitorType, "typed_config": record.TypedConfig})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return gorm.ErrRecordNotFound
		}
		return nil
	})
}

func (m *frpClientMutationImpl) DeleteFRPClientVisitor(userInfo models.UserInfo, clientID, visitorID string, expectedVersion int64) (*models.FRPClient, error) {
	if visitorID == "" {
		return nil, fmt.Errorf("frp client visitor id is required")
	}
	return m.mutateClientConfig(userInfo, clientID, expectedVersion, func(tx *gorm.DB) error {
		result := tx.Where("tenant_id = ? AND frp_client_id = ? AND frp_client_visitor_id = ?", userInfo.GetTenantID(), clientID, visitorID).
			Delete(&models.FRPClientVisitor{})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return gorm.ErrRecordNotFound
		}
		return nil
	})
}

func (m *frpClientMutationImpl) mutateClientConfig(userInfo models.UserInfo, clientID string, expectedVersion int64, mutate func(*gorm.DB) error) (*models.FRPClient, error) {
	if userInfo == nil || !userInfo.Valid() || clientID == "" || expectedVersion < 1 {
		return nil, fmt.Errorf("invalid structured frp client update")
	}
	db := m.ctx.GetApp().GetDBManager().GetDefaultDB().WithContext(requestDBContext(m.ctx))
	var client *models.FRPClient
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := advanceStructuredFRPClientVersion(tx, userInfo, clientID, expectedVersion); err != nil {
			return err
		}
		if err := mutate(tx); err != nil {
			return err
		}
		var err error
		client, err = validateFRPClientAggregate(tx, userInfo, clientID)
		return err
	})
	return client, err
}

func (m *frpServerMutationImpl) UpdateFRPServerStructuredConfig(userInfo models.UserInfo, serverID string, expectedVersion int64, config v1.ServerConfig) (*models.FRPServer, error) {
	if userInfo == nil || !userInfo.Valid() || serverID == "" || expectedVersion < 1 {
		return nil, fmt.Errorf("invalid structured frp server update")
	}
	result := frpconfig.ValidateServer(config)
	if !result.Valid {
		return nil, fmt.Errorf("invalid frp server config: %v", result.Errors)
	}
	copied, err := utils.CloneServerConfig(&config)
	if err != nil {
		return nil, err
	}
	db := m.ctx.GetApp().GetDBManager().GetDefaultDB().WithContext(requestDBContext(m.ctx))
	server := &models.FRPServer{}
	err = db.Transaction(func(tx *gorm.DB) error {
		update := tx.Model(&models.FRPServer{}).
			Where("tenant_id = ? AND owner_user_id = ? AND frp_server_id = ? AND config_mode = ? AND version = ?", userInfo.GetTenantID(), userInfo.GetUserID(), serverID, models.FRPConfigModeStructured, expectedVersion).
			Updates(map[string]any{"server_config": datatypes.NewJSONType(*copied), "version": expectedVersion + 1})
		if update.Error != nil {
			return update.Error
		}
		if update.RowsAffected == 0 {
			return classifyFRPServerConfigUpdate(tx, userInfo, serverID)
		}
		return tx.Where("tenant_id = ? AND owner_user_id = ? AND frp_server_id = ?", userInfo.GetTenantID(), userInfo.GetUserID(), serverID).First(server).Error
	})
	if err != nil {
		return nil, err
	}
	return server, nil
}

func advanceStructuredFRPClientVersion(tx *gorm.DB, userInfo models.UserInfo, clientID string, expectedVersion int64) error {
	update := tx.Model(&models.FRPClient{}).
		Where("tenant_id = ? AND owner_user_id = ? AND frp_client_id = ? AND config_mode = ? AND version = ?", userInfo.GetTenantID(), userInfo.GetUserID(), clientID, models.FRPConfigModeStructured, expectedVersion).
		Update("version", expectedVersion+1)
	if update.Error != nil {
		return update.Error
	}
	if update.RowsAffected != 0 {
		return nil
	}
	client := &models.FRPClient{}
	if err := tx.Select("config_mode", "version").Where("tenant_id = ? AND owner_user_id = ? AND frp_client_id = ?", userInfo.GetTenantID(), userInfo.GetUserID(), clientID).First(client).Error; err != nil {
		return err
	}
	if client.ConfigMode != models.FRPConfigModeStructured {
		return fmt.Errorf("frp client is not structured")
	}
	return ErrFRPClientVersionConflict
}

func classifyFRPServerConfigUpdate(tx *gorm.DB, userInfo models.UserInfo, serverID string) error {
	server := &models.FRPServer{}
	if err := tx.Select("config_mode", "version").Where("tenant_id = ? AND owner_user_id = ? AND frp_server_id = ?", userInfo.GetTenantID(), userInfo.GetUserID(), serverID).First(server).Error; err != nil {
		return err
	}
	if server.ConfigMode != models.FRPConfigModeStructured {
		return fmt.Errorf("frp server is not structured")
	}
	return ErrFRPServerVersionConflict
}

func validateFRPClientAggregate(tx *gorm.DB, userInfo models.UserInfo, clientID string) (*models.FRPClient, error) {

	client := &models.FRPClient{}
	if err := tx.Where("tenant_id = ? AND owner_user_id = ? AND frp_client_id = ?", userInfo.GetTenantID(), userInfo.GetUserID(), clientID).First(client).Error; err != nil {
		return nil, err
	}
	proxies := []*models.FRPClientProxy{}
	if err := tx.Where("tenant_id = ? AND frp_client_id = ?", userInfo.GetTenantID(), clientID).Find(&proxies).Error; err != nil {
		return nil, err
	}
	visitors := []*models.FRPClientVisitor{}
	if err := tx.Where("tenant_id = ? AND frp_client_id = ?", userInfo.GetTenantID(), clientID).Find(&visitors).Error; err != nil {
		return nil, err
	}
	legacy := make([]*models.FRPClientProxy, 0, len(proxies))
	names := make(map[string]bool, len(proxies)+len(visitors))
	legacyNames := make(map[string]bool, len(proxies)+len(visitors))
	for _, proxy := range proxies {
		names[proxy.Name] = true
		if len(proxy.RawConfig) > 0 {
			if err := validateFRPClientProxy(proxy); err != nil {
				return nil, err
			}
		} else {
			legacy = append(legacy, proxy)
			legacyNames[proxy.Name] = true
		}
	}
	for _, visitor := range visitors {
		names[visitor.Name] = true
		legacyNames[visitor.Name] = true
	}
	common := client.CommonConfig.Data()
	start := make([]string, 0, len(common.Start))
	for _, name := range common.Start {
		if !names[name] {
			continue
		}
		if legacyNames[name] {
			start = append(start, name)
		}
	}
	if len(legacy) != len(proxies) || len(start) != len(common.Start) {
		common.Start = start
		checked := *client
		checked.CommonConfig = datatypes.NewJSONType(common)
		_, err := frpconfig.ClientConfigFromModels(&checked, legacy, visitors)
		return client, err
	}
	_, err := frpconfig.ClientConfigFromModels(client, proxies, visitors)
	return client, err
}

func validateFRPClientProxy(proxy *models.FRPClientProxy) error {
	if proxy == nil || proxy.FRPClientProxyID == "" {
		return fmt.Errorf("invalid frp client proxy")
	}
	if len(proxy.RawConfig) > 0 {
		inspection := frpconfig.InspectProxySource(frpconfig.ProxySource{Raw: proxy.RawConfig, Format: proxy.ConfigFormat})
		if len(inspection.Validation.BlockingErrors) > 0 {
			return fmt.Errorf("invalid proxy source: %s", strings.Join(inspection.Validation.BlockingErrors, "; "))
		}
		if proxy.Name != inspection.Name || proxy.ProxyType != inspection.ProxyType {
			return fmt.Errorf("frp client proxy name or type does not match source")
		}
		if proxy.TypedConfig.Data().Configurer() != nil {
			return fmt.Errorf("proxy source cannot have a second typed config")
		}
		return nil
	}
	config, err := models.NewFRPClientProxyConfig(proxy.TypedConfig.Data().Configurer())
	if err != nil {
		return err
	}
	if proxy.Name != config.Name() || proxy.ProxyType != config.Type() {
		return fmt.Errorf("frp client proxy name or type does not match typed config")
	}
	return nil
}

func validateFRPClientVisitor(visitor *models.FRPClientVisitor) error {
	if visitor == nil || visitor.FRPClientVisitorID == "" {
		return fmt.Errorf("invalid frp client visitor")
	}
	config, err := models.NewFRPClientVisitorConfig(visitor.TypedConfig.Data().Configurer())
	if err != nil {
		return err
	}
	if visitor.Name != config.Name() || visitor.VisitorType != config.Type() {
		return fmt.Errorf("frp client visitor name or type does not match typed config")
	}
	return nil
}

func validateFRPClientConfigQuery(userInfo models.UserInfo, clientID string) error {
	if userInfo == nil || !userInfo.Valid() || clientID == "" {
		return fmt.Errorf("invalid frp client config query")
	}
	return nil
}

func requireOwnedFRPClient(db *gorm.DB, userInfo models.UserInfo, clientID string) error {
	return db.Select("frp_client_id").Where("tenant_id = ? AND owner_user_id = ? AND frp_client_id = ?", userInfo.GetTenantID(), userInfo.GetUserID(), clientID).
		First(&models.FRPClient{}).Error
}
