package dao

import (
	"fmt"

	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"gorm.io/gorm"
)

type WorkerQuery interface {
	GetWorkerForOwner(userInfo models.UserInfo, workerID string) (worker *models.Worker, err error)
	GetWorkerForAgent(agent *models.Agent, workerID string) (worker *models.Worker, err error)
	ListWorkersForOwner(userInfo models.UserInfo, page, pageSize int, keyword string, sort *pb.ListSort) (workers []*models.Worker, total int64, err error)
	ListWorkerVersions(agent *models.Agent) (workers []*models.Worker, err error)
}

type WorkerMutation interface {
	CreateWorkerForAgents(userInfo models.UserInfo, worker *models.Worker) error
	DeleteWorkerForAgents(userInfo models.UserInfo, workerID string, expectedVersion int64) (clients []*models.FRPClient, err error)
	UpdateWorkerForAgents(userInfo models.UserInfo, expectedVersion int64, worker *models.Worker) (clients []*models.FRPClient, err error)
}

type workerQuery struct{ *queryImpl }
type workerMutation struct{ *mutationImpl }

func newWorkerQuery(base *queryImpl) WorkerQuery          { return &workerQuery{base} }
func newWorkerMutation(base *mutationImpl) WorkerMutation { return &workerMutation{base} }

var ErrWorkerVersionConflict error = &app.RespError{Code: pb.RespCode_RESP_CODE_CONFLICT, Message: "worker version conflict"}

func (m *workerMutation) CreateWorkerForAgents(userInfo models.UserInfo, worker *models.Worker) error {
	if userInfo == nil || !userInfo.Valid() || worker == nil || worker.WorkerEntity == nil || worker.ID == "" || len(worker.Agents) == 0 {
		return fmt.Errorf("invalid worker creation")
	}

	record := *worker
	entity := *worker.WorkerEntity
	record.WorkerEntity = &entity
	record.WorkerModel = nil
	record.UserId = uint32(userInfo.GetUserID())
	record.TenantId = uint32(userInfo.GetTenantID())
	record.Version = 1

	db := m.ctx.GetApp().GetDBManager().GetDefaultDB().WithContext(requestDBContext(m.ctx))
	err := db.Transaction(func(tx *gorm.DB) error {
		agents, err := workerAgentsForOwner(tx, userInfo, record.Agents)
		if err != nil {
			return err
		}
		record.Agents = agents
		return tx.Omit("Agents.*").Create(&record).Error
	})
	if err != nil {
		return err
	}
	*worker = record
	return nil
}

func (m *workerMutation) UpdateWorkerForAgents(userInfo models.UserInfo, expectedVersion int64, worker *models.Worker) (clients []*models.FRPClient, err error) {
	if userInfo == nil || !userInfo.Valid() || expectedVersion < 1 || worker == nil || worker.WorkerEntity == nil || worker.ID == "" {
		return nil, fmt.Errorf("invalid worker update")
	}

	db := m.ctx.GetApp().GetDBManager().GetDefaultDB().WithContext(requestDBContext(m.ctx))
	var savedAgents []models.Agent
	err = db.Transaction(func(tx *gorm.DB) error {
		agents, err := workerAgentsForOwner(tx, userInfo, worker.Agents)
		if err != nil {
			return err
		}
		previous := &models.Worker{}
		if err := tx.Select("id", "socket").Where("id = ? AND user_id = ? AND tenant_id = ?", worker.ID, userInfo.GetUserID(), userInfo.GetTenantID()).First(previous).Error; err != nil {
			return err
		}
		socketChanged := previous.Socket.Data.GetAddress() != worker.Socket.Data.GetAddress()
		result := tx.Model(&models.Worker{}).
			Where("id = ? AND user_id = ? AND tenant_id = ? AND version = ?", worker.ID, userInfo.GetUserID(), userInfo.GetTenantID(), expectedVersion).
			Updates(map[string]any{
				"name":            worker.Name,
				"socket":          worker.Socket,
				"code_entry":      worker.CodeEntry,
				"code":            worker.Code,
				"config_template": worker.ConfigTemplate,
				"version":         expectedVersion + 1,
			})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return workerUpdateMissError(tx, userInfo, worker.ID)
		}
		if err := tx.Omit("Agents.*").Model(&models.Worker{WorkerEntity: &models.WorkerEntity{ID: worker.ID}}).Association("Agents").Replace(agents); err != nil {
			return err
		}
		savedAgents = agents
		record := *worker
		record.Agents = agents
		clients, err = updateWorkerIngresses(tx, userInfo, &record, socketChanged)
		return err
	})
	if err != nil {
		return nil, err
	}
	worker.Agents = savedAgents
	worker.Version = expectedVersion + 1
	return clients, nil
}

