package client_test

import (
	"context"
	"errors"
	"testing"
	"time"

	frpclient "github.com/VaalaCat/frp-panel/biz/master/frp/client"
	frpserver "github.com/VaalaCat/frp-panel/biz/master/frp/server"
	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/internal/testutil/frptest"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/glebarez/sqlite"
	"github.com/samber/lo"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestFRPClientHandlersInvalidUserAndNilRequests(t *testing.T) {
	for _, user := range []*models.UserEntity{nil, {UserID: 1, Status: models.STATUS_BANED}} {
		ctx := app.NewContext(context.WithValue(context.Background(), defs.UserInfoKey, user), app.NewApp())
		_, err := frpclient.CreateFRPClient(ctx, &pb.CreateFRPClientRequest{ConfigMode: pb.FRPConfigMode_FRP_CONFIG_MODE_RAW, Name: "a", ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING})
		require.Error(t, err)
		_, err = frpclient.GetFRPClient(ctx, &pb.GetFRPClientRequest{FrpClientId: "a"})
		require.Error(t, err)
		_, err = frpclient.ListFRPClients(ctx, &pb.ListFRPClientsRequest{})
		require.Error(t, err)
		_, err = frpclient.UpdateFRPClient(ctx, &pb.UpdateFRPClientRequest{FrpClientId: "a", ExpectedVersion: 1, Name: lo.ToPtr("new")})
		require.Error(t, err)
		_, err = frpclient.DeleteFRPClient(ctx, &pb.DeleteFRPClientRequest{FrpClientId: "a", ExpectedVersion: 1})
		require.Error(t, err)
		_, err = frpclient.UpdateFRPClientCommonConfig(ctx, &pb.UpdateFRPClientCommonConfigRequest{FrpClientId: "a", ExpectedVersion: 1, CommonConfigJson: []byte(`{}`)})
		require.Error(t, err)
	}
	ctx := app.NewContext(context.WithValue(context.Background(), defs.UserInfoKey, &models.UserEntity{UserID: 1}), app.NewApp())
	require.NotPanics(t, func() { _, err := frpclient.CreateFRPClient(ctx, nil); require.Error(t, err) })
	require.NotPanics(t, func() { _, err := frpclient.GetFRPClient(ctx, nil); require.Error(t, err) })
	require.NotPanics(t, func() { _, err := frpclient.UpdateFRPClient(ctx, nil); require.Error(t, err) })
	require.NotPanics(t, func() { _, err := frpclient.DeleteFRPClient(ctx, nil); require.Error(t, err) })
	require.NotPanics(t, func() { _, err := frpclient.UpdateFRPClientCommonConfig(ctx, nil); require.Error(t, err) })
}

func TestFRPClientHandlersDatabaseFailure(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	require.NoError(t, sqlDB.Close())
	dbm := models.NewDBManager(defs.DBTypeSQLite3)
	dbm.SetDB(defs.DBTypeSQLite3, defs.DBRoleDefault, db)
	instance := app.NewApp()
	instance.SetDBManager(dbm)
	ctx := app.NewContext(context.WithValue(context.Background(), defs.UserInfoKey, &models.UserEntity{UserID: 1}), instance)
	created, err := frpclient.CreateFRPClient(ctx, &pb.CreateFRPClientRequest{ConfigMode: pb.FRPConfigMode_FRP_CONFIG_MODE_RAW, Name: "a", ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING})
	require.Error(t, err)
	require.Nil(t, created)
	_, err = frpclient.GetFRPClient(ctx, &pb.GetFRPClientRequest{FrpClientId: "a"})
	require.Error(t, err)
	_, err = frpclient.ListFRPClients(ctx, nil)
	require.Error(t, err)
	_, err = frpclient.UpdateFRPClient(ctx, &pb.UpdateFRPClientRequest{FrpClientId: "a", ExpectedVersion: 1, Name: lo.ToPtr("new")})
	require.Error(t, err)
	_, err = frpclient.DeleteFRPClient(ctx, &pb.DeleteFRPClientRequest{FrpClientId: "a", ExpectedVersion: 1})
	require.Error(t, err)
}

func TestCreateFRPConfigMode(t *testing.T) {
	ctx, _ := frptest.NewContext(t, &frptest.NotificationStream{Sent: make(chan *pb.MasterMessage, 1)})

	for _, mode := range []pb.FRPConfigMode{
		pb.FRPConfigMode_FRP_CONFIG_MODE_UNSPECIFIED,
		pb.FRPConfigMode_FRP_CONFIG_MODE_STRUCTURED,
	} {
		_, err := frpclient.CreateFRPClient(ctx, &pb.CreateFRPClientRequest{Name: "client", ConfigMode: mode, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING})
		require.Error(t, err)
		_, err = frpserver.CreateFRPServer(ctx, &pb.CreateFRPServerRequest{ConnectUrls: []string{"tcp://entry.test:7000"}, Name: "server", ConfigMode: mode, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING})
		require.Error(t, err)
	}
	_, err := frpclient.CreateFRPClient(ctx, &pb.CreateFRPClientRequest{Name: "client", ConfigMode: pb.FRPConfigMode_FRP_CONFIG_MODE_RAW, CommonConfigJson: []byte("{}"), ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING})
	require.Error(t, err)
	_, err = frpserver.CreateFRPServer(ctx, &pb.CreateFRPServerRequest{ConnectUrls: []string{"tcp://entry.test:7000"}, Name: "server", ConfigMode: pb.FRPConfigMode_FRP_CONFIG_MODE_RAW, ServerConfigJson: []byte("{}"), ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING})
	require.Error(t, err)

	client, err := frpclient.CreateFRPClient(ctx, &pb.CreateFRPClientRequest{Name: "client", ConfigMode: pb.FRPConfigMode_FRP_CONFIG_MODE_RAW, RawConfig: []byte("invalid"), ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_TOML, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING})
	require.NoError(t, err)
	require.Equal(t, pb.FRPConfigMode_FRP_CONFIG_MODE_RAW, client.Client.ConfigMode)
	require.Equal(t, []byte("invalid"), client.Client.RawConfig)

	server, err := frpserver.CreateFRPServer(ctx, &pb.CreateFRPServerRequest{ConnectUrls: []string{"tcp://entry.test:7000"}, Name: "server", ConfigMode: pb.FRPConfigMode_FRP_CONFIG_MODE_RAW, RawConfig: []byte("invalid"), ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_YAML, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING})
	require.NoError(t, err)
	require.Equal(t, pb.FRPConfigMode_FRP_CONFIG_MODE_RAW, server.Server.ConfigMode)
	require.Equal(t, []byte("invalid"), server.Server.RawConfig)
}

func TestStructuredFRPCreateValidatesConfig(t *testing.T) {
	ctx, _ := frptest.NewContext(t, &frptest.NotificationStream{Sent: make(chan *pb.MasterMessage, 1)})
	for _, commonJSON := range [][]byte{nil} {
		_, err := frpclient.CreateFRPClient(ctx, &pb.CreateFRPClientRequest{
			Name: "client", ConfigMode: pb.FRPConfigMode_FRP_CONFIG_MODE_STRUCTURED, CommonConfigJson: commonJSON,
			ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED,
		})
		require.Error(t, err)
	}
	_, err := frpclient.CreateFRPClient(ctx, &pb.CreateFRPClientRequest{
		Name: "agent-incompatible", ConfigMode: pb.FRPConfigMode_FRP_CONFIG_MODE_STRUCTURED,
		CommonConfigJson: []byte(`{"webServer":{"port":7400}}`), ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON,
		DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED,
	})
	require.NoError(t, err)
	_, err = frpclient.CreateFRPClient(ctx, &pb.CreateFRPClientRequest{
		Name: "client-with-unknown", ConfigMode: pb.FRPConfigMode_FRP_CONFIG_MODE_STRUCTURED,
		CommonConfigJson: []byte(`{"unknown":true}`), ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON,
		DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED,
	})
	require.NoError(t, err)
	_, err = frpserver.CreateFRPServer(ctx, &pb.CreateFRPServerRequest{ConnectUrls: []string{"tcp://entry.test:7000"},
		Name: "server", ConfigMode: pb.FRPConfigMode_FRP_CONFIG_MODE_STRUCTURED, ServerConfigJson: []byte(`{"bindPort":-1}`),
		ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED,
	})
	require.Error(t, err)
}

func TestFRPClientNotificationFailureKeepsCommittedChanges(t *testing.T) {
	stream := &frptest.NotificationStream{Sent: make(chan *pb.MasterMessage, 1), Err: errors.New("send failed")}
	ctx, user := frptest.NewContext(t, stream)
	connector := ctx.GetApp().GetControlConnections().Get("a1")
	response, err := frpclient.CreateFRPClient(ctx, &pb.CreateFRPClientRequest{ConfigMode: pb.FRPConfigMode_FRP_CONFIG_MODE_RAW, Name: "one", AgentId: lo.ToPtr("a1"), ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING})
	require.NoError(t, err)
	select {
	case <-stream.Sent:
	case <-time.After(time.Second):
		t.Fatal("notification was not attempted")
	}
	record, err := dao.NewQuery(ctx).GetFRPClient(user, response.Client.FrpClientId)
	require.NoError(t, err)
	require.EqualValues(t, 1, record.Version)
	require.Eventually(t, func() bool { return connector.TerminalError() != nil }, time.Second, time.Millisecond)
	_, err = frpclient.UpdateFRPClient(ctx, &pb.UpdateFRPClientRequest{FrpClientId: record.FRPClientID, ExpectedVersion: 1, Name: lo.ToPtr("updated")})
	require.NoError(t, err)
	record, err = dao.NewQuery(ctx).GetFRPClient(user, response.Client.FrpClientId)
	require.NoError(t, err)
	require.Equal(t, "updated", record.Name)
	require.EqualValues(t, 2, record.Version)
	_, err = frpclient.DeleteFRPClient(ctx, &pb.DeleteFRPClientRequest{FrpClientId: record.FRPClientID, ExpectedVersion: 2})
	require.NoError(t, err)
	_, err = dao.NewQuery(ctx).GetFRPClient(user, response.Client.FrpClientId)
	require.ErrorIs(t, err, gorm.ErrRecordNotFound)
}
