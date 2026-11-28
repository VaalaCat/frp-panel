package dao

import (
	"fmt"

	"github.com/VaalaCat/frp-panel/models"
	"gorm.io/gorm"
)

// ListWorkerVersions 返回已认证 Agent 当前分配的完整轻量版本清单。
func (q *workerQuery) ListWorkerVersions(agent *models.Agent) (workers []*models.Worker, err error) {
	if agent == nil || agent.AgentID == "" {
		return nil, fmt.Errorf("invalid agent worker query")
	}
	workers = []*models.Worker{}
	err = q.db().WithContext(requestDBContext(q.ctx)).Model(&models.Worker{}).
		Select("workers.id", "workers.version").
		Joins("JOIN worker_agents ON worker_agents.worker_id = workers.id").
		Where("worker_agents.agent_agent_id = ? AND workers.tenant_id = ? AND workers.user_id = ? AND workers.version >= 1",
			agent.AgentID, agent.TenantID, agent.OwnerUserID).
		Order("workers.id ASC").Find(&workers).Error
	if err != nil {
		return nil, err
	}
	return workers, nil
}

func (q *workerQuery) GetWorkerForAgent(agent *models.Agent, workerID string) (worker *models.Worker, err error) {
	if agent == nil || agent.AgentID == "" || workerID == "" {
		return nil, fmt.Errorf("invalid agent worker query")
	}
	worker = &models.Worker{}
	err = q.db().WithContext(requestDBContext(q.ctx)).
		Joins("JOIN worker_agents ON worker_agents.worker_id = workers.id").
		Where("worker_agents.agent_agent_id = ? AND workers.id = ? AND workers.tenant_id = ? AND workers.user_id = ? AND workers.version >= 1",
			agent.AgentID, workerID, agent.TenantID, agent.OwnerUserID).
		Preload("Agents", func(db *gorm.DB) *gorm.DB { return db.Order("agent_id ASC") }).
		First(worker).Error
	if err != nil {
		return nil, err
	}
	return worker, nil
}
