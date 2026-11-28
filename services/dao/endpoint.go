package dao

import (
	"fmt"

	"github.com/VaalaCat/frp-panel/models"
	"gorm.io/gorm"
)

type EndpointQuery interface {
	GetEndpointByID(userInfo models.UserInfo, id uint) (endpoint *models.Endpoint, err error)
	ListEndpoints(userInfo models.UserInfo, page, pageSize int) (endpoints []*models.Endpoint, err error)
	CountEndpoints(userInfo models.UserInfo) (count int64, err error)
	ListEndpointsWithFilters(userInfo models.UserInfo, page, pageSize int, agentID string, wireguardID uint, keyword string) (endpoints []*models.Endpoint, err error)
	CountEndpointsWithFilters(userInfo models.UserInfo, agentID string, wireguardID uint, keyword string) (count int64, err error)
}

type EndpointMutation interface {
	CreateEndpoint(userInfo models.UserInfo, endpoint *models.EndpointEntity) (err error)
	UpdateEndpoint(userInfo models.UserInfo, id uint, endpoint *models.EndpointEntity) (err error)
	DeleteEndpoint(userInfo models.UserInfo, id uint) (err error)
}

type endpointQuery struct{ *queryImpl }
type endpointMutation struct{ *mutationImpl }

func newEndpointQuery(base *queryImpl) EndpointQuery          { return &endpointQuery{base} }
func newEndpointMutation(base *mutationImpl) EndpointMutation { return &endpointMutation{base} }

func ownedEndpointAssociation(userInfo models.UserInfo) func(*gorm.DB) *gorm.DB {
	return func(db *gorm.DB) *gorm.DB {
		return db.Where("user_id = ? AND tenant_id = ?", userInfo.GetUserID(), userInfo.GetTenantID())
	}
}

func (m *endpointMutation) CreateEndpoint(userInfo models.UserInfo, endpoint *models.EndpointEntity) error {
	if endpoint == nil {
		return fmt.Errorf("invalid endpoint entity")
	}
	if len(endpoint.Host) == 0 || endpoint.Port == 0 {
		return fmt.Errorf("invalid endpoint host or port")
	}
	endpoint.UserID = userInfo.GetUserID()
	endpoint.TenantID = userInfo.GetTenantID()
	db := m.ctx.GetApp().GetDBManager().GetDefaultDB()
	return db.Create(&models.Endpoint{EndpointEntity: endpoint}).Error
}

func (m *endpointMutation) UpdateEndpoint(userInfo models.UserInfo, id uint, endpoint *models.EndpointEntity) error {
	if id == 0 || endpoint == nil {
		return fmt.Errorf("invalid endpoint id or entity")
	}
	db := m.ctx.GetApp().GetDBManager().GetDefaultDB()
	// D-owner: Save() 全列覆盖,调用方若传入不含 user_id/tenant_id 的 entity 会把属主清零;
	// update 语义上不改属主(归属只在 create 时 stamp),故显式 Omit 这两列,保留库中既有值。
	// 归属校验:Save 前先按 user_id+tenant_id 过滤 First 一次,非归属者查不到、直接拒绝写入。
	var owned models.Endpoint
	if err := db.Where("user_id = ? AND tenant_id = ?", userInfo.GetUserID(), userInfo.GetTenantID()).
		Where(&models.Endpoint{Model: gorm.Model{ID: id}}).First(&owned).Error; err != nil {
		return err
	}
	endpoint.UserID, endpoint.TenantID = owned.UserID, owned.TenantID
	return db.Where(&models.Endpoint{
		Model: gorm.Model{ID: id},
	}).Omit("user_id", "tenant_id", "uuid").Save(&models.Endpoint{Model: gorm.Model{ID: id}, EndpointEntity: endpoint}).Error
}

func (m *endpointMutation) DeleteEndpoint(userInfo models.UserInfo, id uint) error {
	if id == 0 {
		return fmt.Errorf("invalid endpoint id")
	}
	db := m.ctx.GetApp().GetDBManager().GetDefaultDB()
	return db.Unscoped().Where("user_id = ? AND tenant_id = ?", userInfo.GetUserID(), userInfo.GetTenantID()).
		Where(&models.Endpoint{Model: gorm.Model{ID: id}}).Delete(&models.Endpoint{}).Error
}

