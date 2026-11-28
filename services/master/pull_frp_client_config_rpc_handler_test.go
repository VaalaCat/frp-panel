package master

import (
	"context"
	"testing"
	"time"

	bizagent "github.com/VaalaCat/frp-panel/biz/agent"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/frpconfig"
	v1 "github.com/fatedier/frp/pkg/config/v1"
	"github.com/samber/lo"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gorm.io/datatypes"
)

func TestPullStructuredFRPConfigBuildsCompleteJSON(t *testing.T) {
	instance := newFRPRPCTestApp(t)
	db := instance.GetDBManager().GetDefaultDB()
	clientRecord := &models.FRPClient{
		FRPClientID: "structured-client", Name: "structured-client", AgentID: lo.ToPtr("a1"), TenantID: 1, OwnerUserID: 1,
		ConfigMode: models.FRPConfigModeStructured, CommonConfig: datatypes.NewJSONType(v1.ClientCommonConfig{ServerAddr: "frps.example.test"}),
		ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING, Version: 7,
	}
	serverRecord := &models.FRPServer{
		FRPServerID: "structured-server", Name: "structured-server", AgentID: lo.ToPtr("a1"), TenantID: 1, OwnerUserID: 1,
		ConfigMode: models.FRPConfigModeStructured, ServerConfig: datatypes.NewJSONType(v1.ServerConfig{BindPort: 7000}),
		ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING, Version: 8,
	}
	require.NoError(t, db.Create(clientRecord).Error)
	require.NoError(t, db.Create(serverRecord).Error)
	proxyConfig, err := models.NewFRPClientProxyConfig(&v1.TCPProxyConfig{
		ProxyBaseConfig: v1.ProxyBaseConfig{Name: "proxy", Type: string(v1.ProxyTypeTCP), ProxyBackend: v1.ProxyBackend{LocalPort: 8080}},
		RemotePort:      18080,
	})
	require.NoError(t, err)
	require.NoError(t, db.Create(&models.FRPClientProxy{
		FRPClientProxyID: "proxy", TenantID: 1, FRPClientID: clientRecord.FRPClientID,
		Name: proxyConfig.Name(), ProxyType: proxyConfig.Type(), TypedConfig: datatypes.NewJSONType(proxyConfig),
	}).Error)

	client := agentControlClientForServer(t, instance)
	base := &pb.AgentBase{AgentId: "a1", Secret: "secret"}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	pulledClient, err := client.PullFRPClientConfig(ctx, &pb.PullFRPClientConfigRequest{Base: base, FrpClientId: clientRecord.FRPClientID})
	require.NoError(t, err)
	require.EqualValues(t, 7, pulledClient.Client.Version)
	require.Equal(t, pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING, pulledClient.Client.DesiredState)
	require.Len(t, pulledClient.Client.ProxyConfigs, 1)
	clientConfig, err := bizagent.PrepareFRPClientTarget(pulledClient.Client)
	require.NoError(t, err)
	require.Equal(t, "frps.example.test", clientConfig.Common.ServerAddr)
	require.Len(t, clientConfig.Proxies, 1)

	pulledServer, err := client.PullFRPServerConfig(ctx, &pb.PullFRPServerConfigRequest{Base: base, FrpServerId: serverRecord.FRPServerID})
	require.NoError(t, err)
	require.EqualValues(t, 8, pulledServer.Server.Version)
	require.Equal(t, pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING, pulledServer.Server.DesiredState)
	serverConfig, validation := frpconfig.ParseServerRaw(pulledServer.Server.RawConfig)
	require.True(t, validation.Valid, validation.Errors)
	require.Equal(t, 7000, serverConfig.BindPort)

	require.NoError(t, db.Exec("UPDATE frp_client_proxies SET typed_config = ? WHERE frp_client_proxy_id = ?", "{", "proxy").Error)
	failed, err := client.PullFRPClientConfig(ctx, &pb.PullFRPClientConfigRequest{Base: base, FrpClientId: clientRecord.FRPClientID})
	require.Equal(t, codes.Internal, status.Code(err))
	require.Nil(t, failed)
}
