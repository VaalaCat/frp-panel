package server_test

import (
	"encoding/json"
	"testing"
	"time"

	frpserver "github.com/VaalaCat/frp-panel/biz/master/frp/server"
	"github.com/VaalaCat/frp-panel/internal/testutil/frptest"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/VaalaCat/frp-panel/services/frps"
	"github.com/samber/lo"
	"github.com/stretchr/testify/require"
)

func TestFRPServerAtomicConfigAndAuthUpdate(t *testing.T) {
	stream := &frptest.NotificationStream{Sent: make(chan *pb.MasterMessage, 8)}
	ctx, user := frptest.NewContext(t, stream)
	created, err := frpserver.CreateFRPServer(ctx, &pb.CreateFRPServerRequest{ConnectUrls: []string{"tcp://entry.test:7000"},
		Name: "public", AgentId: lo.ToPtr("a1"), PlatformAuth: true,
		ConfigMode:       pb.FRPConfigMode_FRP_CONFIG_MODE_STRUCTURED,
		ConfigFormat:     pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON,
		DesiredState:     pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING,
		ServerConfigJson: []byte(`{"bindPort":7000,"transport":{"maxPoolCount":17}}`),
	})
	require.NoError(t, err)
	frptest.RequireServerNotification(t, stream, "a1", created.Server.FrpServerId, 1)
	updated, err := frpserver.UpdateFRPServer(ctx, &pb.UpdateFRPServerRequest{
		FrpServerId: created.Server.FrpServerId, ExpectedVersion: 1,
		PlatformAuth:     lo.ToPtr(false),
		ServerConfigJson: []byte(`{"bindPort":7000,"vhostHTTPPort":8080,"auth":{"token":"native"},"transport":{"maxPoolCount":17}}`),
	})
	require.NoError(t, err)
	require.EqualValues(t, 2, updated.Server.Version)
	require.False(t, updated.Server.PlatformAuth)
	frptest.RequireServerNotification(t, stream, "a1", created.Server.FrpServerId, 2)
	record, err := dao.NewQuery(ctx).GetFRPServer(user, created.Server.FrpServerId)
	require.NoError(t, err)
	require.Equal(t, "native", record.ServerConfig.Data().Auth.Token)
	require.Equal(t, 8080, record.ServerConfig.Data().VhostHTTPPort)
	require.EqualValues(t, 17, record.ServerConfig.Data().Transport.MaxPoolCount)
	before, err := json.Marshal(record.ServerConfig.Data())
	require.NoError(t, err)
	_, err = frpserver.UpdateFRPServer(ctx, &pb.UpdateFRPServerRequest{
		FrpServerId: created.Server.FrpServerId, ExpectedVersion: 2,
		PlatformAuth: lo.ToPtr(true), ServerConfigJson: []byte(`{"bindPort":70000}`),
	})
	require.Error(t, err)
	record, err = dao.NewQuery(ctx).GetFRPServer(user, created.Server.FrpServerId)
	require.NoError(t, err)
	after, err := json.Marshal(record.ServerConfig.Data())
	require.NoError(t, err)
	require.Equal(t, before, after)
	require.False(t, record.PlatformAuth)
	require.EqualValues(t, 2, record.Version)
	require.Empty(t, stream.Sent)
}

