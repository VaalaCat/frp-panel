package dao

import (
	"fmt"

	"github.com/VaalaCat/frp-panel/models"
)

// ListFRPServerVersions 返回已认证 Agent 的完整轻量版本清单。
func (q *frpServerQueryImpl) ListFRPServerVersions(agent *models.Agent) ([]*models.FRPServer, error) {
	if agent == nil || agent.AgentID == "" {
		return nil, fmt.Errorf("invalid agent frp server query")
	}
	servers := []*models.FRPServer{}
	err := q.db().WithContext(requestDBContext(q.ctx)).Select("frp_server_id", "version", "platform_auth").
		Where("agent_id = ? AND tenant_id = ? AND owner_user_id = ?", agent.AgentID, agent.TenantID, agent.OwnerUserID).
		Order("frp_server_id ASC").Find(&servers).Error
	if err != nil {
		return nil, err
	}
	return servers, nil
}

func (q *frpServerQueryImpl) GetFRPServerForAgent(agent *models.Agent, id string) (*models.FRPServer, error) {
	if agent == nil || agent.AgentID == "" || id == "" {
		return nil, fmt.Errorf("invalid agent frp server query")
	}
	server := &models.FRPServer{}
	err := q.db().WithContext(requestDBContext(q.ctx)).
		Where("agent_id = ? AND tenant_id = ? AND owner_user_id = ? AND frp_server_id = ?", agent.AgentID, agent.TenantID, agent.OwnerUserID, id).
		First(server).Error
	if err != nil {
		return nil, err
	}
	return server, nil
}
