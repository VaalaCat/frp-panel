package client_test

import (
	"crypto/sha256"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	frpclient "github.com/VaalaCat/frp-panel/biz/master/frp/client"
	frpproxy "github.com/VaalaCat/frp-panel/biz/master/frp/client/proxy"
	frpserver "github.com/VaalaCat/frp-panel/biz/master/frp/server"
	"github.com/VaalaCat/frp-panel/internal/testutil/frptest"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/VaalaCat/frp-panel/services/frpconfig"
	"github.com/samber/lo"
	"github.com/stretchr/testify/require"
)

func TestNodeConnectorSelectsExternalServerEndpointAtomically(t *testing.T) {
	ctx, owner := frptest.NewContext(t, &frptest.NotificationStream{Sent: make(chan *pb.MasterMessage, 16)})
	owner.UserName = "alice"
	server, err := frpserver.CreateFRPServer(ctx, &pb.CreateFRPServerRequest{
		Name: "external FRPS", ConfigMode: pb.FRPConfigMode_FRP_CONFIG_MODE_STRUCTURED,
		ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED,
		ConnectUrls:      []string{"tcp://frps.example.test:7000", "wss://frps.example.test:7443"},
		ServerConfigJson: []byte(`{"auth":{"method":"token","token":"external-secret"}}`),
	})
	require.NoError(t, err)
	require.Nil(t, server.Server.AgentId)
	created, err := frpclient.CreateFRPClient(ctx, &pb.CreateFRPClientRequest{
		Name: "edge connector", AgentId: lo.ToPtr("a1"), FrpServerId: lo.ToPtr(server.Server.FrpServerId),
		ServerConnectUrl: lo.ToPtr("wss://frps.example.test:7443"),
		ConfigMode:       pb.FRPConfigMode_FRP_CONFIG_MODE_STRUCTURED, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON,
		DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING, CommonConfigJson: []byte(`{"user":"manual-prefix","metadatas":{"purpose":"edge"}}`),
	})
	require.NoError(t, err)
	connectorID := created.Client.FrpClientId
	saved, err := dao.NewQuery(ctx).GetFRPClient(owner, connectorID)
	require.NoError(t, err)
	require.Equal(t, "wss://frps.example.test:7443", frpconfig.ClientServerURL(saved.CommonConfig.Data()))
	require.Equal(t, "external-secret", saved.CommonConfig.Data().Auth.Token)
	require.Equal(t, "alice", saved.CommonConfig.Data().User)
	require.EqualValues(t, 1, saved.Version)

	updated, err := frpclient.UpdateFRPClient(ctx, &pb.UpdateFRPClientRequest{
		FrpClientId: connectorID, ExpectedVersion: 1,
		Name: lo.ToPtr("TCP edge connector"), ServerConnectUrl: lo.ToPtr("tcp://frps.example.test:7000"),
	})
	require.NoError(t, err)
	require.EqualValues(t, 2, updated.Client.Version)
	saved, err = dao.NewQuery(ctx).GetFRPClient(owner, connectorID)
	require.NoError(t, err)
	require.Equal(t, "alice", saved.CommonConfig.Data().User)
	_, err = frpclient.UpdateFRPClient(ctx, &pb.UpdateFRPClientRequest{
		FrpClientId: connectorID, ExpectedVersion: 2, Name: lo.ToPtr("must not save"), ServerConnectUrl: lo.ToPtr("tcp://unknown.test:7000"),
	})
	require.Error(t, err)
	saved, err = dao.NewQuery(ctx).GetFRPClient(owner, connectorID)
	require.NoError(t, err)
	require.Equal(t, "TCP edge connector", saved.Name)
	require.EqualValues(t, 2, saved.Version)
	require.Equal(t, "tcp://frps.example.test:7000", frpconfig.ClientServerURL(saved.CommonConfig.Data()))
	require.Equal(t, "edge", saved.CommonConfig.Data().Metadatas["purpose"])
}