func TestFRPServerBlockingRejectsRawWrite(t *testing.T) {
	stream := &frptest.NotificationStream{Sent: make(chan *pb.MasterMessage, 8)}
	ctx, user := frptest.NewContext(t, stream)
	request := &pb.CreateFRPServerRequest{ConnectUrls: []string{"tcp://entry.test:7000"},
		Name: "advanced", AgentId: lo.ToPtr("a1"),
		ConfigMode:   pb.FRPConfigMode_FRP_CONFIG_MODE_RAW,
		ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_TOML,
		DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING,
		RawConfig:    []byte("# keep comment\nbindPort = 70000\nfutureOption = true\n"),
	}
	_, err := frpserver.CreateFRPServer(ctx, request)
	require.Error(t, err)
	require.Empty(t, stream.Sent)
	request.RawConfig = []byte("# keep comment\nbindPort = 7000\nfutureOption = true\n")
	created, err := frpserver.CreateFRPServer(ctx, request)
	require.NoError(t, err)
	frptest.RequireServerNotification(t, stream, "a1", created.Server.FrpServerId, 1)
	_, err = frpserver.UpdateFRPServer(ctx, &pb.UpdateFRPServerRequest{
		FrpServerId: created.Server.FrpServerId, ExpectedVersion: 1,
		RawConfig: []byte("bindPort = 70000\nfutureOption = true\n"),
	})
	require.Error(t, err)
	record, err := dao.NewQuery(ctx).GetFRPServer(user, created.Server.FrpServerId)
	require.NoError(t, err)
	require.Equal(t, request.RawConfig, record.RawConfig)
	require.EqualValues(t, 1, record.Version)
	require.Empty(t, stream.Sent)
	valid := []byte("# advanced update\nbindPort = 7001\nfutureOption = true\n")
	updated, err := frpserver.UpdateFRPServer(ctx, &pb.UpdateFRPServerRequest{
		FrpServerId: created.Server.FrpServerId, ExpectedVersion: 1, RawConfig: valid,
	})
	require.NoError(t, err)
	require.Equal(t, valid, updated.Server.RawConfig)
}

func TestFRPServerNotificationsFollowAssignmentAndDeletion(t *testing.T) {
	a := &frptest.NotificationStream{Sent: make(chan *pb.MasterMessage, 8)}
	b := &frptest.NotificationStream{Sent: make(chan *pb.MasterMessage, 8)}
	ctx, user := frptest.NewContext(t, a)
	frptest.AddAgent(t, ctx, user, "a2", b)

	created, err := frpserver.CreateFRPServer(ctx, &pb.CreateFRPServerRequest{ConnectUrls: []string{"tcp://entry.test:7000"}, ConfigMode: pb.FRPConfigMode_FRP_CONFIG_MODE_RAW, Name: "one", AgentId: lo.ToPtr("a1"), ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING})
	require.NoError(t, err)
	id := created.Server.FrpServerId
	frptest.RequireServerNotification(t, a, "a1", id, 1)

	_, err = frpserver.UpdateFRPServer(ctx, &pb.UpdateFRPServerRequest{FrpServerId: id, ExpectedVersion: 1, Name: lo.ToPtr("renamed")})
	require.NoError(t, err)
	frptest.RequireServerNotification(t, a, "a1", id, 2)

	_, err = frpserver.UpdateFRPServer(ctx, &pb.UpdateFRPServerRequest{FrpServerId: id, ExpectedVersion: 2, AgentId: lo.ToPtr("a2")})
	require.NoError(t, err)
	frptest.RequireServerNotification(t, a, "a1", id, 3)
	frptest.RequireServerNotification(t, b, "a2", id, 3)

	_, err = frpserver.UpdateFRPServer(ctx, &pb.UpdateFRPServerRequest{FrpServerId: id, ExpectedVersion: 3, AgentId: lo.ToPtr("")})
	require.NoError(t, err)
	frptest.RequireServerNotification(t, b, "a2", id, 4)

	_, err = frpserver.UpdateFRPServer(ctx, &pb.UpdateFRPServerRequest{FrpServerId: id, ExpectedVersion: 4, AgentId: lo.ToPtr("a2")})
	require.NoError(t, err)
	frptest.RequireServerNotification(t, b, "a2", id, 5)

	_, err = frpserver.DeleteFRPServer(ctx, &pb.DeleteFRPServerRequest{FrpServerId: id, ExpectedVersion: 5})
	require.NoError(t, err)
	frptest.RequireServerNotification(t, b, "a2", id, 6)
}

