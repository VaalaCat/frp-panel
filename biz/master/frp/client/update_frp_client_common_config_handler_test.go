package client_test

import (
	"testing"
	"time"

	frpclient "github.com/VaalaCat/frp-panel/biz/master/frp/client"
	frpproxy "github.com/VaalaCat/frp-panel/biz/master/frp/client/proxy"
	frpvisitor "github.com/VaalaCat/frp-panel/biz/master/frp/client/visitor"
	frpserver "github.com/VaalaCat/frp-panel/biz/master/frp/server"
	"github.com/VaalaCat/frp-panel/internal/testutil/frptest"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/samber/lo"
	"github.com/stretchr/testify/require"
)

func TestStructuredFRPMutationsNotifyOnlyAfterCommit(t *testing.T) {
	stream := &frptest.NotificationStream{Sent: make(chan *pb.MasterMessage, 8)}
	ctx, _ := frptest.NewContext(t, stream)
	db := ctx.GetApp().GetDBManager().GetDefaultDB()
	require.NoError(t, db.AutoMigrate(&models.FRPClientProxy{}, &models.FRPClientVisitor{}))

	client, err := frpclient.CreateFRPClient(ctx, &pb.CreateFRPClientRequest{
		Name: "client", AgentId: lo.ToPtr("a1"), ConfigMode: pb.FRPConfigMode_FRP_CONFIG_MODE_STRUCTURED,
		CommonConfigJson: []byte(`{}`), ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON,
		DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED,
	})
	require.NoError(t, err)
	clientID := client.Client.FrpClientId
	frptest.RequireClientNotification(t, stream, "a1", clientID, 1)

	_, err = frpclient.UpdateFRPClientCommonConfig(ctx, &pb.UpdateFRPClientCommonConfigRequest{FrpClientId: clientID, ExpectedVersion: 1, CommonConfigJson: []byte(`{"serverAddr":"frps.example.test"}`)})
	require.NoError(t, err)
	frptest.RequireClientNotification(t, stream, "a1", clientID, 2)
	_, err = frpproxy.CreateFRPClientProxy(ctx, &pb.CreateFRPClientProxyRequest{FrpClientId: clientID, ExpectedVersion: 2, TypedConfigJson: structuredProxyJSON})
	require.NoError(t, err)
	frptest.RequireClientNotification(t, stream, "a1", clientID, 3)
	_, err = frpvisitor.CreateFRPClientVisitor(ctx, &pb.CreateFRPClientVisitorRequest{FrpClientId: clientID, ExpectedVersion: 3, TypedConfigJson: structuredVisitorJSON})
	require.NoError(t, err)
	frptest.RequireClientNotification(t, stream, "a1", clientID, 4)

	server, err := frpserver.CreateFRPServer(ctx, &pb.CreateFRPServerRequest{ConnectUrls: []string{"tcp://entry.test:7000"},
		Name: "server", AgentId: lo.ToPtr("a1"), ConfigMode: pb.FRPConfigMode_FRP_CONFIG_MODE_STRUCTURED,
		ServerConfigJson: []byte(`{"bindPort":7000}`), ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON,
		DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED,
	})
	require.NoError(t, err)
	serverID := server.Server.FrpServerId
	frptest.RequireServerNotification(t, stream, "a1", serverID, 1)
	_, err = frpserver.UpdateFRPServerStructuredConfig(ctx, &pb.UpdateFRPServerStructuredConfigRequest{FrpServerId: serverID, ExpectedVersion: 1, ServerConfigJson: []byte(`{"bindPort":7001}`)})
	require.NoError(t, err)
	frptest.RequireServerNotification(t, stream, "a1", serverID, 2)

	_, err = frpclient.UpdateFRPClientCommonConfig(ctx, &pb.UpdateFRPClientCommonConfigRequest{FrpClientId: clientID, ExpectedVersion: 1, CommonConfigJson: []byte(`{}`)})
	require.Error(t, err)
	_, err = frpproxy.CreateFRPClientProxy(ctx, &pb.CreateFRPClientProxyRequest{FrpClientId: clientID, ExpectedVersion: 4, TypedConfigJson: []byte(`{"name":"bad","type":"http","localPort":8080}`)})
	require.Error(t, err)
	require.NoError(t, db.Exec("CREATE TRIGGER reject_structured_proxy BEFORE INSERT ON frp_client_proxies BEGIN SELECT RAISE(ABORT, 'write failed'); END").Error)
	_, err = frpproxy.CreateFRPClientProxy(ctx, &pb.CreateFRPClientProxyRequest{FrpClientId: clientID, ExpectedVersion: 4, TypedConfigJson: updatedProxyJSON})
	require.Error(t, err)

	select {
	case message := <-stream.Sent:
		t.Fatalf("failed mutation sent notification: %v", message)
	case <-time.After(30 * time.Millisecond):
	}
}