func TestNodeConnectorPullsCompleteRawConfigForUnregisteredExternalFRPS(t *testing.T) {
	ctx, owner := frptest.NewContext(t, &frptest.NotificationStream{Sent: make(chan *pb.MasterMessage, 16)})
	owner.UserName = "alice"
	raw := []byte(`# unregistered external FRPS
user = "external-user"
serverAddr = "unregistered.example.test"
serverPort = 17000
[auth]
method = "token"
token = "external-secret"
[[proxies]]
name = "web"
type = "tcp"
localIP = "127.0.0.1"
localPort = 8080
remotePort = 18080
[[visitors]]
name = "visitor"
type = "stcp"
serverName = "private"
secretKey = "shared-secret"
bindAddr = "127.0.0.1"
bindPort = 19000
`)
	validation, err := frpclient.ValidateFRPClientRawConfig(ctx, &pb.ValidateFRPClientRawConfigRequest{RawConfig: raw})
	require.NoError(t, err)
	require.True(t, validation.Result.Valid, validation.Result.Errors)
	require.True(t, validation.Result.AgentCompatible, validation.Result.Warnings)
	created, err := frpclient.CreateFRPClient(ctx, &pb.CreateFRPClientRequest{
		Name: "raw edge connector", AgentId: lo.ToPtr("a1"),
		ConfigMode: pb.FRPConfigMode_FRP_CONFIG_MODE_RAW, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_TOML,
		DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING, RawConfig: raw,
	})
	require.NoError(t, err)
	require.Nil(t, created.Client.FrpServerId)
	pull, err := frpclient.PullFRPClientConfig(ctx, &pb.PullFRPClientConfigRequest{
		Base: &pb.AgentBase{AgentId: "a1", Secret: "secret"}, FrpClientId: created.Client.FrpClientId,
	})
	require.NoError(t, err)
	require.Equal(t, raw, pull.Client.RawConfig)
	config, inspected := frpconfig.ParseClientRaw(pull.Client.RawConfig)
	require.True(t, inspected.Valid, inspected.Errors)
	require.Equal(t, "unregistered.example.test", config.Common.ServerAddr)
	require.Equal(t, "external-user", config.Common.User)
	require.Equal(t, "external-secret", config.Common.Auth.Token)
	require.Len(t, config.Proxies, 1)
	require.Len(t, config.Visitors, 1)

	_, err = frpclient.UpdateFRPClient(ctx, &pb.UpdateFRPClientRequest{
		FrpClientId: created.Client.FrpClientId, ExpectedVersion: 1,
		ServerConnectUrl: lo.ToPtr("tcp://unregistered.example.test:17000"),
	})
	require.Error(t, err, "raw targets belong to their configuration, not the gateway selector")
}