func TestFRPServerAssignmentAndDeletionClearPreviousRuntime(t *testing.T) {
	a := &frptest.NotificationStream{Sent: make(chan *pb.MasterMessage, 4)}
	b := &frptest.NotificationStream{Sent: make(chan *pb.MasterMessage, 4)}
	ctx, user := frptest.NewContext(t, a)
	frptest.AddAgent(t, ctx, user, "a2", b)
	cache := frps.NewFRPServerRuntimeCache(ctx.GetApp().GetControlConnections())
	ctx.GetApp().SetFRPServerRuntimeCache(cache)

	created, err := frpserver.CreateFRPServer(ctx, &pb.CreateFRPServerRequest{ConnectUrls: []string{"tcp://entry.test:7000"}, ConfigMode: pb.FRPConfigMode_FRP_CONFIG_MODE_RAW,
		Name:         "one",
		AgentId:      lo.ToPtr("a1"),
		ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON,
		DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING,
	})
	require.NoError(t, err)
	id := created.Server.GetFrpServerId()
	require.NoError(t, cache.Save("a1", "session", 1, &pb.FRPServerRuntimeInfo{FrpServerId: id}))
	require.NoError(t, cache.Save("a1", "session", 2, &pb.FRPServerRuntimeInfo{FrpServerId: "other"}))
	require.NoError(t, cache.Save("a2", "session-a2", 1, &pb.FRPServerRuntimeInfo{FrpServerId: id}))

	_, err = frpserver.UpdateFRPServer(ctx, &pb.UpdateFRPServerRequest{
		FrpServerId:     id,
		ExpectedVersion: 1,
		AgentId:         lo.ToPtr("a2"),
	})
	require.NoError(t, err)
	require.Nil(t, cache.Get("a1", id))
	require.Nil(t, cache.Get("a2", id))
	require.NotNil(t, cache.Get("a1", "other"))

	require.NoError(t, cache.Save("a2", "session-a2", 3, &pb.FRPServerRuntimeInfo{FrpServerId: id, AttemptedVersion: 2}))
	_, err = frpserver.UpdateFRPServer(ctx, &pb.UpdateFRPServerRequest{
		FrpServerId:     id,
		ExpectedVersion: 2,
		AgentId:         lo.ToPtr(""),
	})
	require.NoError(t, err)
	require.Nil(t, cache.Get("a2", id))

	_, err = frpserver.UpdateFRPServer(ctx, &pb.UpdateFRPServerRequest{
		FrpServerId:     id,
		ExpectedVersion: 3,
		AgentId:         lo.ToPtr("a2"),
	})
	require.NoError(t, err)
	require.NoError(t, cache.Save("a2", "session-a2", 4, &pb.FRPServerRuntimeInfo{FrpServerId: id, AttemptedVersion: 4}))
	_, err = frpserver.DeleteFRPServer(ctx, &pb.DeleteFRPServerRequest{FrpServerId: id, ExpectedVersion: 4})
	require.NoError(t, err)
	require.Nil(t, cache.Get("a2", id))
}

func TestFRPServerNoNotificationForUnboundOrFailedSave(t *testing.T) {
	stream := &frptest.NotificationStream{Sent: make(chan *pb.MasterMessage, 2)}
	ctx, user := frptest.NewContext(t, stream)
	unbound, err := frpserver.CreateFRPServer(ctx, &pb.CreateFRPServerRequest{ConnectUrls: []string{"tcp://entry.test:7000"}, ConfigMode: pb.FRPConfigMode_FRP_CONFIG_MODE_RAW, Name: "unbound", ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING})
	require.NoError(t, err)
	require.Nil(t, unbound.Server.AgentId)
	record := &models.FRPServer{ConfigMode: models.FRPConfigModeRaw, FRPServerID: "bound", Name: "one", AgentID: lo.ToPtr("a1"), ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING}
	require.NoError(t, dao.NewMutation(ctx).CreateFRPServer(user, record))
	cache := frps.NewFRPServerRuntimeCache(ctx.GetApp().GetControlConnections())
	ctx.GetApp().SetFRPServerRuntimeCache(cache)
	require.NoError(t, cache.Save("a1", "session", 1, &pb.FRPServerRuntimeInfo{FrpServerId: record.FRPServerID}))
	db := ctx.GetApp().GetDBManager().GetDefaultDB()
	require.NoError(t, db.Exec("CREATE TRIGGER reject_frp_server_create BEFORE INSERT ON frp_servers BEGIN SELECT RAISE(ABORT, 'write failed'); END").Error)
	_, err = frpserver.CreateFRPServer(ctx, &pb.CreateFRPServerRequest{ConnectUrls: []string{"tcp://entry.test:7000"}, ConfigMode: pb.FRPConfigMode_FRP_CONFIG_MODE_RAW, Name: "failed", AgentId: lo.ToPtr("a1"), ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING})
	require.Error(t, err)
	require.NotNil(t, cache.Get("a1", record.FRPServerID))
	require.NoError(t, db.Exec("CREATE TRIGGER reject_frp_server_update BEFORE UPDATE ON frp_servers BEGIN SELECT RAISE(ABORT, 'write failed'); END").Error)
	_, err = frpserver.UpdateFRPServer(ctx, &pb.UpdateFRPServerRequest{FrpServerId: record.FRPServerID, ExpectedVersion: 1, AgentId: lo.ToPtr("")})
	require.Error(t, err)
	require.NotNil(t, cache.Get("a1", record.FRPServerID))
	require.NoError(t, db.Exec("CREATE TRIGGER reject_frp_server_delete BEFORE DELETE ON frp_servers BEGIN SELECT RAISE(ABORT, 'write failed'); END").Error)
	_, err = frpserver.DeleteFRPServer(ctx, &pb.DeleteFRPServerRequest{FrpServerId: record.FRPServerID, ExpectedVersion: 1})
	require.Error(t, err)
	require.NotNil(t, cache.Get("a1", record.FRPServerID))
	select {
	case message := <-stream.Sent:
		t.Fatalf("unexpected notification: %v", message)
	case <-time.After(30 * time.Millisecond):
	}
}

