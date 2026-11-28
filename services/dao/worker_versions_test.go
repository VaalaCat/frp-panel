package dao

import (
	"context"
	"testing"

	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestWorkerVersionsScopeAndPull(t *testing.T) {
	_, owner, query, mutation, db := newWorkerAgentTestContext(t)
	agentA, err := query.GetAgent(owner, "agent-a")
	require.NoError(t, err)
	agentB, err := query.GetAgent(owner, "agent-b")
	require.NoError(t, err)
	foreign, err := query.GetAgent(&models.UserEntity{UserID: 2, TenantID: owner.TenantID}, "foreign")
	require.NoError(t, err)

	for _, worker := range []*models.Worker{
		workerAgentRecord("beta", "agent-a", "agent-b"),
		workerAgentRecord("alpha", "agent-a"),
		workerAgentRecord("unbound", "agent-a"),
	} {
		require.NoError(t, mutation.CreateWorkerForAgents(owner, worker))
	}
	unbound, err := query.GetWorkerForOwner(owner, "unbound")
	require.NoError(t, err)
	unbound.Agents = nil
	_, err = mutation.UpdateWorkerForAgents(owner, 1, unbound)
	require.NoError(t, err)
	require.NoError(t, db.Create(&models.Worker{
		WorkerEntity: &models.WorkerEntity{ID: "legacy", UserId: uint32(owner.UserID), TenantId: uint32(owner.TenantID)},
	}).Error)

	workersA, err := query.ListWorkerVersions(agentA)
	require.NoError(t, err)
	require.Equal(t, []string{"alpha", "beta"}, workerIDs(workersA))
	require.EqualValues(t, 1, workersA[0].Version)
	require.Empty(t, workersA[0].Code, "版本清单不加载 Worker 配置")
	require.Nil(t, workersA[0].Agents)

	workersB, err := query.ListWorkerVersions(agentB)
	require.NoError(t, err)
	require.Equal(t, []string{"beta"}, workerIDs(workersB))

	pulled, err := query.GetWorkerForAgent(agentA, "beta")
	require.NoError(t, err)
	require.Equal(t, "export default {}", pulled.Code)
	require.Equal(t, []string{"agent-a", "agent-b"}, workerAgentIDs(pulled))
	for _, workerID := range []string{"unbound", "legacy", "missing"} {
		_, err := query.GetWorkerForAgent(agentA, workerID)
		require.ErrorIs(t, err, gorm.ErrRecordNotFound)
	}
	foreignWorkers, err := query.ListWorkerVersions(foreign)
	require.NoError(t, err)
	require.Empty(t, foreignWorkers)
	_, err = query.GetWorkerForAgent(foreign, "beta")
	require.ErrorIs(t, err, gorm.ErrRecordNotFound)
}

func TestWorkerVersionsRejectInvalidAndCanceledQueries(t *testing.T) {
	ctx, owner, query, _, _ := newWorkerAgentTestContext(t)
	for _, agent := range []*models.Agent{nil, {}} {
		_, err := query.ListWorkerVersions(agent)
		require.Error(t, err)
		_, err = query.GetWorkerForAgent(agent, "worker")
		require.Error(t, err)
	}
	agent, err := query.GetAgent(owner, "agent-a")
	require.NoError(t, err)
	_, err = query.GetWorkerForAgent(agent, "")
	require.Error(t, err)

	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	canceledQuery := NewQuery(app.NewContext(canceled, ctx.GetApp()))
	_, err = canceledQuery.ListWorkerVersions(agent)
	require.ErrorIs(t, err, context.Canceled)
	_, err = canceledQuery.GetWorkerForAgent(agent, "worker")
	require.ErrorIs(t, err, context.Canceled)
}
