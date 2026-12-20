package dao

import (
	"fmt"
	"time"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type AgentQuery interface {
	GetAgent(models.UserInfo, string) (*models.Agent, error)
	// FindAgentsByName 读取当前账户下最多两个同名节点。
	FindAgentsByName(user models.UserInfo, name string) ([]models.Agent, error)
	// ListExpiredEphemeralAgents 读取过期临时节点的身份、归属和版本。
	ListExpiredEphemeralAgents(before time.Time) ([]models.Agent, error)
	ListAgents(user models.UserInfo, page, size int, keyword string, includeHidden bool, sort *pb.ListSort) ([]*models.Agent, int64, error)
	GetAgentForAuthentication(string) (*models.Agent, error)
	// GetAgentAdvertisedEndpoints 批量读取节点已授权的通告端点。
	GetAgentAdvertisedEndpoints(user models.UserInfo, agentIDs []string) (map[string][]*models.Endpoint, error)
}

type AgentMutation interface {
	CreateAgent(models.UserInfo, *models.Agent) error
	UpdateAgentState(models.UserInfo, int64, *models.Agent) error
	DeleteAgent(models.UserInfo, string, int64) error
	UpdateAgentLastSeenAt(string, time.Time) error
	// UpdateAgentRegistration 保存注册时间和有效控制 IP。
	UpdateAgentRegistration(id string, seen time.Time, remoteIP string) error
}

type agentQueryImpl struct{ *queryImpl }
type agentMutationImpl struct{ *mutationImpl }

func newAgentQuery(base *queryImpl) AgentQuery          { return &agentQueryImpl{base} }
func newAgentMutation(base *mutationImpl) AgentMutation { return &agentMutationImpl{base} }

func (q *agentQueryImpl) GetAgent(user models.UserInfo, id string) (*models.Agent, error) {
	if user == nil || !user.Valid() || id == "" {
		return nil, fmt.Errorf("invalid agent query")
	}
	agent := &models.Agent{}
	if err := q.db().WithContext(requestDBContext(q.ctx)).Where("tenant_id = ? AND owner_user_id = ? AND agent_id = ?",
		user.GetTenantID(), user.GetUserID(), id).First(agent).Error; err != nil {
		return nil, err
	}
	return agent, nil
}

// FindAgentsByName 按账户和名称查找节点，包括已隐藏的临时节点。
func (q *agentQueryImpl) FindAgentsByName(user models.UserInfo, name string) ([]models.Agent, error) {
	// 1. 读取最多两个匹配的节点。
	var agents []models.Agent
	err := q.db().WithContext(requestDBContext(q.ctx)).
		Where("tenant_id = ? AND owner_user_id = ? AND name = ?", user.GetTenantID(), user.GetUserID(), name).
		Limit(2).Find(&agents).Error
	return agents, err
}

// ListExpiredEphemeralAgents 查找最后在线时间早于截止时间的临时节点。
func (q *agentQueryImpl) ListExpiredEphemeralAgents(before time.Time) ([]models.Agent, error) {
	// 1. 未曾连接的临时节点用创建时间比较。
	var agents []models.Agent
	err := q.db().WithContext(requestDBContext(q.ctx)).
		Select("agent_id", "tenant_id", "owner_user_id", "version").
		Where("ephemeral = ? AND (last_seen_at < ? OR (last_seen_at IS NULL AND created_at < ?))", true, before, before).
		Find(&agents).Error
	return agents, err
}

// visibleAgentScope 是节点列表默认的可见范围：非临时节点，或 5 分钟内创建或联系过的临时节点。
// 节点列表（includeHidden=false）和概览计数共用这一个条件。
// 最后联系时间只在节点连接时写入，所以刚创建、还没连接的临时节点靠创建时间保持可见。
func visibleAgentScope(db *gorm.DB) *gorm.DB {
	cutoff := time.Now().Add(-5 * time.Minute)
	return db.Where("ephemeral = ? OR last_seen_at >= ? OR created_at >= ?", false, cutoff, cutoff)
}

var agentSortColumns = sortColumns{
	"name":      "LOWER(agents.name)",
	"last_seen": "agents.last_seen_at",
}

func (q *agentQueryImpl) ListAgents(user models.UserInfo, page, size int, keyword string, includeHidden bool, sort *pb.ListSort) ([]*models.Agent, int64, error) {
	if user == nil || !user.Valid() || page < 0 || size < 0 || size > 100 {
		return nil, 0, fmt.Errorf("invalid agent list request")
	}
	if page == 0 {
		page = 1
	}
	if size == 0 {
		size = 20
	}
	db := q.db().WithContext(requestDBContext(q.ctx)).Model(&models.Agent{}).
		Where("tenant_id = ? AND owner_user_id = ?", user.GetTenantID(), user.GetUserID())
	if keyword != "" {
		db = db.Where("name LIKE ? ESCAPE '!'", literalLikePattern(keyword))
	}
	if !includeHidden {
		db = visibleAgentScope(db)
	}
	var total int64
	if err := db.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	db, err := applyListSort(db, sort, agentSortColumns, "LOWER(agents.name)", "agents.agent_id")
	if err != nil {
		return nil, 0, err
	}
	agents := []*models.Agent{}
	if err := db.Offset((page - 1) * size).Limit(size).Find(&agents).Error; err != nil {
		return nil, 0, err
	}
	return agents, total, nil
}

// GetAgentAdvertisedEndpoints 按接口和端点顺序汇总各节点的授权通告端点。
func (q *agentQueryImpl) GetAgentAdvertisedEndpoints(user models.UserInfo, agentIDs []string) (map[string][]*models.Endpoint, error) {
	// 1. 查询获准读取的托管接口，并按端点自身属主加载关联。
	endpoints := make(map[string][]*models.Endpoint)
	if len(agentIDs) == 0 {
		return endpoints, nil
	}

	db := q.db().WithContext(requestDBContext(q.ctx)).Model(&models.WireGuard{})
	var interfaces []models.WireGuard
	err := applyWireGuardReadFilters(db, user, nil, "").
		Where("wireguards.agent_id IN ? AND wireguards.member_kind <> ?", agentIDs, defs.WGMemberExternal).
		Select("wireguards.id", "wireguards.agent_id").Order("wireguards.id ASC").
		Preload("AdvertisedEndpoints", func(db *gorm.DB) *gorm.DB {
			return ownedEndpointAssociation(user)(db).Order("endpoints.id ASC")
		}).Find(&interfaces).Error
	if err != nil {
		return nil, err
	}

	// 2. 按接口所属节点归组，保留接口和端点的查询顺序。
	for _, device := range interfaces {
		id := device.AgentIDOrEmpty()
		endpoints[id] = append(endpoints[id], device.AdvertisedEndpoints...)
	}
	return endpoints, nil
}

// GetAgentForAuthentication 只用于 Agent 凭据校验，不用于用户侧查询。
func (q *agentQueryImpl) GetAgentForAuthentication(id string) (*models.Agent, error) {
	if id == "" {
		return nil, fmt.Errorf("invalid agent id")
	}
	agent := &models.Agent{}
	if err := q.db().WithContext(requestDBContext(q.ctx)).Where("agent_id = ?", id).First(agent).Error; err != nil {
		return nil, err
	}
	return agent, nil
}

func (m *agentMutationImpl) CreateAgent(user models.UserInfo, agent *models.Agent) error {
	if user == nil || !user.Valid() || agent == nil {
		return fmt.Errorf("invalid agent creation")
	}
	agent.DesiredState = pb.AgentDesiredState_AGENT_DESIRED_STATE_RUNNING
	agent.Version = 1
	agent.TenantID = user.GetTenantID()
	agent.OwnerUserID = user.GetUserID()
	// 最后联系时间只在节点连接时写入；不写这一列让库里保持 NULL，零值时间会被 MySQL 严格模式拒绝。
	return m.ctx.GetApp().GetDBManager().GetDefaultDB().WithContext(requestDBContext(m.ctx)).Omit("LastSeenAt").Create(agent).Error
}

var ErrAgentVersionConflict error = &app.RespError{Code: pb.RespCode_RESP_CODE_CONFLICT, Message: "agent version conflict"}

func (m *agentMutationImpl) UpdateAgentState(user models.UserInfo, expectedVersion int64, agent *models.Agent) error {
	if user == nil || !user.Valid() || agent == nil || agent.AgentID == "" || expectedVersion < 1 {
		return fmt.Errorf("invalid agent state update")
	}
	if agent.DesiredState != pb.AgentDesiredState_AGENT_DESIRED_STATE_RUNNING && agent.DesiredState != pb.AgentDesiredState_AGENT_DESIRED_STATE_STOPPED {
		return fmt.Errorf("invalid agent desired state")
	}
	db := m.ctx.GetApp().GetDBManager().GetDefaultDB().WithContext(requestDBContext(m.ctx))
	result := db.Model(&models.Agent{}).
		Where("tenant_id = ? AND owner_user_id = ? AND agent_id = ? AND version = ?", user.GetTenantID(), user.GetUserID(), agent.AgentID, expectedVersion).
		Updates(map[string]any{"desired_state": agent.DesiredState, "version": expectedVersion + 1})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		var count int64
		if err := db.Model(&models.Agent{}).Where("tenant_id = ? AND owner_user_id = ? AND agent_id = ?", user.GetTenantID(), user.GetUserID(), agent.AgentID).Count(&count).Error; err != nil {
			return err
		}
		if count == 0 {
			return gorm.ErrRecordNotFound
		}
		return ErrAgentVersionConflict
	}
	agent.Version = expectedVersion + 1
	return nil
}

