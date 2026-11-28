package dao

import (
	"fmt"

	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"gorm.io/gorm"
)

type FRPServerQuery interface {
	CountFRPServicesByServer(models.UserInfo, []string) (map[string]int64, error)
	PreviewFRPServerConfigConversion(userInfo models.UserInfo, serverID string, expectedVersion int64, targetMode models.FRPConfigMode) (preview *ServerConversionPreview, err error)
	ListFRPServerVersions(*models.Agent) ([]*models.FRPServer, error)
	GetFRPServerForAgent(*models.Agent, string) (*models.FRPServer, error)
	GetFRPServer(models.UserInfo, string) (*models.FRPServer, error)
	ListFRPServers(user models.UserInfo, page, size int, keyword string, agentIDs []string, external *bool, sort *pb.ListSort) ([]*models.FRPServer, int64, error)
}

type FRPServerMutation interface {
	FRPServerConfigMutation
	ConvertFRPServerConfigMode(userInfo models.UserInfo, serverID string, expectedVersion int64, targetMode models.FRPConfigMode) (server *models.FRPServer, err error)
	CreateFRPServer(models.UserInfo, *models.FRPServer) error
	UpdateFRPServer(models.UserInfo, int64, *models.FRPServer) error
	DeleteFRPServer(models.UserInfo, string, int64) error
}

type frpServerQueryImpl struct{ *queryImpl }
type frpServerMutationImpl struct{ *mutationImpl }

func newFRPServerQuery(base *queryImpl) FRPServerQuery          { return &frpServerQueryImpl{base} }
func newFRPServerMutation(base *mutationImpl) FRPServerMutation { return &frpServerMutationImpl{base} }

var ErrFRPServerVersionConflict error = &app.RespError{Code: pb.RespCode_RESP_CODE_CONFLICT, Message: "frp server version conflict"}
var ErrFRPServerHasBindings error = &app.RespError{Code: pb.RespCode_RESP_CODE_HAS_DEPENDENTS, Message: "frp server still has client bindings"}

func (q *frpServerQueryImpl) GetFRPServer(user models.UserInfo, id string) (*models.FRPServer, error) {
	if user == nil || !user.Valid() || id == "" {
		return nil, fmt.Errorf("invalid frp server query")
	}
	server := &models.FRPServer{}
	if err := q.db().WithContext(requestDBContext(q.ctx)).Where("tenant_id = ? AND owner_user_id = ? AND frp_server_id = ?", user.GetTenantID(), user.GetUserID(), id).First(server).Error; err != nil {
		return nil, err
	}
	return server, nil
}

var frpServerSortColumns = sortColumns{
	"name": "LOWER(frp_servers.name)",
	"node": "(SELECT LOWER(agents.name) FROM agents WHERE agents.agent_id = frp_servers.agent_id AND agents.tenant_id = frp_servers.tenant_id)",
}

func (q *frpServerQueryImpl) ListFRPServers(user models.UserInfo, page, size int, keyword string, agentIDs []string, external *bool, sort *pb.ListSort) ([]*models.FRPServer, int64, error) {
	if user == nil || !user.Valid() || page < 0 || size < 0 || size > 100 {
		return nil, 0, fmt.Errorf("invalid frp server list request")
	}
	if page == 0 {
		page = 1
	}
	if size == 0 {
		size = 20
	}
	db := q.db().WithContext(requestDBContext(q.ctx)).Model(&models.FRPServer{}).Where("tenant_id = ? AND owner_user_id = ?", user.GetTenantID(), user.GetUserID())
	if keyword != "" {
		db = db.Where("name LIKE ? ESCAPE '!'", literalLikePattern(keyword))
	}
	if len(agentIDs) > 0 {
		db = db.Where("agent_id IN ?", agentIDs)
	}
	if external != nil {
		if *external {
			db = db.Where("agent_id IS NULL OR agent_id = ''")
		} else {
			db = db.Where("agent_id IS NOT NULL AND agent_id <> ''")
		}
	}
	var total int64
	if err := db.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	db, err := applyListSort(db, sort, frpServerSortColumns, "LOWER(frp_servers.name)", "frp_servers.frp_server_id")
	if err != nil {
		return nil, 0, err
	}
	servers := []*models.FRPServer{}
	if err := db.Offset((page - 1) * size).Limit(size).Find(&servers).Error; err != nil {
		return nil, 0, err
	}
	return servers, total, nil
}