func TestFRPServerSelectionBuildsClientAndFiltersProxies(t *testing.T) {
	ctx, owner := frptest.NewContext(t, &frptest.NotificationStream{Sent: make(chan *pb.MasterMessage, 16)})
	server, err := frpserver.CreateFRPServer(ctx, &pb.CreateFRPServerRequest{
		Name: "server", ConfigMode: pb.FRPConfigMode_FRP_CONFIG_MODE_STRUCTURED,
		ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED,
		ConnectUrls: []string{"tcp://frps.example.test:17000"}, ServerConfigJson: []byte(`{"bindPort":7000,"auth":{"method":"token","token":"frp-secret"}}`),
	})
	require.NoError(t, err)
	serverID := server.Server.FrpServerId
	client, err := frpclient.CreateFRPClient(ctx, &pb.CreateFRPClientRequest{
		Name: "client", ConfigMode: pb.FRPConfigMode_FRP_CONFIG_MODE_STRUCTURED,
		ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED,
		FrpServerId: &serverID, CommonConfigJson: []byte(`{"serverAddr":"old","serverPort":7001,"metadatas":{"keep":"yes"}}`),
	})
	require.NoError(t, err)
	built, err := frpclient.BuildFRPClientConfig(ctx, &pb.BuildFRPClientConfigRequest{FrpClientId: client.Client.FrpClientId})
	require.NoError(t, err)
	config, validation := frpconfig.ParseClientRaw(built.Config)
	require.True(t, validation.Valid, validation.Errors)
	require.Equal(t, "frps.example.test", config.Common.ServerAddr)
	require.Equal(t, 17000, config.Common.ServerPort)
	require.Equal(t, "frp-secret", config.Common.Auth.Token)
	require.Equal(t, "yes", config.Common.Metadatas["keep"])
	require.Equal(t, serverID, client.Client.GetFrpServerId())
	clientID := client.Client.FrpClientId
	for id, foreign := range map[string]*models.UserEntity{
		"other-owner":  {UserID: owner.UserID + 1, TenantID: owner.TenantID},
		"other-tenant": {UserID: owner.UserID, TenantID: owner.TenantID + 1},
	} {
		foreignServer := &models.FRPServer{FRPServerID: id, Name: id, ConfigMode: models.FRPConfigModeRaw,
			ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED}
		require.NoError(t, dao.NewMutation(ctx).CreateFRPServer(foreign, foreignServer))
		_, err = frpclient.UpdateFRPClient(ctx, &pb.UpdateFRPClientRequest{FrpClientId: clientID, ExpectedVersion: 1, FrpServerId: lo.ToPtr(id)})
		require.Error(t, err)
		_, err = frpproxy.ListFRPClientProxies(ctx, &pb.ListFRPClientProxiesRequest{FrpServerId: id})
		require.Error(t, err)
	}
	// Server 编辑不覆写 Client；显式重新选择才刷新快照。
	_, err = frpserver.UpdateFRPServer(ctx, &pb.UpdateFRPServerRequest{FrpServerId: serverID, ExpectedVersion: 1, ConnectUrls: &pb.FRPServerAddressList{Values: []string{"tcp://new.example.test:27000"}}})
	require.NoError(t, err)
	unchanged, err := frpclient.BuildFRPClientConfig(ctx, &pb.BuildFRPClientConfigRequest{FrpClientId: clientID})
	require.NoError(t, err)
	require.JSONEq(t, string(built.Config), string(unchanged.Config))
	_, err = frpclient.UpdateFRPClient(ctx, &pb.UpdateFRPClientRequest{FrpClientId: clientID, ExpectedVersion: 1, FrpServerId: &serverID})
	require.NoError(t, err)
	built, err = frpclient.BuildFRPClientConfig(ctx, &pb.BuildFRPClientConfigRequest{FrpClientId: clientID})
	require.NoError(t, err)
	config, validation = frpconfig.ParseClientRaw(built.Config)
	require.True(t, validation.Valid)
	require.Equal(t, "new.example.test", config.Common.ServerAddr)
	for i, id := range []string{clientID, "unbound"} {
		if i == 1 {
			other := &models.FRPClient{FRPClientID: id, Name: id, ConfigMode: models.FRPConfigModeStructured, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED}
			require.NoError(t, dao.NewMutation(ctx).CreateFRPClient(owner, other))
		}
		version := int64(1)
		if i == 0 {
			version = 2
		}
		_, err := frpproxy.CreateFRPClientProxy(ctx, &pb.CreateFRPClientProxyRequest{FrpClientId: id, ExpectedVersion: version, TypedConfigJson: []byte(`{"name":"web","type":"tcp","localPort":8080,"remotePort":18080}`)})
		require.NoError(t, err)
	}
	proxies, err := frpproxy.ListFRPClientProxies(ctx, &pb.ListFRPClientProxiesRequest{FrpServerId: serverID, PageSize: 1})
	require.NoError(t, err)
	require.EqualValues(t, 1, proxies.Total)
	require.Len(t, proxies.Proxies, 1)
	require.Equal(t, clientID, proxies.Proxies[0].FrpClientId)
	proxies, err = frpproxy.ListFRPClientProxies(ctx, &pb.ListFRPClientProxiesRequest{FrpClientId: "unbound", FrpServerId: serverID})
	require.NoError(t, err)
	require.Zero(t, proxies.Total, "Server filter must not enter the legacy unpaginated Client-only branch")
	_, err = frpserver.DeleteFRPServer(ctx, &pb.DeleteFRPServerRequest{FrpServerId: serverID, ExpectedVersion: 2})
	require.Error(t, err, "a referenced Server must not disappear")
	_, err = frpclient.ConvertFRPClientConfigMode(ctx, &pb.ConvertFRPClientConfigModeRequest{FrpClientId: clientID, ExpectedVersion: 3, TargetMode: pb.FRPConfigMode_FRP_CONFIG_MODE_RAW})
	require.ErrorContains(t, err, "unlink")
	unlinked, err := frpclient.UpdateFRPClient(ctx, &pb.UpdateFRPClientRequest{FrpClientId: clientID, ExpectedVersion: 3, FrpServerId: lo.ToPtr("")})
	require.NoError(t, err)
	require.Nil(t, unlinked.Client.FrpServerId)
	var saved map[string]any
	require.NoError(t, json.Unmarshal(unlinked.Client.CommonConfigJson, &saved))
	require.Equal(t, "new.example.test", saved["serverAddr"], "unlink preserves connection config")
	_, err = frpserver.DeleteFRPServer(ctx, &pb.DeleteFRPServerRequest{FrpServerId: serverID, ExpectedVersion: 2})
	require.NoError(t, err)
}

