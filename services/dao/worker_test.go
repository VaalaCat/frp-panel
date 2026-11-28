package dao

import (
	"fmt"
	"testing"

	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/sourcegraph/conc/pool"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func newWorkerAgentTestContext(t *testing.T) (*app.Context, *models.UserEntity, Query, Mutation, *gorm.DB) {
	t.Helper()
	ctx, userInfo := newDaoTestCtx(t)
	db := ctx.GetApp().GetDBManager().GetDefaultDB()
	require.NoError(t, db.AutoMigrate(&models.Agent{}, &models.Worker{}, &models.FRPClient{}, &models.FRPClientProxy{}, &models.FRPClientVisitor{}))
	owner := userInfo.(*models.UserEntity)
	for _, agentID := range []string{"agent-a", "agent-b"} {
		require.NoError(t, NewMutation(ctx).CreateAgent(owner, &models.Agent{
			AgentID: agentID,
			Name:    agentID,
			Secret:  agentID + "-secret",
		}))
	}
	require.NoError(t, NewMutation(ctx).CreateAgent(
		&models.UserEntity{UserID: 2, TenantID: owner.TenantID},
		&models.Agent{AgentID: "foreign", Name: "foreign", Secret: "foreign-secret"},
	))
	return ctx, owner, NewQuery(ctx), NewMutation(ctx), db
}

func workerAgentRecord(workerID string, agentIDs ...string) *models.Worker {
	agents := make([]models.Agent, 0, len(agentIDs))
	for _, agentID := range agentIDs {
		agents = append(agents, models.Agent{AgentID: agentID})
	}
	return &models.Worker{
		WorkerEntity: &models.WorkerEntity{
			ID:             workerID,
			Name:           workerID,
			CodeEntry:      "entry.js",
			Code:           "export default {}",
			ConfigTemplate: "config",
		},
		Agents: agents,
	}
}

func TestCreateWorkerForAgentsIsAtomic(t *testing.T) {
	_, owner, query, mutation, db := newWorkerAgentTestContext(t)

	worker := workerAgentRecord("created", "agent-b", "agent-a")
	worker.Version = 99
	require.NoError(t, mutation.CreateWorkerForAgents(owner, worker))
	require.EqualValues(t, 1, worker.Version)
	require.Equal(t, []string{"agent-a", "agent-b"}, workerAgentIDs(worker))

	saved, err := query.GetWorkerForOwner(owner, worker.ID)
	require.NoError(t, err)
	require.EqualValues(t, 1, saved.Version)
	require.Equal(t, []string{"agent-a", "agent-b"}, workerAgentIDs(saved))

	for _, tc := range []struct {
		name     string
		agentIDs []string
	}{
		{name: "missing", agentIDs: []string{"missing"}},
		{name: "foreign", agentIDs: []string{"foreign"}},
		{name: "duplicate", agentIDs: []string{"agent-a", "agent-a"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			failed := workerAgentRecord("failed-"+tc.name, tc.agentIDs...)
			require.Error(t, mutation.CreateWorkerForAgents(owner, failed))
			var count int64
			require.NoError(t, db.Unscoped().Model(&models.Worker{}).Where("id = ?", failed.ID).Count(&count).Error)
			require.Zero(t, count)
		})
	}
}