func (m *frpServerMutationImpl) CreateFRPServer(user models.UserInfo, server *models.FRPServer) error {
	if user == nil || !user.Valid() {
		return fmt.Errorf("invalid frp server owner")
	}
	if err := server.Validate(); err != nil {
		return err
	}
	if server.AgentID != nil && *server.AgentID == "" {
		return fmt.Errorf("invalid agent id")
	}
	record := *server
	record.TenantID = user.GetTenantID()
	record.OwnerUserID = user.GetUserID()
	record.Version = 1
	err := m.ctx.GetApp().GetDBManager().GetDefaultDB().WithContext(requestDBContext(m.ctx)).Transaction(func(tx *gorm.DB) error {
		if record.AgentID != nil {
			agent := &models.Agent{}
			if err := tx.Where("tenant_id = ? AND owner_user_id = ? AND agent_id = ?", user.GetTenantID(), user.GetUserID(), *record.AgentID).First(agent).Error; err != nil {
				return err
			}
		}
		return tx.Omit("Agent").Create(&record).Error
	})
	if err != nil {
		return err
	}
	*server = record
	return nil
}

func (m *frpServerMutationImpl) UpdateFRPServer(user models.UserInfo, expectedVersion int64, server *models.FRPServer) error {
	if user == nil || !user.Valid() || expectedVersion < 1 {
		return fmt.Errorf("invalid frp server update")
	}
	if err := server.Validate(); err != nil {
		return err
	}
	if server.AgentID != nil && *server.AgentID == "" {
		return fmt.Errorf("invalid agent id")
	}
	db := m.ctx.GetApp().GetDBManager().GetDefaultDB().WithContext(requestDBContext(m.ctx))
	err := db.Transaction(func(tx *gorm.DB) error {
		if server.AgentID != nil {
			agent := &models.Agent{}
			if err := tx.Where("tenant_id = ? AND owner_user_id = ? AND agent_id = ?", user.GetTenantID(), user.GetUserID(), *server.AgentID).First(agent).Error; err != nil {
				return err
			}
		}
		result := tx.Model(&models.FRPServer{}).
			Where("tenant_id = ? AND owner_user_id = ? AND frp_server_id = ? AND version = ?", user.GetTenantID(), user.GetUserID(), server.FRPServerID, expectedVersion).
			Updates(map[string]any{
				"agent_id":     server.AgentID,
				"name":         server.Name,
				"connect_urls": server.ConnectURLs, "access_hosts": server.AccessHosts, "platform_auth": server.PlatformAuth,
				"raw_config":    server.RawConfig,
				"config_mode":   server.ConfigMode,
				"server_config": server.ServerConfig,
				"config_format": server.ConfigFormat,
				"desired_state": server.DesiredState,
				"version":       expectedVersion + 1,
			})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			var count int64
			if err := tx.Model(&models.FRPServer{}).Where("tenant_id = ? AND owner_user_id = ? AND frp_server_id = ?", user.GetTenantID(), user.GetUserID(), server.FRPServerID).Count(&count).Error; err != nil {
				return err
			}
			if count == 0 {
				return gorm.ErrRecordNotFound
			}
			return ErrFRPServerVersionConflict
		}
		return nil
	})
	if err != nil {
		return err
	}
	server.Version = expectedVersion + 1
	return nil
}

func (m *frpServerMutationImpl) DeleteFRPServer(user models.UserInfo, id string, expectedVersion int64) error {
	if user == nil || !user.Valid() || id == "" || expectedVersion < 1 {
		return fmt.Errorf("invalid frp server deletion")
	}
	db := m.ctx.GetApp().GetDBManager().GetDefaultDB().WithContext(requestDBContext(m.ctx))
	owned := &models.FRPServer{}
	if err := db.Select("version").Where("tenant_id = ? AND owner_user_id = ? AND frp_server_id = ?", user.GetTenantID(), user.GetUserID(), id).First(owned).Error; err != nil {
		return err
	}
	if owned.Version != expectedVersion {
		return ErrFRPServerVersionConflict
	}
	var bindings int64
	if err := db.Model(&models.FRPClient{}).Where("frp_server_id = ?", id).Count(&bindings).Error; err != nil {
		return err
	}
	if bindings > 0 {
		return ErrFRPServerHasBindings
	}
	result := db.Where("tenant_id = ? AND owner_user_id = ? AND frp_server_id = ? AND version = ?", user.GetTenantID(), user.GetUserID(), id, expectedVersion).
		Delete(&models.FRPServer{})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		var count int64
		if err := db.Model(&models.FRPServer{}).Where("tenant_id = ? AND owner_user_id = ? AND frp_server_id = ?", user.GetTenantID(), user.GetUserID(), id).Count(&count).Error; err != nil {
			return err
		}
		if count == 0 {
			return gorm.ErrRecordNotFound
		}
		return ErrFRPServerVersionConflict
	}
	return nil
}
