package client_test

import (
	"testing"

	frpclient "github.com/VaalaCat/frp-panel/biz/master/frp/client"
	"github.com/VaalaCat/frp-panel/internal/testutil/frptest"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/samber/lo"
	"github.com/stretchr/testify/require"
)

func TestFRPClientConfigConversionHandlersPreviewAndNotify(t *testing.T) {
	stream := &frptest.NotificationStream{Sent: make(chan *pb.MasterMessage, 4)}
	ctx, _ := frptest.NewContext(t, stream)
	require.NoError(t, ctx.GetApp().GetDBManager().GetDefaultDB().AutoMigrate(&models.FRPClientProxy{}, &models.FRPClientVisitor{}))
	created, err := frpclient.CreateFRPClient(ctx, &pb.CreateFRPClientRequest{
		Name: "client", AgentId: lo.ToPtr("a1"), ConfigMode: pb.FRPConfigMode_FRP_CONFIG_MODE_RAW,
		RawConfig:    []byte(`{"serverAddr":"frps.example.test","proxies":[{"name":"proxy","type":"tcp","localPort":8080,"remotePort":18080}]}`),
		ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED,
	})
	require.NoError(t, err)
	clientID := created.Client.FrpClientId
	frptest.RequireClientNotification(t, stream, "a1", clientID, 1)

	preview, err := frpclient.PreviewFRPClientConfigConversion(ctx, &pb.PreviewFRPClientConfigConversionRequest{
		FrpClientId: clientID, ExpectedVersion: 1, TargetMode: pb.FRPConfigMode_FRP_CONFIG_MODE_STRUCTURED,
	})
	require.NoError(t, err)
	require.True(t, preview.Validation.Valid, preview.Validation.Errors)
	require.NotEmpty(t, preview.CommonConfigJson)
	require.Len(t, preview.Proxies, 1)
	require.Empty(t, preview.Proxies[0].FrpClientProxyId)
	frptest.RequireNoNotification(t, stream)

	converted, err := frpclient.ConvertFRPClientConfigMode(ctx, &pb.ConvertFRPClientConfigModeRequest{
		FrpClientId: clientID, ExpectedVersion: 1, TargetMode: pb.FRPConfigMode_FRP_CONFIG_MODE_STRUCTURED,
	})
	require.NoError(t, err)
	require.EqualValues(t, 2, converted.Version)
	frptest.RequireClientNotification(t, stream, "a1", clientID, 2)

	preview, err = frpclient.PreviewFRPClientConfigConversion(ctx, &pb.PreviewFRPClientConfigConversionRequest{
		FrpClientId: clientID, ExpectedVersion: 2, TargetMode: pb.FRPConfigMode_FRP_CONFIG_MODE_RAW,
	})
	require.NoError(t, err)
	require.NotEmpty(t, preview.RawConfig)
	frptest.RequireNoNotification(t, stream)
}
