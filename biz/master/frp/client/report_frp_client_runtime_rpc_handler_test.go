package client_test

import (
	"sync"
	"testing"
	"time"

	frpclient "github.com/VaalaCat/frp-panel/biz/master/frp/client"
	"github.com/VaalaCat/frp-panel/internal/testutil/frptest"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/VaalaCat/frp-panel/services/frpc"
	"github.com/samber/lo"
	"github.com/stretchr/testify/require"
)

type blockedFRPClientRuntimeCache struct {
	app.FRPClientRuntimeCache
	saveStarted  chan struct{}
	continueSave chan struct{}
}

func (c *blockedFRPClientRuntimeCache) Save(agentID, sessionID string, sequence uint64, runtime *pb.FRPClientRuntimeInfo) error {
	close(c.saveStarted)
	<-c.continueSave
	return c.FRPClientRuntimeCache.Save(agentID, sessionID, sequence, runtime)
}

type blockedFRPClientRuntimeDeletion struct {
	app.FRPClientRuntimeCache
	agentID        string
	deleteStarted  chan struct{}
	continueDelete chan struct{}
	once           sync.Once
}

func (c *blockedFRPClientRuntimeDeletion) Delete(agentID, clientID string) {
	if agentID == c.agentID {
		c.once.Do(func() {
			close(c.deleteStarted)
			<-c.continueDelete
		})
	}
	c.FRPClientRuntimeCache.Delete(agentID, clientID)
}

func TestFRPClientMutationWaitsForInFlightRuntimeReport(t *testing.T) {
	for _, test := range []struct {
		name   string
		mutate func(*app.Context, string) error
	}{
		{"reassignment", func(ctx *app.Context, id string) error {
			_, err := frpclient.UpdateFRPClient(ctx, &pb.UpdateFRPClientRequest{FrpClientId: id, ExpectedVersion: 1, AgentId: lo.ToPtr("a2")})
			return err
		}},
		{"deletion", func(ctx *app.Context, id string) error {
			_, err := frpclient.DeleteFRPClient(ctx, &pb.DeleteFRPClientRequest{FrpClientId: id, ExpectedVersion: 1})
			return err
		}},
		{"reassignment back to original agent", func(ctx *app.Context, id string) error {
			if _, err := frpclient.UpdateFRPClient(ctx, &pb.UpdateFRPClientRequest{FrpClientId: id, ExpectedVersion: 1, AgentId: lo.ToPtr("a2")}); err != nil {
				return err
			}
			_, err := frpclient.UpdateFRPClient(ctx, &pb.UpdateFRPClientRequest{FrpClientId: id, ExpectedVersion: 2, AgentId: lo.ToPtr("a1")})
			return err
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx, user := frptest.NewContext(t, &frptest.NotificationStream{Sent: make(chan *pb.MasterMessage, 4)})
			frptest.AddAgent(t, ctx, user, "a2", &frptest.NotificationStream{Sent: make(chan *pb.MasterMessage, 4)})
			client := &models.FRPClient{ConfigMode: models.FRPConfigModeRaw, FRPClientID: "client", Name: "client", AgentID: lo.ToPtr("a1"), ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING}
			require.NoError(t, dao.NewMutation(ctx).CreateFRPClient(user, client))
			cache := &blockedFRPClientRuntimeCache{FRPClientRuntimeCache: frpc.NewFRPClientRuntimeCache(ctx.GetApp().GetControlConnections()), saveStarted: make(chan struct{}), continueSave: make(chan struct{})}
			ctx.GetApp().SetFRPClientRuntimeCache(cache)

			reported := make(chan error, 1)
			go func() {
				_, err := frpclient.ReportFRPClientRuntime(ctx, &pb.ReportFRPClientRuntimeRequest{Base: &pb.AgentBase{AgentId: "a1", Secret: "secret"}, SessionId: "session", Sequence: 1, Runtime: &pb.FRPClientRuntimeInfo{FrpClientId: client.FRPClientID, AttemptedVersion: 1, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING}})
				reported <- err
			}()
			<-cache.saveStarted
			mutated := make(chan error, 1)
			go func() { mutated <- test.mutate(ctx, client.FRPClientID) }()
			select {
			case <-mutated:
				t.Fatal("资源变更不应越过正在保存的运行报告")
			case <-time.After(20 * time.Millisecond):
			}
			close(cache.continueSave)
			require.NoError(t, <-reported)
			require.NoError(t, <-mutated)
			require.Nil(t, cache.Get("a1", client.FRPClientID))
		})
	}
}

func TestFRPClientReportWaitsForCommittedReassignment(t *testing.T) {
	ctx, user := frptest.NewContext(t, &frptest.NotificationStream{Sent: make(chan *pb.MasterMessage, 2)})
	frptest.AddAgent(t, ctx, user, "a2", &frptest.NotificationStream{Sent: make(chan *pb.MasterMessage, 2)})
	client := &models.FRPClient{ConfigMode: models.FRPConfigModeRaw, FRPClientID: "client", Name: "client", AgentID: lo.ToPtr("a1"), ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING}
	require.NoError(t, dao.NewMutation(ctx).CreateFRPClient(user, client))
	cache := &blockedFRPClientRuntimeDeletion{FRPClientRuntimeCache: frpc.NewFRPClientRuntimeCache(ctx.GetApp().GetControlConnections()), agentID: "a2", deleteStarted: make(chan struct{}), continueDelete: make(chan struct{})}
	ctx.GetApp().SetFRPClientRuntimeCache(cache)
	updated := make(chan error, 1)
	go func() {
		_, err := frpclient.UpdateFRPClient(ctx, &pb.UpdateFRPClientRequest{FrpClientId: client.FRPClientID, ExpectedVersion: 1, AgentId: lo.ToPtr("a2")})
		updated <- err
	}()
	<-cache.deleteStarted
	reported := make(chan error, 1)
	go func() {
		_, err := frpclient.ReportFRPClientRuntime(ctx, &pb.ReportFRPClientRuntimeRequest{Base: &pb.AgentBase{AgentId: "a2", Secret: "secret"}, SessionId: "session-a2", Sequence: 1, Runtime: &pb.FRPClientRuntimeInfo{FrpClientId: client.FRPClientID, AttemptedVersion: 2, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING}})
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
	require.NotNil(t, cache.Get("a2", client.FRPClientID))
}
