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
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/VaalaCat/frp-panel/services/frpconfig"
	v1 "github.com/fatedier/frp/pkg/config/v1"
	"github.com/stretchr/testify/require"
	"gorm.io/datatypes"
)

var (
	structuredProxyJSON   = []byte(`{"name":"proxy","type":"tcp","transport":{"bandwidthLimitMode":"client"},"localIP":"127.0.0.1","localPort":8080,"remotePort":18080}`)
	updatedProxyJSON      = []byte(`{"name":"proxy-updated","type":"tcp","transport":{"bandwidthLimitMode":"client"},"localIP":"127.0.0.1","localPort":8081,"remotePort":18081}`)
	structuredVisitorJSON = []byte(`{"name":"visitor","type":"stcp","serverName":"server","secretKey":"secret","bindPort":19000}`)
	updatedVisitorJSON    = []byte(`{"name":"visitor-updated","type":"stcp","serverName":"server","secretKey":"secret","bindPort":19001}`)
)

func TestBuildFRPRawConfigIsReadOnlyAndByteExact(t *testing.T) {
	ctx, user := frptest.NewContext(t, &frptest.NotificationStream{Sent: make(chan *pb.MasterMessage, 1)})
	clientRaw := []byte("# client\r\ninvalid = true\r\n")
	client, err := frpclient.CreateFRPClient(ctx, &pb.CreateFRPClientRequest{Name: "raw-client", ConfigMode: pb.FRPConfigMode_FRP_CONFIG_MODE_RAW, RawConfig: clientRaw, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_TOML, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED})
	require.NoError(t, err)
	serverRaw := []byte("# server\ninvalid: true\n")
	server, err := frpserver.CreateFRPServer(ctx, &pb.CreateFRPServerRequest{ConnectUrls: []string{"tcp://entry.test:7000"}, Name: "raw-server", ConfigMode: pb.FRPConfigMode_FRP_CONFIG_MODE_RAW, RawConfig: serverRaw, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_YAML, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED})
	require.NoError(t, err)

	clientBefore, err := dao.NewQuery(ctx).GetFRPClient(user, client.Client.FrpClientId)
	require.NoError(t, err)
	serverBefore, err := dao.NewQuery(ctx).GetFRPServer(user, server.Server.FrpServerId)
	require.NoError(t, err)
	clientBuilt, err := frpclient.BuildFRPClientConfig(ctx, &pb.BuildFRPClientConfigRequest{FrpClientId: client.Client.FrpClientId})
	require.NoError(t, err)
	require.Equal(t, clientRaw, clientBuilt.Config)
	require.Equal(t, pb.FRPConfigFormat_FRP_CONFIG_FORMAT_TOML, clientBuilt.ConfigFormat)
	serverBuilt, err := frpserver.BuildFRPServerConfig(ctx, &pb.BuildFRPServerConfigRequest{FrpServerId: server.Server.FrpServerId})
	require.NoError(t, err)
	require.Equal(t, serverRaw, serverBuilt.Config)
	require.Equal(t, pb.FRPConfigFormat_FRP_CONFIG_FORMAT_YAML, serverBuilt.ConfigFormat)

	clientAfter, err := dao.NewQuery(ctx).GetFRPClient(user, client.Client.FrpClientId)
	require.NoError(t, err)
	serverAfter, err := dao.NewQuery(ctx).GetFRPServer(user, server.Server.FrpServerId)
	require.NoError(t, err)
	require.Equal(t, clientBefore.Version, clientAfter.Version)
	require.Equal(t, clientBefore.UpdatedAt, clientAfter.UpdatedAt)
	require.Equal(t, serverBefore.Version, serverAfter.Version)
	require.Equal(t, serverBefore.UpdatedAt, serverAfter.UpdatedAt)
}

