package client_test

import (
	"testing"
	"time"

	frpclient "github.com/VaalaCat/frp-panel/biz/master/frp/client"
	"github.com/VaalaCat/frp-panel/internal/testutil/frptest"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/VaalaCat/frp-panel/services/frpc"
	"github.com/samber/lo"
	"github.com/stretchr/testify/require"
)

func TestFRPClientNoNotificationForUnboundOrFailedSave(t *testing.T) {
	stream := &frptest.NotificationStream{Sent: make(chan *pb.MasterMessage, 4)}
	ctx, user := frptest.NewContext(t, stream)
	unbound, err := frpclient.CreateFRPClient(ctx, &pb.CreateFRPClientRequest{ConfigMode: pb.FRPConfigMode_FRP_CONFIG_MODE_RAW, Name: "unbound", ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING})
	require.NoError(t, err)
	record := &models.FRPClient{ConfigMode: models.FRPConfigModeRaw, FRPClientID: "bound", Name: "one", AgentID: lo.ToPtr("a1"), ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING}
	require.NoError(t, dao.NewMutation(ctx).CreateFRPClient(user, record))
	cache := frpc.NewFRPClientRuntimeCache(ctx.GetApp().GetControlConnections())
	ctx.GetApp().SetFRPClientRuntimeCache(cache)
	require.NoError(t, cache.Save("a1", "session", 1, &pb.FRPClientRuntimeInfo{FrpClientId: record.FRPClientID}))
	_, err = frpclient.UpdateFRPClient(ctx, &pb.UpdateFRPClientRequest{FrpClientId: record.FRPClientID, ExpectedVersion: 99, Name: lo.ToPtr("stale")})
	require.ErrorIs(t, err, dao.ErrFRPClientVersionConflict)
	require.NotNil(t, cache.Get("a1", record.FRPClientID))
	db := ctx.GetApp().GetDBManager().GetDefaultDB()
	require.NoError(t, db.Exec("CREATE TRIGGER reject_frp_update BEFORE UPDATE ON frp_clients BEGIN SELECT RAISE(ABORT, 'write failed'); END").Error)
	_, err = frpclient.UpdateFRPClient(ctx, &pb.UpdateFRPClientRequest{FrpClientId: record.FRPClientID, ExpectedVersion: 1, Name: lo.ToPtr("failed")})
	require.Error(t, err)
	require.NotNil(t, cache.Get("a1", record.FRPClientID))
	require.NoError(t, db.Exec("CREATE TRIGGER reject_frp_create BEFORE INSERT ON frp_clients BEGIN SELECT RAISE(ABORT, 'write failed'); END").Error)
	_, err = frpclient.CreateFRPClient(ctx, &pb.CreateFRPClientRequest{ConfigMode: pb.FRPConfigMode_FRP_CONFIG_MODE_RAW, Name: "failed", AgentId: lo.ToPtr("a1"), ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING})
	require.Error(t, err)
	require.NoError(t, db.Exec("CREATE TRIGGER reject_frp_delete BEFORE DELETE ON frp_clients BEGIN SELECT RAISE(ABORT, 'write failed'); END").Error)
	_, err = frpclient.DeleteFRPClient(ctx, &pb.DeleteFRPClientRequest{FrpClientId: record.FRPClientID, ExpectedVersion: 1})
	require.Error(t, err)
	require.NotNil(t, cache.Get("a1", record.FRPClientID))
	select {
	case message := <-stream.Sent:
		t.Fatalf("unexpected notification: %v", message)
	case <-time.After(30 * time.Millisecond):
	}
	saved, err := dao.NewQuery(ctx).GetFRPClient(user, record.FRPClientID)
	require.NoError(t, err)
	require.EqualValues(t, 1, saved.Version)
	require.Equal(t, "one", saved.Name)
	require.Nil(t, unbound.Client.AgentId)
}

