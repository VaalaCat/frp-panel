package worker

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/VaalaCat/frp-panel/services/rpc"
	"github.com/VaalaCat/frp-panel/services/workerd"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
)

type blockedWorkerRuntimeCache struct {
	app.WorkerRuntimeCache
	saveStarted  chan struct{}
	continueSave chan struct{}
}

func (c *blockedWorkerRuntimeCache) Save(agentID, sessionID string, sequence uint64, runtimeInfo *pb.WorkerRuntimeInfo) error {
	close(c.saveStarted)
	<-c.continueSave
	return c.WorkerRuntimeCache.Save(agentID, sessionID, sequence, runtimeInfo)
}

func newWorkerRuntimeContext(t *testing.T) (*app.Context, *models.UserEntity) {
	t.Helper()
	ctx, owner := newWorkerV2TestContext(t)
	connections := rpc.NewControlConnections()
	stream := &workerNotificationStream{sent: make(chan *pb.MasterMessage, 8)}
	ctx.GetApp().SetAgentRecvMap(&sync.Map{})
	for _, connection := range []struct{ agentID, sessionID string }{
		{agentID: "agent-a", sessionID: "session-a"},
		{agentID: "agent-b", sessionID: "session-b"},
	} {
		connector := defs.NewConnector(connection.agentID, connection.sessionID, stream)
		connections.Publish(connector)
		t.Cleanup(func() { connector.Terminate(nil) })
	}
	ctx.GetApp().SetControlConnections(connections)
	ctx.GetApp().SetWorkerRuntimeCache(workerd.NewWorkerRuntimeCache(connections))
	require.NoError(t, dao.NewMutation(ctx).CreateWorkerForAgents(owner, &models.Worker{
		WorkerEntity: &models.WorkerEntity{ID: "worker", Name: "worker"},
		Agents:       []models.Agent{{AgentID: "agent-a"}, {AgentID: "agent-b"}},
	}))
	return ctx, owner
}

func TestGetWorkerRuntimeFreshness(t *testing.T) {
	ctx, _ := newWorkerRuntimeContext(t)
	cache := ctx.GetApp().GetWorkerRuntimeCache()
	require.NoError(t, cache.Save("agent-a", "session-a", 1, &pb.WorkerRuntimeInfo{
		WorkerId: "worker", AttemptedVersion: 1, AppliedVersion: 1, Running: true,
	}))

	fresh, err := GetWorkerRuntime(ctx, &pb.GetWorkerRuntimeRequest{WorkerId: "worker", AgentId: "agent-a"})
	require.NoError(t, err)
	require.EqualValues(t, 1, fresh.GetTargetVersion())
	require.True(t, fresh.GetRuntime().GetRunning())
	require.True(t, fresh.GetAgentConnection().GetOnline())
	require.Equal(t, pb.WorkerRuntimeFreshness_WORKER_RUNTIME_FRESHNESS_FRESH, fresh.GetFreshness())
	require.Positive(t, fresh.GetReceivedAtMs())

	unknown, err := GetWorkerRuntime(ctx, &pb.GetWorkerRuntimeRequest{WorkerId: "worker", AgentId: "agent-b"})
	require.NoError(t, err)
	require.Nil(t, unknown.GetRuntime())
	require.Equal(t, pb.WorkerRuntimeFreshness_WORKER_RUNTIME_FRESHNESS_UNKNOWN, unknown.GetFreshness())

	ctx.GetApp().GetControlConnections().Get("agent-a").Terminate(nil)
	stale, err := GetWorkerRuntime(ctx, &pb.GetWorkerRuntimeRequest{WorkerId: "worker", AgentId: "agent-a"})
	require.NoError(t, err)
	require.Equal(t, pb.WorkerRuntimeFreshness_WORKER_RUNTIME_FRESHNESS_STALE, stale.GetFreshness())

	_, err = GetWorkerRuntime(ctx, &pb.GetWorkerRuntimeRequest{WorkerId: "worker", AgentId: "missing"})
	require.Error(t, err)
	otherOwner := &models.UserEntity{UserID: 2, TenantID: 1}
	otherContext := app.NewContext(context.WithValue(context.Background(), defs.UserInfoKey, otherOwner), ctx.GetApp())
	_, err = GetWorkerRuntime(otherContext, &pb.GetWorkerRuntimeRequest{WorkerId: "worker", AgentId: "agent-a"})
	require.Error(t, err)
}

func TestWorkerMutationClearsRuntime(t *testing.T) {
	ctx, owner := newWorkerRuntimeContext(t)
	cache := ctx.GetApp().GetWorkerRuntimeCache()
	for _, record := range []struct{ agentID, sessionID string }{
		{agentID: "agent-a", sessionID: "session-a"},
		{agentID: "agent-b", sessionID: "session-b"},
	} {
		require.NoError(t, cache.Save(record.agentID, record.sessionID, 1, &pb.WorkerRuntimeInfo{
			WorkerId: "worker", AttemptedVersion: 1, AppliedVersion: 1,
		}))
	}
	_, err := UpdateWorkerV2(ctx, &pb.UpdateWorkerRequest{
		ExpectedVersion: 1,
		AgentIds:        []string{"agent-b"},
		Worker:          &pb.Worker{WorkerId: proto.String("worker")},
	})
	require.NoError(t, err)
	require.Nil(t, cache.Get("agent-a", "worker"))
	require.Nil(t, cache.Get("agent-b", "worker"))

	require.NoError(t, cache.Save("agent-b", "session-b", 2, &pb.WorkerRuntimeInfo{
		WorkerId: "worker", AttemptedVersion: 2, AppliedVersion: 2,
	}))
	_, err = DeleteWorkerV2(ctx, &pb.RemoveWorkerRequest{WorkerId: proto.String("worker"), ExpectedVersion: 2})
	require.NoError(t, err)
	require.Nil(t, cache.Get("agent-b", "worker"))
	_, err = dao.NewQuery(ctx).GetWorkerForOwner(owner, "worker")
	require.Error(t, err)
}

func TestWorkerMutationWaitsForInFlightRuntimeReport(t *testing.T) {
	ctx, _ := newWorkerRuntimeContext(t)
	cache := &blockedWorkerRuntimeCache{
		WorkerRuntimeCache: ctx.GetApp().GetWorkerRuntimeCache(),
		saveStarted:        make(chan struct{}),
		continueSave:       make(chan struct{}),
	}
	ctx.GetApp().SetWorkerRuntimeCache(cache)

	reported := make(chan error, 1)
	go func() {
		_, err := ReportWorkerRuntime(ctx, &pb.ReportWorkerRuntimeRequest{
			Base:      &pb.AgentBase{AgentId: "agent-a", Secret: "agent-a-secret"},
			SessionId: "session-a",
			Sequence:  1,
			Runtime: &pb.WorkerRuntimeInfo{
				WorkerId: "worker", AttemptedVersion: 1, AppliedVersion: 1,
			},
		})
		reported <- err
	}()
	<-cache.saveStarted

	updated := make(chan error, 1)
	go func() {
		_, err := UpdateWorkerV2(ctx, &pb.UpdateWorkerRequest{
			ExpectedVersion: 1,
			AgentIds:        []string{"agent-b"},
			Worker:          &pb.Worker{WorkerId: proto.String("worker")},
		})
		updated <- err
	}()
	select {
	case <-updated:
		t.Fatal("Worker 换绑不应越过正在保存的运行报告")
	case <-time.After(20 * time.Millisecond):
	}

	close(cache.continueSave)
	require.NoError(t, <-reported)
	require.NoError(t, <-updated)
	require.Nil(t, cache.Get("agent-a", "worker"))
}