func TestFRPServerAddressUpdatePresence(t *testing.T) {
	ctx, _ := frptest.NewContext(t, &frptest.NotificationStream{Sent: make(chan *pb.MasterMessage, 8)})
	created, err := frpserver.CreateFRPServer(ctx, &pb.CreateFRPServerRequest{
		Name: "entry", ConnectUrls: []string{"tcp://entry.test:7000", "quic://[2001:db8::1]:7001"}, AccessHosts: []string{"entry.test", "203.0.113.10"},
		ConfigMode: pb.FRPConfigMode_FRP_CONFIG_MODE_STRUCTURED, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON,
		DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED, ServerConfigJson: []byte(`{"bindPort":7000}`),
	})
	require.NoError(t, err)
	updated, err := frpserver.UpdateFRPServer(ctx, &pb.UpdateFRPServerRequest{FrpServerId: created.Server.FrpServerId, ExpectedVersion: 1, Name: lo.ToPtr("renamed")})
	require.NoError(t, err)
	require.Equal(t, created.Server.ConnectUrls, updated.Server.ConnectUrls)
	require.Equal(t, created.Server.AccessHosts, updated.Server.AccessHosts)
	cleared, err := frpserver.UpdateFRPServer(ctx, &pb.UpdateFRPServerRequest{FrpServerId: created.Server.FrpServerId, ExpectedVersion: 2, AccessHosts: &pb.FRPServerAddressList{}})
	require.NoError(t, err)
	require.Empty(t, cleared.Server.AccessHosts)
	require.Equal(t, created.Server.ConnectUrls, cleared.Server.ConnectUrls)
	for _, urls := range [][]string{nil, {"tcp://entry.test:7000", ""}, {"tcp://entry.test:7000", "tcp://entry.test:7000"}, {"tcp://entry.test:70000"}} {
		_, err = frpserver.UpdateFRPServer(ctx, &pb.UpdateFRPServerRequest{FrpServerId: created.Server.FrpServerId, ExpectedVersion: 3, ConnectUrls: &pb.FRPServerAddressList{Values: urls}})
		require.Error(t, err)
	}
	_, err = frpserver.CreateFRPServer(ctx, &pb.CreateFRPServerRequest{Name: "missing addresses"})
	require.Error(t, err)
}