func TestBuildFRPStructuredParentConfigAndOwnership(t *testing.T) {
	ctx, user := frptest.NewContext(t, &frptest.NotificationStream{Sent: make(chan *pb.MasterMessage, 1)})
	client := &models.FRPClient{
		FRPClientID: "structured-client", Name: "structured-client", ConfigMode: models.FRPConfigModeStructured,
		CommonConfig: datatypes.NewJSONType(v1.ClientCommonConfig{ServerAddr: "frps.example.test", ServerPort: 7000}),
		ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED,
	}
	require.NoError(t, dao.NewMutation(ctx).CreateFRPClient(user, client))
	server := &models.FRPServer{
		FRPServerID: "structured-server", Name: "structured-server", ConfigMode: models.FRPConfigModeStructured,
		ServerConfig: datatypes.NewJSONType(v1.ServerConfig{BindPort: 7000}),
		ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED,
	}
	require.NoError(t, dao.NewMutation(ctx).CreateFRPServer(user, server))

	clientBuilt, err := frpclient.BuildFRPClientConfig(ctx, &pb.BuildFRPClientConfigRequest{FrpClientId: client.FRPClientID})
	require.NoError(t, err)
	require.Equal(t, pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, clientBuilt.ConfigFormat)
	clientConfig, result := frpconfig.ParseClientRaw(clientBuilt.Config)
	require.True(t, result.Valid, result.Errors)
	require.Equal(t, "frps.example.test", clientConfig.Common.ServerAddr)
	require.Empty(t, clientConfig.Proxies)
	require.Empty(t, clientConfig.Visitors)

	serverBuilt, err := frpserver.BuildFRPServerConfig(ctx, &pb.BuildFRPServerConfigRequest{FrpServerId: server.FRPServerID})
	require.NoError(t, err)
	require.Equal(t, pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, serverBuilt.ConfigFormat)
	serverConfig, result := frpconfig.ParseServerRaw(serverBuilt.Config)
	require.True(t, result.Valid, result.Errors)
	require.Equal(t, 7000, serverConfig.BindPort)

	foreign := &models.UserEntity{UserID: user.GetUserID() + 1, TenantID: user.GetTenantID()}
	require.NoError(t, dao.NewMutation(ctx).CreateFRPClient(foreign, &models.FRPClient{FRPClientID: "foreign", Name: "foreign", ConfigMode: models.FRPConfigModeRaw, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED}))
	require.NoError(t, dao.NewMutation(ctx).CreateFRPServer(foreign, &models.FRPServer{FRPServerID: "foreign", Name: "foreign", ConfigMode: models.FRPConfigModeRaw, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED}))
	for _, id := range []string{"missing", "foreign"} {
		_, err = frpclient.BuildFRPClientConfig(ctx, &pb.BuildFRPClientConfigRequest{FrpClientId: id})
		require.Error(t, err)
		_, err = frpserver.BuildFRPServerConfig(ctx, &pb.BuildFRPServerConfigRequest{FrpServerId: id})
		require.Error(t, err)
	}
}

func TestStructuredFRPClientHandlersCRUDAndBuild(t *testing.T) {
	stream := &frptest.NotificationStream{Sent: make(chan *pb.MasterMessage, 1)}
	ctx, _ := frptest.NewContext(t, stream)
	require.NoError(t, ctx.GetApp().GetDBManager().GetDefaultDB().AutoMigrate(&models.FRPClientProxy{}, &models.FRPClientVisitor{}))

	created, err := frpclient.CreateFRPClient(ctx, &pb.CreateFRPClientRequest{
		Name: "structured", ConfigMode: pb.FRPConfigMode_FRP_CONFIG_MODE_STRUCTURED,
		CommonConfigJson: []byte(`{"serverAddr":"frps.example.test"}`), ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON,
		DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED,
	})
	require.NoError(t, err)
	id := created.Client.FrpClientId
	require.EqualValues(t, 1, created.Client.Version)
	require.NotEmpty(t, created.Client.CommonConfigJson)

	common, err := frpclient.UpdateFRPClientCommonConfig(ctx, &pb.UpdateFRPClientCommonConfigRequest{
		FrpClientId: id, ExpectedVersion: 1, CommonConfigJson: []byte(`{"serverAddr":"updated.example.test"}`),
	})
	require.NoError(t, err)
	require.EqualValues(t, 2, common.Version)

	createdProxy, err := frpproxy.CreateFRPClientProxy(ctx, &pb.CreateFRPClientProxyRequest{FrpClientId: id, ExpectedVersion: 2, TypedConfigJson: structuredProxyJSON})
	require.NoError(t, err)
	require.EqualValues(t, 3, createdProxy.Version)
	proxyID := createdProxy.Proxy.FrpClientProxyId
	gotProxy, err := frpproxy.GetFRPClientProxy(ctx, &pb.GetFRPClientProxyRequest{FrpClientId: id, FrpClientProxyId: proxyID})
	require.NoError(t, err)
	require.Equal(t, "proxy", gotProxy.Proxy.Name)
	listedProxies, err := frpproxy.ListFRPClientProxies(ctx, &pb.ListFRPClientProxiesRequest{FrpClientId: id})
	require.NoError(t, err)
	require.Len(t, listedProxies.Proxies, 1)
	updatedProxy, err := frpproxy.UpdateFRPClientProxy(ctx, &pb.UpdateFRPClientProxyRequest{
		FrpClientId: id, FrpClientProxyId: proxyID, ExpectedVersion: 3, TypedConfigJson: updatedProxyJSON,
	})
	require.NoError(t, err)
	require.EqualValues(t, 4, updatedProxy.Version)
	require.Equal(t, "proxy-updated", updatedProxy.Proxy.Name)

	createdVisitor, err := frpvisitor.CreateFRPClientVisitor(ctx, &pb.CreateFRPClientVisitorRequest{FrpClientId: id, ExpectedVersion: 4, TypedConfigJson: structuredVisitorJSON})
	require.NoError(t, err)
	require.EqualValues(t, 5, createdVisitor.Version)
	visitorID := createdVisitor.Visitor.FrpClientVisitorId
	gotVisitor, err := frpvisitor.GetFRPClientVisitor(ctx, &pb.GetFRPClientVisitorRequest{FrpClientId: id, FrpClientVisitorId: visitorID})
	require.NoError(t, err)
	require.Equal(t, "visitor", gotVisitor.Visitor.Name)
	listedVisitors, err := frpvisitor.ListFRPClientVisitors(ctx, &pb.ListFRPClientVisitorsRequest{FrpClientId: id})
	require.NoError(t, err)
	require.Len(t, listedVisitors.Visitors, 1)
	updatedVisitor, err := frpvisitor.UpdateFRPClientVisitor(ctx, &pb.UpdateFRPClientVisitorRequest{
		FrpClientId: id, FrpClientVisitorId: visitorID, ExpectedVersion: 5, TypedConfigJson: updatedVisitorJSON,
	})
	require.NoError(t, err)
	require.EqualValues(t, 6, updatedVisitor.Version)
	require.Equal(t, "visitor-updated", updatedVisitor.Visitor.Name)

	built, err := frpclient.BuildFRPClientConfig(ctx, &pb.BuildFRPClientConfigRequest{FrpClientId: id})
	require.NoError(t, err)
	config, validation := frpconfig.ParseClientRaw(built.Config)
	require.True(t, validation.Valid, validation.Errors)
	require.Equal(t, "updated.example.test", config.Common.ServerAddr)
	require.Len(t, config.Proxies, 1)
	require.Len(t, config.Visitors, 1)

	deletedVisitor, err := frpvisitor.DeleteFRPClientVisitor(ctx, &pb.DeleteFRPClientVisitorRequest{FrpClientId: id, FrpClientVisitorId: visitorID, ExpectedVersion: 6})
	require.NoError(t, err)
	require.EqualValues(t, 7, deletedVisitor.Version)
	deletedProxy, err := frpproxy.DeleteFRPClientProxy(ctx, &pb.DeleteFRPClientProxyRequest{FrpClientId: id, FrpClientProxyId: proxyID, ExpectedVersion: 7})
	require.NoError(t, err)
	require.EqualValues(t, 8, deletedProxy.Version)

	select {
	case message := <-stream.Sent:
		t.Fatalf("unbound client sent notification: %v", message)
	case <-time.After(30 * time.Millisecond):
	}
}