func TestFRPPlatformAuthIsIncludedInBuiltConfig(t *testing.T) {
	ctx, owner := frptest.NewContext(t, &frptest.NotificationStream{Sent: make(chan *pb.MasterMessage, 16)})
	owner.UserName, owner.Token = "alice", "private-token"
	db := ctx.GetApp().GetDBManager().GetDefaultDB()
	require.NoError(t, db.AutoMigrate(&models.User{}))
	require.NoError(t, db.Create(&models.User{UserEntity: owner}).Error)
	server, err := frpserver.CreateFRPServer(ctx, &pb.CreateFRPServerRequest{Name: "private", ConfigMode: pb.FRPConfigMode_FRP_CONFIG_MODE_STRUCTURED,
		AgentId:      lo.ToPtr("a1"),
		ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED,
		ConnectUrls: []string{"tcp://frps.example.test:7000"}, PlatformAuth: true, ServerConfigJson: []byte(`{"bindPort":7000}`)})
	require.NoError(t, err)
	_, err = frpserver.BuildFRPServerConfig(ctx, &pb.BuildFRPServerConfigRequest{FrpServerId: server.Server.FrpServerId})
	require.ErrorContains(t, err, "Agent", "native export cannot silently discard local authentication")
	pulled, err := frpserver.PullFRPServerConfig(ctx, &pb.PullFRPServerConfigRequest{Base: &pb.AgentBase{AgentId: "a1", Secret: "secret"}, FrpServerId: server.Server.FrpServerId})
	require.NoError(t, err)
	config, validation := frpconfig.ParseServerRaw(pulled.Server.RawConfig)
	require.True(t, validation.Valid, validation.Errors)
	require.Empty(t, config.HTTPPlugins, "Agent injects its local endpoint at runtime")
	digest := sha256.Sum256([]byte(owner.Token))
	require.Equal(t, "alice", pulled.PlatformAuth.GetUser())
	require.Equal(t, digest[:], pulled.PlatformAuth.GetTokenSha256())
	client, err := frpclient.CreateFRPClient(ctx, &pb.CreateFRPClientRequest{Name: "private-client", ConfigMode: pb.FRPConfigMode_FRP_CONFIG_MODE_STRUCTURED,
		ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED,
		FrpServerId: lo.ToPtr(server.Server.FrpServerId), CommonConfigJson: []byte(`{}`)})
	require.NoError(t, err)
	clientBuilt, err := frpclient.BuildFRPClientConfig(ctx, &pb.BuildFRPClientConfigRequest{FrpClientId: client.Client.FrpClientId})
	require.NoError(t, err)
	clientCfg, result := frpconfig.ParseClientRaw(clientBuilt.Config)
	require.True(t, result.Valid, result.Errors)
	require.Equal(t, "alice", clientCfg.Common.User)
	require.Equal(t, "private-token", clientCfg.Common.Metadatas["token"])
	owner.Token = "rotated-token"
	require.NoError(t, dao.NewMutation(ctx).UpdateUser(owner, owner))
	versions, err := frpserver.ListFRPServerVersions(ctx, &pb.ListFRPServerVersionsRequest{Base: &pb.AgentBase{AgentId: "a1", Secret: "secret"}})
	require.NoError(t, err)
	require.Len(t, versions.Servers, 1)
	require.EqualValues(t, 1, versions.Servers[0].Version, "credential refresh does not change Server configuration version")
	digest = sha256.Sum256([]byte(owner.Token))
	require.Equal(t, digest[:], versions.Servers[0].PlatformAuth.GetTokenSha256())
	owner.Status = models.STATUS_BANED
	require.NoError(t, dao.NewMutation(ctx).AdminUpdateUser(owner, owner))
	versions, err = frpserver.ListFRPServerVersions(ctx, &pb.ListFRPServerVersionsRequest{Base: &pb.AgentBase{AgentId: "a1", Secret: "secret"}})
	require.NoError(t, err)
	require.NotNil(t, versions.Servers[0].PlatformAuth, "invalid owner must reject login rather than disable authentication")
	require.Empty(t, versions.Servers[0].PlatformAuth.GetTokenSha256())
	owner.Status = 0
	require.NoError(t, dao.NewMutation(ctx).AdminUpdateUser(owner, owner))
	public, err := frpserver.CreateFRPServer(ctx, &pb.CreateFRPServerRequest{Name: "native", ConfigMode: pb.FRPConfigMode_FRP_CONFIG_MODE_RAW,
		ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_TOML, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED,
		ConnectUrls: []string{"tcp://external.example.test:7000"}, RawConfig: []byte("bindPort = 7000\n[auth]\ntoken = 'native-secret'\n")})
	require.NoError(t, err)
	_, err = frpclient.UpdateFRPClient(ctx, &pb.UpdateFRPClientRequest{FrpClientId: client.Client.FrpClientId, ExpectedVersion: 1, FrpServerId: lo.ToPtr(public.Server.FrpServerId)})
	require.NoError(t, err)
	clientBuilt, err = frpclient.BuildFRPClientConfig(ctx, &pb.BuildFRPClientConfigRequest{FrpClientId: client.Client.FrpClientId})
	require.NoError(t, err)
	clientCfg, result = frpconfig.ParseClientRaw(clientBuilt.Config)
	require.True(t, result.Valid, result.Errors)
	require.NotContains(t, clientCfg.Common.Metadatas, "token", "rebinding must not send a platform credential to an external server")
	require.Equal(t, "alice", clientCfg.Common.User)
	require.Equal(t, "native-secret", clientCfg.Common.Auth.Token)
	_, err = frpserver.ConvertFRPServerConfigMode(ctx, &pb.ConvertFRPServerConfigModeRequest{FrpServerId: server.Server.FrpServerId, ExpectedVersion: 1, TargetMode: pb.FRPConfigMode_FRP_CONFIG_MODE_RAW})
	require.NoError(t, err)
	restored, err := dao.NewQuery(ctx).GetFRPServer(owner, server.Server.FrpServerId)
	require.NoError(t, err)
	require.True(t, restored.PlatformAuth)
	require.EqualValues(t, 2, restored.Version)
}