func TestUpdateWorkerForAgentsUsesVersionCAS(t *testing.T) {
	_, owner, query, mutation, _ := newWorkerAgentTestContext(t)
	worker := workerAgentRecord("updated", "agent-a")
	require.NoError(t, mutation.CreateWorkerForAgents(owner, worker))

	worker.Name = "updated-name"
	worker.Agents = []models.Agent{{AgentID: "agent-b"}}
	_, err := mutation.UpdateWorkerForAgents(owner, 1, worker)
	require.NoError(t, err)
	require.EqualValues(t, 2, worker.Version)
	saved, err := query.GetWorkerForOwner(owner, worker.ID)
	require.NoError(t, err)
	require.Equal(t, "updated-name", saved.Name)
	require.Equal(t, []string{"agent-b"}, workerAgentIDs(saved))

	saved.Agents = nil
	_, err = mutation.UpdateWorkerForAgents(owner, 2, saved)
	require.NoError(t, err)
	require.EqualValues(t, 3, saved.Version)
	unbound, err := query.GetWorkerForOwner(owner, worker.ID)
	require.NoError(t, err)
	require.Empty(t, unbound.Agents)

	updates := pool.NewWithResults[error]().WithMaxGoroutines(2)
	for index, agentID := range []string{"agent-a", "agent-b"} {
		updates.Go(func() error {
			candidate := *unbound
			candidate.WorkerEntity = &models.WorkerEntity{
				ID:             unbound.ID,
				Name:           fmt.Sprintf("winner-%d", index),
				CodeEntry:      unbound.CodeEntry,
				Code:           unbound.Code,
				ConfigTemplate: unbound.ConfigTemplate,
			}
			candidate.Agents = []models.Agent{{AgentID: agentID}}
			_, err := mutation.UpdateWorkerForAgents(owner, 3, &candidate)
			return err
		})
	}
	errs := updates.Wait()
	successes := 0
	conflicts := 0
	for _, err := range errs {
		switch {
		case err == nil:
			successes++
		case err == ErrWorkerVersionConflict:
			conflicts++
		default:
			require.NoError(t, err)
		}
	}
	require.Equal(t, 1, successes)
	require.Equal(t, 1, conflicts)

	current, err := query.GetWorkerForOwner(owner, worker.ID)
	require.NoError(t, err)
	require.EqualValues(t, 4, current.Version)
	failedVersion := current.Version
	current.Agents = []models.Agent{{AgentID: "foreign"}}
	_, err = mutation.UpdateWorkerForAgents(owner, failedVersion, current)
	require.Error(t, err)
	require.Equal(t, failedVersion, current.Version)
	unchanged, err := query.GetWorkerForOwner(owner, worker.ID)
	require.NoError(t, err)
	require.Equal(t, failedVersion, unchanged.Version)
}

func TestDeleteWorkerForAgentsUsesVersionCASAndHardDelete(t *testing.T) {
	_, owner, query, mutation, db := newWorkerAgentTestContext(t)
	require.NoError(t, db.Exec("PRAGMA foreign_keys = ON").Error)
	worker := workerAgentRecord("deleted", "agent-a", "agent-b")
	require.NoError(t, mutation.CreateWorkerForAgents(owner, worker))
	require.Error(t, db.Where("agent_id = ?", "agent-a").Delete(&models.Agent{}).Error, "database must reject deletion while a Worker assignment exists")
	require.Error(t, db.Unscoped().Where("id = ?", worker.ID).Delete(&models.Worker{}).Error, "Worker deletion must explicitly clear assignments first")

	_, err := mutation.DeleteWorkerForAgents(owner, worker.ID, 2)
	require.ErrorIs(t, err, ErrWorkerVersionConflict)
	_, err = query.GetWorkerForOwner(owner, worker.ID)
	require.NoError(t, err)
	_, err = mutation.DeleteWorkerForAgents(&models.UserEntity{UserID: 2, TenantID: owner.TenantID}, worker.ID, 1)
	require.ErrorIs(t, err, gorm.ErrRecordNotFound)

	_, err = mutation.DeleteWorkerForAgents(owner, worker.ID, 1)
	require.NoError(t, err)
	_, err = query.GetWorkerForOwner(owner, worker.ID)
	require.ErrorIs(t, err, gorm.ErrRecordNotFound)
	var workerCount int64
	require.NoError(t, db.Unscoped().Model(&models.Worker{}).Where("id = ?", worker.ID).Count(&workerCount).Error)
	require.Zero(t, workerCount)
	var assignmentCount int64
	require.NoError(t, db.Table("worker_agents").Where("worker_id = ?", worker.ID).Count(&assignmentCount).Error)
	require.Zero(t, assignmentCount)
}

