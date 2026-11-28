package server_test

import (
	"sync"
	"testing"
	"time"

	frpserver "github.com/VaalaCat/frp-panel/biz/master/frp/server"
	"github.com/VaalaCat/frp-panel/internal/testutil/frptest"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/VaalaCat/frp-panel/services/frps"
	"github.com/samber/lo"
	"github.com/stretchr/testify/require"
)

type blockedFRPServerRuntimeCache struct {
	app.FRPServerRuntimeCache
	saveStarted  chan struct{}
	continueSave chan struct{}
}

func (c *blockedFRPServerRuntimeCache) Save(agentID, sessionID string, sequence uint64, runtime *pb.FRPServerRuntimeInfo) error {
	close(c.saveStarted)
	<-c.continueSave
	return c.FRPServerRuntimeCache.Save(agentID, sessionID, sequence, runtime)
}

type blockedFRPServerRuntimeDeletion struct {
	app.FRPServerRuntimeCache
	agentID        string
	deleteStarted  chan struct{}
	continueDelete chan struct{}
	once           sync.Once
}

func (c *blockedFRPServerRuntimeDeletion) Delete(agentID, serverID string) {
	if agentID == c.agentID {
		c.once.Do(func() {
			close(c.deleteStarted)
			<-c.continueDelete
		})
	}
	c.FRPServerRuntimeCache.Delete(agentID, serverID)
}

func TestFRPServerMutationWaitsForInFlightRuntimeReport(t *testing.T) {
	for _, test := range []struct {
		name   string
		mutate func(*app.Context, string) error
	}{
		{"reassignment", func(ctx *app.Context, id string) error {
			_, err := frpserver.UpdateFRPServer(ctx, &pb.UpdateFRPServerRequest{FrpServerId: id, ExpectedVersion: 1, AgentId: lo.ToPtr("a2")})
			return err
		}},
		{"deletion", func(ctx *app.Context, id string) error {
			_, err := frpserver.DeleteFRPServer(ctx, &pb.DeleteFRPServerRequest{FrpServerId: id, ExpectedVersion: 1})
			return err
		}},
		{"reassignment back to original agent", func(ctx *app.Context, id string) error {
			if _, err := frpserver.UpdateFRPServer(ctx, &pb.UpdateFRPServerRequest{FrpServerId: id, ExpectedVersion: 1, AgentId: lo.ToPtr("a2")}); err != nil {
				return err
			}
			_, err := frpserver.UpdateFRPServer(ctx, &pb.UpdateFRPServerRequest{FrpServerId: id, ExpectedVersion: 2, AgentId: lo.ToPtr("a1")})
			return err
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx, user := frptest.NewContext(t, &frptest.NotificationStream{Sent: make(chan *pb.MasterMessage, 4)})
			frptest.AddAgent(t, ctx, user, "a2", &frptest.NotificationStream{Sent: make(chan *pb.MasterMessage, 4)})
			server := &models.FRPServer{ConfigMode: models.FRPConfigModeRaw, FRPServerID: "server", Name: "server", AgentID: lo.ToPtr("a1"), ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING}
			require.NoError(t, dao.NewMutation(ctx).CreateFRPServer(user, server))
			cache := &blockedFRPServerRuntimeCache{FRPServerRuntimeCache: frps.NewFRPServerRuntimeCache(ctx.GetApp().GetControlConnections()), saveStarted: make(chan struct{}), continueSave: make(chan struct{})}
			ctx.GetApp().SetFRPServerRuntimeCache(cache)

			reported := make(chan error, 1)
			go func() {
				_, err := frpserver.ReportFRPServerRuntime(ctx, &pb.ReportFRPServerRuntimeRequest{Base: &pb.AgentBase{AgentId: "a1", Secret: "secret"}, SessionId: "session", Sequence: 1, Runtime: &pb.FRPServerRuntimeInfo{FrpServerId: server.FRPServerID, AttemptedVersion: 1, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING}})
				reported <- err
			}()
			<-cache.saveStarted
			mutated := make(chan error, 1)
			go func() { mutated <- test.mutate(ctx, server.FRPServerID) }()
			select {
			case <-mutated:
				t.Fatal("资源变更不应越过正在保存的运行报告")
			case <-time.After(20 * time.Millisecond):
			}
			close(cache.continueSave)
			require.NoError(t, <-reported)
			require.NoError(t, <-mutated)
			require.Nil(t, cache.Get("a1", server.FRPServerID))
		})
	}
}

func TestFRPServerReportWaitsForCommittedReassignment(t *testing.T) {
	ctx, user := frptest.NewContext(t, &frptest.NotificationStream{Sent: make(chan *pb.MasterMessage, 2)})
	frptest.AddAgent(t, ctx, user, "a2", &frptest.NotificationStream{Sent: make(chan *pb.MasterMessage, 2)})
	server := &models.FRPServer{ConfigMode: models.FRPConfigModeRaw, FRPServerID: "server", Name: "server", AgentID: lo.ToPtr("a1"), ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING}
	require.NoError(t, dao.NewMutation(ctx).CreateFRPServer(user, server))
	cache := &blockedFRPServerRuntimeDeletion{FRPServerRuntimeCache: frps.NewFRPServerRuntimeCache(ctx.GetApp().GetControlConnections()), agentID: "a2", deleteStarted: make(chan struct{}), continueDelete: make(chan struct{})}
	ctx.GetApp().SetFRPServerRuntimeCache(cache)
	updated := make(chan error, 1)
	go func() {
		_, err := frpserver.UpdateFRPServer(ctx, &pb.UpdateFRPServerRequest{FrpServerId: server.FRPServerID, ExpectedVersion: 1, AgentId: lo.ToPtr("a2")})
		updated <- err
	}()
	<-cache.deleteStarted
	reported := make(chan error, 1)
	go func() {
		_, err := frpserver.ReportFRPServerRuntime(ctx, &pb.ReportFRPServerRuntimeRequest{Base: &pb.AgentBase{AgentId: "a2", Secret: "secret"}, SessionId: "session-a2", Sequence: 1, Runtime: &pb.FRPServerRuntimeInfo{FrpServerId: server.FRPServerID, AttemptedVersion: 2, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING}})
		reported <- err
	}()
	select {
	case <-reported:
		t.Fatal("新 Agent 报告不应越过尚未完成的换绑清理")
	case <-time.After(20 * time.Millisecond):
	}
	close(cache.continueDelete)
	require.NoError(t, <-updated)
	require.NoError(t, <-reported)
	require.NotNil(t, cache.Get("a2", server.FRPServerID))
}