func (m *workerMutation) DeleteWorkerForAgents(userInfo models.UserInfo, workerID string, expectedVersion int64) (clients []*models.FRPClient, err error) {
	if userInfo == nil || !userInfo.Valid() || workerID == "" || expectedVersion < 1 {
		return nil, fmt.Errorf("invalid worker deletion")
	}

	db := m.ctx.GetApp().GetDBManager().GetDefaultDB().WithContext(requestDBContext(m.ctx))
	err = db.Transaction(func(tx *gorm.DB) error {
		worker := &models.Worker{}
		if err := tx.Where("id = ? AND user_id = ? AND tenant_id = ?", workerID, userInfo.GetUserID(), userInfo.GetTenantID()).First(worker).Error; err != nil {
			return err
		}
		if worker.Version != expectedVersion {
			return ErrWorkerVersionConflict
		}
		if err := tx.Model(worker).Association("Agents").Clear(); err != nil {
			return err
		}
		result := tx.Unscoped().Where("id = ? AND user_id = ? AND tenant_id = ? AND version = ?", workerID, userInfo.GetUserID(), userInfo.GetTenantID(), expectedVersion).Delete(&models.Worker{})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return workerUpdateMissError(tx, userInfo, workerID)
		}
		worker.Agents = nil
		clients, err = updateWorkerIngresses(tx, userInfo, worker, false)
		return err
	})
	if err != nil {
		return nil, err
	}
	return clients, nil
}

func workerAgentsForOwner(tx *gorm.DB, userInfo models.UserInfo, requested []models.Agent) ([]models.Agent, error) {
	if len(requested) == 0 {
		return []models.Agent{}, nil
	}
	agentIDs := make([]string, 0, len(requested))
	seen := make(map[string]struct{}, len(requested))
	for _, agent := range requested {
		if agent.AgentID == "" {
			return nil, fmt.Errorf("invalid agent id")
		}
		if _, ok := seen[agent.AgentID]; ok {
			return nil, fmt.Errorf("duplicate agent id: %s", agent.AgentID)
		}
		seen[agent.AgentID] = struct{}{}
		agentIDs = append(agentIDs, agent.AgentID)
	}
	var agents []models.Agent
	if err := tx.Where("tenant_id = ? AND owner_user_id = ? AND agent_id IN ?", userInfo.GetTenantID(), userInfo.GetUserID(), agentIDs).
		Order("agent_id ASC").Find(&agents).Error; err != nil {
		return nil, err
	}
	if len(agents) != len(agentIDs) {
		return nil, gorm.ErrRecordNotFound
	}
	return agents, nil
}

func workerUpdateMissError(tx *gorm.DB, userInfo models.UserInfo, workerID string) error {
	var count int64
	if err := tx.Model(&models.Worker{}).Where("id = ? AND user_id = ? AND tenant_id = ?", workerID, userInfo.GetUserID(), userInfo.GetTenantID()).Count(&count).Error; err != nil {
		return err
	}
	if count == 0 {
		return gorm.ErrRecordNotFound
	}
	return ErrWorkerVersionConflict
}

func (q *workerQuery) GetWorkerForOwner(userInfo models.UserInfo, workerID string) (worker *models.Worker, err error) {
	if userInfo == nil || !userInfo.Valid() || workerID == "" {
		return nil, fmt.Errorf("invalid worker query")
	}
	worker = &models.Worker{}
	err = q.ctx.GetApp().GetDBManager().GetDefaultDB().WithContext(requestDBContext(q.ctx)).
		Where("id = ? AND user_id = ? AND tenant_id = ? AND version >= 1", workerID, userInfo.GetUserID(), userInfo.GetTenantID()).
		Preload("Agents", func(db *gorm.DB) *gorm.DB { return db.Order("agent_id ASC") }).
		First(worker).Error
	if err != nil {
		return nil, err
	}
	return worker, nil
}

var workerSortColumns = sortColumns{
	"name":    "LOWER(workers.name)",
	"version": "workers.version",
}

func (q *workerQuery) ListWorkersForOwner(userInfo models.UserInfo, page, pageSize int, keyword string, sort *pb.ListSort) (workers []*models.Worker, total int64, err error) {
	if userInfo == nil || !userInfo.Valid() || page < 1 || pageSize < 1 || pageSize > 100 {
		return nil, 0, fmt.Errorf("invalid worker list request")
	}
	db := q.ctx.GetApp().GetDBManager().GetDefaultDB().WithContext(requestDBContext(q.ctx)).Model(&models.Worker{}).
		Where("user_id = ? AND tenant_id = ? AND version >= 1", userInfo.GetUserID(), userInfo.GetTenantID())
	if keyword != "" {
		db = db.Where("name LIKE ? ESCAPE '!'", literalLikePattern(keyword))
	}
	if err := db.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	db, err = applyListSort(db, sort, workerSortColumns, "LOWER(workers.name)", "workers.id")
	if err != nil {
		return nil, 0, err
	}
	workers = []*models.Worker{}
	err = db.Offset((page-1)*pageSize).Limit(pageSize).
		Preload("Agents", func(db *gorm.DB) *gorm.DB { return db.Order("agent_id ASC") }).
		Find(&workers).Error
	if err != nil {
		return nil, 0, err
	}
	return workers, total, nil
}
