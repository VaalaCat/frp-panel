package server_test

import (
	"testing"

	frpserver "github.com/VaalaCat/frp-panel/biz/master/frp/server"
	"github.com/VaalaCat/frp-panel/internal/testutil/frptest"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/samber/lo"
	"github.com/stretchr/testify/require"
)

func TestFRPServerConfigConversionHandlersAndFailedConversionDoNotNotify(t *testing.T) {
	stream := &frptest.NotificationStream{Sent: make(chan *pb.MasterMessage, 4)}
	ctx, _ := frptest.NewContext(t, stream)
	created, err := frpserver.CreateFRPServer(ctx, &pb.CreateFRPServerRequest{ConnectUrls: []string{"tcp://entry.test:7000"},
		Name: "server", AgentId: lo.ToPtr("a1"), ConfigMode: pb.FRPConfigMode_FRP_CONFIG_MODE_RAW,
		RawConfig: []byte(`{"bindPort":7000}`), ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON,
		DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED,
	})
	require.NoError(t, err)
	serverID := created.Server.FrpServerId
	frptest.RequireServerNotification(t, stream, "a1", serverID, 1)

	preview, err := frpserver.PreviewFRPServerConfigConversion(ctx, &pb.PreviewFRPServerConfigConversionRequest{
		FrpServerId: serverID, ExpectedVersion: 1, TargetMode: pb.FRPConfigMode_FRP_CONFIG_MODE_STRUCTURED,
	})
	require.NoError(t, err)
	require.True(t, preview.Validation.Valid, preview.Validation.Errors)
	require.NotEmpty(t, preview.ServerConfigJson)
	frptest.RequireNoNotification(t, stream)

	converted, err := frpserver.ConvertFRPServerConfigMode(ctx, &pb.ConvertFRPServerConfigModeRequest{
		FrpServerId: serverID, ExpectedVersion: 1, TargetMode: pb.FRPConfigMode_FRP_CONFIG_MODE_STRUCTURED,
	})
	require.NoError(t, err)
	require.EqualValues(t, 2, converted.Version)
	frptest.RequireServerNotification(t, stream, "a1", serverID, 2)

	_, err = frpserver.ConvertFRPServerConfigMode(ctx, &pb.ConvertFRPServerConfigModeRequest{
		FrpServerId: serverID, ExpectedVersion: 1, TargetMode: pb.FRPConfigMode_FRP_CONFIG_MODE_RAW,
	})
	require.Error(t, err)
	frptest.RequireNoNotification(t, stream)

	unbound, err := frpserver.CreateFRPServer(ctx, &pb.CreateFRPServerRequest{ConnectUrls: []string{"tcp://entry.test:7000"},
		Name: "unbound", ConfigMode: pb.FRPConfigMode_FRP_CONFIG_MODE_RAW, RawConfig: []byte(`{"bindPort":7001}`),
		ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED,
	})
	require.NoError(t, err)
	_, err = frpserver.ConvertFRPServerConfigMode(ctx, &pb.ConvertFRPServerConfigModeRequest{
		FrpServerId: unbound.Server.FrpServerId, ExpectedVersion: 1, TargetMode: pb.FRPConfigMode_FRP_CONFIG_MODE_STRUCTURED,
	})
	require.NoError(t, err)
	frptest.RequireNoNotification(t, stream)
}