var ErrAgentHasBindings error = &app.RespError{Code: pb.RespCode_RESP_CODE_HAS_DEPENDENTS, Message: "agent still has resource bindings"}

// DeleteAgent 只移除空闲身份，绑定资源必须由用户先解绑或删除。
func (m *agentMutationImpl) DeleteAgent(user models.UserInfo, id string, expectedVersion int64) error {
	if user == nil || !user.Valid() || id == "" || expectedVersion < 1 {
		return fmt.Errorf("invalid agent deletion")
	}
	db := m.ctx.GetApp().GetDBManager().GetDefaultDB().WithContext(requestDBContext(m.ctx))
	return db.Transaction(func(tx *gorm.DB) error {
		agent := &models.Agent{}
		// 锁住被引用身份，使并发绑定的外键检查等待本次删除事务。
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("tenant_id = ? AND owner_user_id = ? AND agent_id = ?", user.GetTenantID(), user.GetUserID(), id).First(agent).Error; err != nil {
			return err
		}
		if agent.Version != expectedVersion {
			return ErrAgentVersionConflict
		}
		for _, binding := range []any{&models.FRPClient{}, &models.FRPServer{}, &models.WireGuard{}, &models.Endpoint{}} {
			var count int64
			if err := tx.Unscoped().Model(binding).Where("agent_id = ?", id).Count(&count).Error; err != nil {
				return err
			}
			if count != 0 {
				return ErrAgentHasBindings
			}
		}
		var count int64
		if err := tx.Table("worker_agents").Where("agent_agent_id = ?", id).Count(&count).Error; err != nil {
			return err
		}
		if count != 0 {
			return ErrAgentHasBindings
		}
		deleted := tx.Where("tenant_id = ? AND owner_user_id = ? AND agent_id = ? AND version = ?", user.GetTenantID(), user.GetUserID(), id, expectedVersion).Delete(&models.Agent{})
		if deleted.Error != nil {
			return deleted.Error
		}
		if deleted.RowsAffected == 0 {
			return ErrAgentVersionConflict
		}
		return nil
	})
}