func TestPullFRPClientTransportsCompleteProxySources(t *testing.T) {
	ctx, user := frptest.NewContext(t, &frptest.NotificationStream{Sent: make(chan *pb.MasterMessage, 1)})
	agentID := "a1"
	client := &models.FRPClient{FRPClientID: "source-client", Name: "source-client", AgentID: &agentID, ConfigMode: models.FRPConfigModeStructured, CommonConfig: datatypes.NewJSONType(v1.ClientCommonConfig{ServerAddr: "frps.test"}), ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING}
	require.NoError(t, dao.NewMutation(ctx).CreateFRPClient(user, client))
	raw := []byte("# untouched\n[[proxies]]\nname='web'\ntype='tcp'\nlocalIP='{{ .Envs.TARGET }}'\nlocalPort={{ .Envs.PORT }}\nremotePort=6000\nfutureOption=true\n")
	proxy := &models.FRPClientProxy{FRPClientProxyID: "source-proxy", Name: "web", ProxyType: "tcp", RawConfig: raw, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_TOML}
	_, err := dao.NewMutation(ctx).CreateFRPClientProxy(user, client.FRPClientID, 1, proxy)
	require.NoError(t, err)
	pulled, err := frpclient.PullFRPClientConfig(ctx, &pb.PullFRPClientConfigRequest{Base: &pb.AgentBase{AgentId: "a1", Secret: "secret"}, FrpClientId: client.FRPClientID})
	require.NoError(t, err)
	require.Len(t, pulled.Client.ProxyConfigs, 1)
	require.Equal(t, raw, pulled.Client.ProxyConfigs[0].RawConfig)
	require.Equal(t, pb.FRPConfigFormat_FRP_CONFIG_FORMAT_TOML, pulled.Client.ProxyConfigs[0].ConfigFormat)
	base, result := frpconfig.ParseClientRaw(pulled.Client.RawConfig)
	require.True(t, result.Valid, result.Errors)
	require.Empty(t, base.Proxies)
	require.EqualValues(t, 2, pulled.Client.Version)
	_, err = frpclient.BuildFRPClientConfig(ctx, &pb.BuildFRPClientConfigRequest{FrpClientId: client.FRPClientID})
	require.Error(t, err, "export cannot silently replace numeric template")
	proxy.RawConfig = []byte(`{"proxies":[{"name":"web","type":"tcp","futureOption":{"count":9007199254740993}}]}`)
	proxy.ConfigFormat = pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON
	_, err = dao.NewMutation(ctx).UpdateFRPClientProxy(user, client.FRPClientID, 2, proxy, nil)
	require.NoError(t, err)
	exported, err := frpclient.BuildFRPClientConfig(ctx, &pb.BuildFRPClientConfigRequest{FrpClientId: client.FRPClientID})
	require.NoError(t, err)
	require.Contains(t, string(exported.Config), `"futureOption":{"count":9007199254740993}`)
}