func TestFRPClientNotificationsFollowAssignmentAndDeletion(t *testing.T) {
	a := &frptest.NotificationStream{Sent: make(chan *pb.MasterMessage, 8)}
	b := &frptest.NotificationStream{Sent: make(chan *pb.MasterMessage, 8)}
	ctx, user := frptest.NewContext(t, a)
	frptest.AddAgent(t, ctx, user, "a2", b)

	created, err := frpclient.CreateFRPClient(ctx, &pb.CreateFRPClientRequest{ConfigMode: pb.FRPConfigMode_FRP_CONFIG_MODE_RAW, Name: "one", AgentId: lo.ToPtr("a1"), ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING})
	require.NoError(t, err)
	id := created.Client.FrpClientId
	frptest.RequireClientNotification(t, a, "a1", id, 1)

	_, err = frpclient.UpdateFRPClient(ctx, &pb.UpdateFRPClientRequest{FrpClientId: id, ExpectedVersion: 1, Name: lo.ToPtr("renamed")})
	require.NoError(t, err)
	frptest.RequireClientNotification(t, a, "a1", id, 2)

	_, err = frpclient.UpdateFRPClient(ctx, &pb.UpdateFRPClientRequest{FrpClientId: id, ExpectedVersion: 2, AgentId: lo.ToPtr("")})
	require.NoError(t, err)
	frptest.RequireClientNotification(t, a, "a1", id, 3)

	_, err = frpclient.UpdateFRPClient(ctx, &pb.UpdateFRPClientRequest{FrpClientId: id, ExpectedVersion: 3, AgentId: lo.ToPtr("a1")})
	require.NoError(t, err)
	frptest.RequireClientNotification(t, a, "a1", id, 4)

	_, err = frpclient.UpdateFRPClient(ctx, &pb.UpdateFRPClientRequest{FrpClientId: id, ExpectedVersion: 4, AgentId: lo.ToPtr("a2")})
	require.NoError(t, err)
	frptest.RequireClientNotification(t, a, "a1", id, 5)
	frptest.RequireClientNotification(t, b, "a2", id, 5)

	_, err = frpclient.DeleteFRPClient(ctx, &pb.DeleteFRPClientRequest{FrpClientId: id, ExpectedVersion: 5})
	require.NoError(t, err)
	frptest.RequireClientNotification(t, b, "a2", id, 6)
}

func TestFRPClientAssignmentAndDeletionClearPreviousRuntime(t *testing.T) {
	a := &frptest.NotificationStream{Sent: make(chan *pb.MasterMessage, 4)}
	b := &frptest.NotificationStream{Sent: make(chan *pb.MasterMessage, 4)}
	ctx, user := frptest.NewContext(t, a)
	frptest.AddAgent(t, ctx, user, "a2", b)
	cache := frpc.NewFRPClientRuntimeCache(ctx.GetApp().GetControlConnections())
	ctx.GetApp().SetFRPClientRuntimeCache(cache)

	created, err := frpclient.CreateFRPClient(ctx, &pb.CreateFRPClientRequest{ConfigMode: pb.FRPConfigMode_FRP_CONFIG_MODE_RAW,
		Name:         "one",
		AgentId:      lo.ToPtr("a1"),
		ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON,
		DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING,
	})
	require.NoError(t, err)
	id := created.Client.GetFrpClientId()
	require.NoError(t, cache.Save("a1", "session", 1, &pb.FRPClientRuntimeInfo{FrpClientId: id}))
	require.NoError(t, cache.Save("a1", "session", 2, &pb.FRPClientRuntimeInfo{FrpClientId: "other"}))
	require.NoError(t, cache.Save("a2", "session-a2", 1, &pb.FRPClientRuntimeInfo{FrpClientId: id}))

	_, err = frpclient.UpdateFRPClient(ctx, &pb.UpdateFRPClientRequest{
		FrpClientId:     id,
		ExpectedVersion: 1,
		AgentId:         lo.ToPtr("a2"),
	})
	require.NoError(t, err)
	require.Nil(t, cache.Get("a1", id))
	require.Nil(t, cache.Get("a2", id))
	require.NotNil(t, cache.Get("a1", "other"))

	require.NoError(t, cache.Save("a2", "session-a2", 3, &pb.FRPClientRuntimeInfo{FrpClientId: id, AttemptedVersion: 2}))
	_, err = frpclient.UpdateFRPClient(ctx, &pb.UpdateFRPClientRequest{
		FrpClientId:     id,
		ExpectedVersion: 2,
		AgentId:         lo.ToPtr(""),
	})
	require.NoError(t, err)
	require.Nil(t, cache.Get("a2", id))

	_, err = frpclient.UpdateFRPClient(ctx, &pb.UpdateFRPClientRequest{
		FrpClientId:     id,
		ExpectedVersion: 3,
		AgentId:         lo.ToPtr("a2"),
	})
	require.NoError(t, err)
	require.NoError(t, cache.Save("a2", "session-a2", 4, &pb.FRPClientRuntimeInfo{FrpClientId: id, AttemptedVersion: 4}))
	_, err = frpclient.DeleteFRPClient(ctx, &pb.DeleteFRPClientRequest{FrpClientId: id, ExpectedVersion: 4})
	require.NoError(t, err)
	require.Nil(t, cache.Get("a2", id))
}