func TestFRPServerSelectionDoesNotResolveMasterSecrets(t *testing.T) {
	t.Setenv("FRP_TEST_SECRET", "master-only-secret")
	ctx, _ := frptest.NewContext(t, &frptest.NotificationStream{Sent: make(chan *pb.MasterMessage, 1)})
	server, err := frpserver.CreateFRPServer(ctx, &pb.CreateFRPServerRequest{Name: "templated", ConfigMode: pb.FRPConfigMode_FRP_CONFIG_MODE_RAW,
		ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_TOML, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED,
		ConnectUrls: []string{"tcp://frps.example.test:7000"}, RawConfig: []byte("bindPort = 7000\n[auth]\ntoken = '{{ .Envs.FRP_TEST_SECRET }}'\n")})
	require.NoError(t, err)
	_, err = frpclient.CreateFRPClient(ctx, &pb.CreateFRPClientRequest{Name: "client", ConfigMode: pb.FRPConfigMode_FRP_CONFIG_MODE_STRUCTURED,
		ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED,
		FrpServerId: lo.ToPtr(server.Server.FrpServerId), CommonConfigJson: []byte(`{}`)})
	require.ErrorContains(t, err, "template", "selecting a Server must not render environment secrets from the Master")
	secretPath := filepath.Join(t.TempDir(), "master-secret")
	require.NoError(t, os.WriteFile(secretPath, []byte("master-only-secret"), 0600))
	raw, err := json.Marshal(map[string]any{"bindPort": 7000, "auth": map[string]any{"tokenSource": map[string]any{"type": "file", "file": map[string]any{"path": secretPath}}}})
	require.NoError(t, err)
	server, err = frpserver.CreateFRPServer(ctx, &pb.CreateFRPServerRequest{Name: "file-secret", ConfigMode: pb.FRPConfigMode_FRP_CONFIG_MODE_RAW,
		ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED,
		ConnectUrls: []string{"tcp://frps.example.test:7000"}, RawConfig: raw})
	require.NoError(t, err)
	_, err = frpclient.CreateFRPClient(ctx, &pb.CreateFRPClientRequest{Name: "client", ConfigMode: pb.FRPConfigMode_FRP_CONFIG_MODE_STRUCTURED,
		ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED,
		FrpServerId: lo.ToPtr(server.Server.FrpServerId), CommonConfigJson: []byte(`{}`)})
	require.ErrorContains(t, err, "tokenSource")
}