// UpdateAgentLastSeenAt 保存 Master 观察到的心跳时间。
func (m *agentMutationImpl) UpdateAgentLastSeenAt(id string, seen time.Time) error {
	// 1. 保存心跳上报的活跃时间。
	return m.updateAgentActivity(id, seen, "")
}

// UpdateAgentRegistration 保存 Master 观察到的注册时间和有效控制 IP。
func (m *agentMutationImpl) UpdateAgentRegistration(id string, seen time.Time, remoteIP string) error {
	// 1. 同次写入注册时间和控制 IP。
	return m.updateAgentActivity(id, seen, remoteIP)
}

// updateAgentActivity 检查节点活动记录并更新对应字段。
func (m *agentMutationImpl) updateAgentActivity(id string, seen time.Time, remoteIP string) error {
	// 1. 校验活动信息，只有有效控制 IP 才参与更新。
	if id == "" || seen.IsZero() {
		return fmt.Errorf("invalid agent activity")
	}
	updates := map[string]any{"last_seen_at": seen}
	if remoteIP != "" {
		updates["last_remote_ip"] = remoteIP
	}
	// 2. 更新活动字段，确认节点仍存在。
	result := m.ctx.GetApp().GetDBManager().GetDefaultDB().WithContext(requestDBContext(m.ctx)).
		Model(&models.Agent{}).Where("agent_id = ?", id).UpdateColumns(updates)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}