func (q *endpointQuery) GetEndpointByID(userInfo models.UserInfo, id uint) (*models.Endpoint, error) {
	if id == 0 {
		return nil, fmt.Errorf("invalid endpoint id")
	}
	db := q.ctx.GetApp().GetDBManager().GetDefaultDB()
	var e models.Endpoint
	if err := db.Preload("WireGuard", ownedWireGuardAssociation(userInfo)).Where("user_id = ? AND tenant_id = ?", userInfo.GetUserID(), userInfo.GetTenantID()).
		Where(&models.Endpoint{Model: gorm.Model{ID: id}}).First(&e).Error; err != nil {
		return nil, err
	}
	return &e, nil
}

func (q *endpointQuery) ListEndpoints(userInfo models.UserInfo, page, pageSize int) ([]*models.Endpoint, error) {
	if page < 1 || pageSize < 1 {
		return nil, fmt.Errorf("invalid page or page size")
	}
	db := q.ctx.GetApp().GetDBManager().GetDefaultDB()
	var list []*models.Endpoint
	offset := (page - 1) * pageSize
	if err := db.Preload("WireGuard", ownedWireGuardAssociation(userInfo)).Where("user_id = ? AND tenant_id = ?", userInfo.GetUserID(), userInfo.GetTenantID()).
		Offset(offset).Limit(pageSize).Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

func (q *endpointQuery) CountEndpoints(userInfo models.UserInfo) (int64, error) {
	var count int64
	db := q.ctx.GetApp().GetDBManager().GetDefaultDB()
	if err := db.Model(&models.Endpoint{}).
		Where("user_id = ? AND tenant_id = ?", userInfo.GetUserID(), userInfo.GetTenantID()).
		Count(&count).Error; err != nil {
		return 0, err
	}
	return count, nil
}

// ListEndpointsWithFilters 根据 agentID / wireguardID / keyword 过滤端点
func (q *endpointQuery) ListEndpointsWithFilters(userInfo models.UserInfo, page, pageSize int, agentID string, wireguardID uint, keyword string) ([]*models.Endpoint, error) {
	if page < 1 || pageSize < 1 {
		return nil, fmt.Errorf("invalid page or page size")
	}
	db := q.ctx.GetApp().GetDBManager().GetDefaultDB()

	// 若指定 agentID，先校验归属
	if len(agentID) > 0 {
		if _, err := newAgentQuery(q.queryImpl).GetAgent(userInfo, agentID); err != nil {
			return nil, err
		}
	}

	var list []*models.Endpoint
	offset := (page - 1) * pageSize
	query := applyEndpointReadFilters(db.Model(&models.Endpoint{}), userInfo, agentID, wireguardID, keyword).
		Preload("WireGuard", ownedWireGuardAssociation(userInfo))
	if err := query.Offset(offset).Limit(pageSize).Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

func (q *endpointQuery) CountEndpointsWithFilters(userInfo models.UserInfo, agentID string, wireguardID uint, keyword string) (int64, error) {
	db := q.ctx.GetApp().GetDBManager().GetDefaultDB()

	if len(agentID) > 0 {
		if _, err := newAgentQuery(q.queryImpl).GetAgent(userInfo, agentID); err != nil {
			return 0, err
		}
	}

	var count int64
	query := applyEndpointReadFilters(db.Model(&models.Endpoint{}), userInfo, agentID, wireguardID, keyword)
	if err := query.Count(&count).Error; err != nil {
		return 0, err
	}
	return count, nil
}

func applyEndpointReadFilters(db *gorm.DB, userInfo models.UserInfo, agentID string, wireguardID uint, keyword string) *gorm.DB {
	db = db.Where("endpoints.user_id = ? AND endpoints.tenant_id = ?", userInfo.GetUserID(), userInfo.GetTenantID())
	if len(agentID) > 0 {
		db = db.Where("endpoints.agent_id = ?", agentID)
	}
	if wireguardID > 0 {
		db = db.Where("endpoints.wire_guard_id = ?", wireguardID)
	}
	if len(keyword) > 0 {
		// behavior change: keyword includes readable owner names and treats LIKE metacharacters as literal text.
		like := literalLikePattern(keyword)
		db = db.Where(`endpoints.host LIKE ? ESCAPE '!' OR endpoints.uri LIKE ? ESCAPE '!' OR endpoints.type LIKE ? ESCAPE '!' OR endpoints.agent_id LIKE ? ESCAPE '!' OR EXISTS (
			SELECT 1 FROM wireguards
			WHERE wireguards.id = endpoints.wire_guard_id
				AND wireguards.user_id = endpoints.user_id
				AND wireguards.tenant_id = endpoints.tenant_id
				AND wireguards.deleted_at IS NULL
				AND wireguards.display_name LIKE ? ESCAPE '!'
		)`, like, like, like, like, like)
	}
	return db
}
