package client_test

import (
	"testing"

	frpclient "github.com/VaalaCat/frp-panel/biz/master/frp/client"
	"github.com/VaalaCat/frp-panel/internal/testutil/frptest"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/VaalaCat/frp-panel/services/frpconfig"
	"github.com/samber/lo"
	"github.com/stretchr/testify/require"
)

func TestFRPClientCreateAndCommonConfigUseCurrentUser(t *testing.T) {
	ctx, owner := frptest.NewContext(t, &frptest.NotificationStream{Sent: make(chan *pb.MasterMessage, 16)})
	owner.UserName = "alice"
	created, err := frpclient.CreateFRPClient(ctx, &pb.CreateFRPClientRequest{
		Name:             "edge connector",
		AgentId:          lo.ToPtr("a1"),
		ConfigMode:       pb.FRPConfigMode_FRP_CONFIG_MODE_STRUCTURED,
		ConfigFormat:     pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON,
		DesiredState:     pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING,
		CommonConfigJson: []byte(`{"user":"manual-prefix","serverAddr":"external.example.test","serverPort":7000,"auth":{"method":"token","token":"external-secret"}}`),
	})
	require.NoError(t, err)
	clientID := created.Client.FrpClientId
	pulled, err := frpclient.PullFRPClientConfig(ctx, &pb.PullFRPClientConfigRequest{
		Base:        &pb.AgentBase{AgentId: "a1", Secret: "secret"},
		FrpClientId: clientID,
	})
	require.NoError(t, err)
	config, validation := frpconfig.ParseClientRaw(pulled.Client.RawConfig)
	require.True(t, validation.Valid, validation.Errors)
	require.Equal(t, "alice", config.Common.User)
	require.Equal(t, "external-secret", config.Common.Auth.Token)

	updated, err := frpclient.UpdateFRPClientCommonConfig(ctx, &pb.UpdateFRPClientCommonConfigRequest{
		FrpClientId:      clientID,
		ExpectedVersion:  1,
		CommonConfigJson: []byte(`{"user":"another-prefix","serverAddr":"external.example.test","serverPort":7000,"log":{"level":"debug"},"auth":{"method":"token","token":"external-secret"}}`),
	})
	require.NoError(t, err)
	require.EqualValues(t, 2, updated.Version)
	built, err := frpclient.BuildFRPClientConfig(ctx, &pb.BuildFRPClientConfigRequest{FrpClientId: clientID})
	require.NoError(t, err)
	config, validation = frpconfig.ParseClientRaw(built.Config)
	require.True(t, validation.Valid, validation.Errors)
	require.Equal(t, "alice", config.Common.User)
	require.Equal(t, "debug", config.Common.Log.Level)
	require.Equal(t, "external.example.test", config.Common.ServerAddr)
	require.Equal(t, "external-secret", config.Common.Auth.Token)

	_, err = frpclient.UpdateFRPClientCommonConfig(ctx, &pb.UpdateFRPClientCommonConfigRequest{
		FrpClientId:      clientID,
		ExpectedVersion:  1,
		CommonConfigJson: []byte(`{"user":"stale-prefix","log":{"level":"error"}}`),
	})
	require.ErrorIs(t, err, dao.ErrFRPClientVersionConflict)
	saved, err := dao.NewQuery(ctx).GetFRPClient(owner, clientID)
	require.NoError(t, err)
	require.EqualValues(t, 2, saved.Version)
	require.Equal(t, "alice", saved.CommonConfig.Data().User)
	require.Equal(t, "debug", saved.CommonConfig.Data().Log.Level)
}