func TestWorkerAgentQueriesExcludeUnversionedWorkers(t *testing.T) {
	_, owner, query, mutation, db := newWorkerAgentTestContext(t)
	legacyWorker := workerAgentRecord("legacy-worker")
	legacyWorker.Name = "old-worker"
	legacyWorker.UserId = uint32(owner.UserID)
	legacyWorker.TenantId = uint32(owner.TenantID)
	require.NoError(t, db.Create(legacyWorker).Error)

	for _, worker := range []*models.Worker{
		workerAgentRecord("alpha", "agent-a"),
		workerAgentRecord("beta", "agent-b"),
	} {
		require.NoError(t, mutation.CreateWorkerForAgents(owner, worker))
	}

	_, err := query.GetWorkerForOwner(owner, legacyWorker.ID)
	require.ErrorIs(t, err, gorm.ErrRecordNotFound)

	workers, total, err := query.ListWorkersForOwner(owner, 1, 20, "a", nil)
	require.NoError(t, err)
	require.EqualValues(t, 2, total)
	require.Equal(t, []string{"alpha", "beta"}, workerIDs(workers))
	for _, worker := range workers {
		require.Len(t, worker.Agents, 1)
	}

	workers, total, err = query.ListWorkersForOwner(owner, 2, 1, "", nil)
	require.NoError(t, err)
	require.EqualValues(t, 2, total)
	require.Len(t, workers, 1)
}

func workerAgentIDs(worker *models.Worker) []string {
	agentIDs := make([]string, 0, len(worker.Agents))
	for _, agent := range worker.Agents {
		agentIDs = append(agentIDs, agent.AgentID)
	}
	return agentIDs
}

func workerIDs(workers []*models.Worker) []string {
	workerIDs := make([]string, 0, len(workers))
	for _, worker := range workers {
		workerIDs = append(workerIDs, worker.ID)
	}
	return workerIDs
}

func TestWorkerAssignmentRejectsAgentDeletedAfterOwnershipLookup(t *testing.T) {
	for _, update := range []bool{false, true} {
		t.Run(fmt.Sprintf("update=%t", update), func(t *testing.T) {
			_, owner, query, mutation, db := newWorkerAgentTestContext(t)
			require.NoError(t, db.Exec("PRAGMA foreign_keys = ON").Error)
			worker := workerAgentRecord("assignment", "agent-a")
			if update {
				require.NoError(t, mutation.CreateWorkerForAgents(owner, worker))
			}
			worker.Agents = []models.Agent{{AgentID: "agent-b"}}
			deletedAfterLookup := false
			require.NoError(t, db.Callback().Query().After("gorm:query").Register("test:delete_agent_after_lookup", func(tx *gorm.DB) {
				if tx.Statement.Table != "agents" || deletedAfterLookup {
					return
				}
				deletedAfterLookup = true
				// 固定“已读到身份，关联落库前身份被删除”的交错；失败回滚也会还原此删除。
				tx.AddError(tx.Session(&gorm.Session{NewDB: true}).Exec("DELETE FROM agents WHERE agent_id = ?", "agent-b").Error)
			}))
			var err error
			if update {
				_, err = mutation.UpdateWorkerForAgents(owner, 1, worker)
			} else {
				err = mutation.CreateWorkerForAgents(owner, worker)
			}
			require.True(t, deletedAfterLookup)
			require.Error(t, err, "a Worker assignment must never recreate a deleted Agent from its loaded credentials")
			require.NoError(t, db.Callback().Query().Remove("test:delete_agent_after_lookup"))
			saved, err := query.GetWorkerForOwner(owner, worker.ID)
			if update {
				require.NoError(t, err)
				require.EqualValues(t, 1, saved.Version)
				require.Len(t, saved.Agents, 1)
				require.Equal(t, "agent-a", saved.Agents[0].AgentID)
			} else {
				require.ErrorIs(t, err, gorm.ErrRecordNotFound)
			}
		})
	}
}

func TestWorkerListSortsByVersion(t *testing.T) {
	_, owner, query, mutation, db := newWorkerAgentTestContext(t)
	for _, id := range []string{"w-a", "w-b", "w-c"} {
		require.NoError(t, mutation.CreateWorkerForAgents(owner, workerAgentRecord(id, "agent-a")))
	}
	for id, version := range map[string]int64{"w-a": 1, "w-b": 3, "w-c": 2} {
		require.NoError(t, db.Model(&models.Worker{}).Where("id = ?", id).UpdateColumn("version", version).Error)
	}
	workers, _, err := query.ListWorkersForOwner(owner, 1, 20, "", &pb.ListSort{Field: "version", Desc: true})
	require.NoError(t, err)
	require.Equal(t, []string{"w-b", "w-c", "w-a"}, workerIDs(workers))
}