func TestUpdateFRPServerModeAndAuthAreAtomic(t *testing.T) {
	stream := &frptest.NotificationStream{Sent: make(chan *pb.MasterMessage, 8)}
	ctx, user := frptest.NewContext(t, stream)
	created, err := frpserver.CreateFRPServer(ctx, &pb.CreateFRPServerRequest{
		Name: "香港入口", AgentId: lo.ToPtr("a1"), ConnectUrls: []string{"tcp://entry.test:7000"}, PlatformAuth: true,
		ConfigMode: pb.FRPConfigMode_FRP_CONFIG_MODE_STRUCTURED, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON,
		DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING, ServerConfigJson: []byte(`{"bindPort":7000}`),
	})
	require.NoError(t, err)
	preview, err := frpserver.PreviewFRPServerConfigConversion(ctx, &pb.PreviewFRPServerConfigConversionRequest{FrpServerId: created.Server.FrpServerId, ExpectedVersion: 1, TargetMode: pb.FRPConfigMode_FRP_CONFIG_MODE_RAW})
	require.NoError(t, err)
	require.True(t, preview.Validation.Valid)
	unchanged, err := dao.NewQuery(ctx).GetFRPServer(user, created.Server.FrpServerId)
	require.NoError(t, err)
	require.True(t, unchanged.PlatformAuth)
	require.EqualValues(t, 1, unchanged.Version)
	raw := []byte("# keep comment\nbindPort = 7001\n[auth]\ntoken = \"native\"\n[log]\nlevel = \"debug\"\n")
	request := &pb.UpdateFRPServerRequest{FrpServerId: created.Server.FrpServerId, ExpectedVersion: 1,
		ConfigMode: lo.ToPtr(pb.FRPConfigMode_FRP_CONFIG_MODE_RAW), ConfigFormat: lo.ToPtr(pb.FRPConfigFormat_FRP_CONFIG_FORMAT_TOML), RawConfig: raw}
	updated, err := frpserver.UpdateFRPServer(ctx, request)
	require.NoError(t, err)
	require.EqualValues(t, 2, updated.Server.Version)
	require.True(t, updated.Server.PlatformAuth)
	record, err := dao.NewQuery(ctx).GetFRPServer(user, created.Server.FrpServerId)
	require.NoError(t, err)
	require.Equal(t, models.FRPConfigModeRaw, record.ConfigMode)
	require.Equal(t, raw, record.RawConfig)
	_, err = frpserver.UpdateFRPServer(ctx, &pb.UpdateFRPServerRequest{FrpServerId: record.FRPServerID, ExpectedVersion: 1, ConfigMode: lo.ToPtr(pb.FRPConfigMode_FRP_CONFIG_MODE_STRUCTURED), ServerConfigJson: []byte(`{"bindPort":7002}`)})
	require.ErrorIs(t, err, dao.ErrFRPServerVersionConflict)
	record, err = dao.NewQuery(ctx).GetFRPServer(user, record.FRPServerID)
	require.NoError(t, err)
	require.Equal(t, raw, record.RawConfig)
	require.EqualValues(t, 2, record.Version)
	projection := []byte(`{"bindPort":7001,"auth":{"token":"native"},"log":{"level":"debug"}}`)
	_, err = frpserver.UpdateFRPServer(ctx, &pb.UpdateFRPServerRequest{FrpServerId: record.FRPServerID, ExpectedVersion: 2, ConfigMode: lo.ToPtr(pb.FRPConfigMode_FRP_CONFIG_MODE_STRUCTURED), ServerConfigJson: projection, RawConfig: raw})
	require.Error(t, err)
	updated, err = frpserver.UpdateFRPServer(ctx, &pb.UpdateFRPServerRequest{FrpServerId: record.FRPServerID, ExpectedVersion: 2, ConfigMode: lo.ToPtr(pb.FRPConfigMode_FRP_CONFIG_MODE_STRUCTURED), ServerConfigJson: projection})
	require.NoError(t, err)
	require.EqualValues(t, 3, updated.Server.Version)
	require.Empty(t, updated.Server.RawConfig)
	require.True(t, updated.Server.PlatformAuth)
	record, err = dao.NewQuery(ctx).GetFRPServer(user, record.FRPServerID)
	require.NoError(t, err)
	require.Equal(t, "native", record.ServerConfig.Data().Auth.Token)
	require.Equal(t, "debug", record.ServerConfig.Data().Log.Level)
}
