package dao

import (
	"bytes"
	"testing"

	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/frpconfig"
	v1 "github.com/fatedier/frp/pkg/config/v1"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

var convertibleClientJSON = []byte(`{
  "serverAddr": "frps.example.test",
  "proxies": [{"name":"proxy","type":"tcp","localPort":8080,"remotePort":18080}],
  "visitors": [{"name":"visitor","type":"stcp","serverName":"server","secretKey":"s\u0000ecret","bindPort":19000}]
}`)

func rawFRPClient(id string, raw []byte) *models.FRPClient {
	return &models.FRPClient{
		FRPClientID: id, Name: id, RawConfig: bytes.Clone(raw), ConfigMode: models.FRPConfigModeRaw,
		ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED,
	}
}

func rawFRPServer(id string, raw []byte) *models.FRPServer {
	return &models.FRPServer{
		FRPServerID: id, Name: id, RawConfig: bytes.Clone(raw), ConfigMode: models.FRPConfigModeRaw,
		ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED,
	}
}

func TestFRPConfigConversionPreviewIsReadOnlyAndVersioned(t *testing.T) {
	ctx, owner := newFRPClientConfigTestContext(t)
	client := rawFRPClient("client", convertibleClientJSON)
	server := rawFRPServer("server", []byte(`{"bindPort":7000}`))
	require.NoError(t, NewMutation(ctx).CreateFRPClient(owner, client))
	require.NoError(t, NewMutation(ctx).CreateFRPServer(owner, server))

	clientPreview, err := NewQuery(ctx).PreviewFRPClientConfigConversion(owner, client.FRPClientID, 1, models.FRPConfigModeStructured)
	require.NoError(t, err)
	require.EqualValues(t, 1, clientPreview.SourceVersion)
	require.Equal(t, models.FRPConfigModeStructured, clientPreview.TargetMode)
	require.True(t, clientPreview.Validation.Valid, clientPreview.Validation.Errors)
	require.Equal(t, "frps.example.test", clientPreview.Common.ServerAddr)
	require.Len(t, clientPreview.Proxies, 1)
	require.Len(t, clientPreview.Visitors, 1)
	require.Equal(t, "s\x00ecret", clientPreview.Visitors[0].Configurer().GetBaseConfig().SecretKey)

	serverPreview, err := NewQuery(ctx).PreviewFRPServerConfigConversion(owner, server.FRPServerID, 1, models.FRPConfigModeStructured)
	require.NoError(t, err)
	require.True(t, serverPreview.Validation.Valid, serverPreview.Validation.Errors)
	require.Equal(t, 7000, serverPreview.Config.BindPort)

	clientAfter, err := NewQuery(ctx).GetFRPClient(owner, client.FRPClientID)
	require.NoError(t, err)
	serverAfter, err := NewQuery(ctx).GetFRPServer(owner, server.FRPServerID)
	require.NoError(t, err)
	require.EqualValues(t, 1, clientAfter.Version)
	require.True(t, client.UpdatedAt.Equal(clientAfter.UpdatedAt))
	require.EqualValues(t, 1, serverAfter.Version)
	require.True(t, server.UpdatedAt.Equal(serverAfter.UpdatedAt))

	foreign := &models.UserEntity{UserID: owner.GetUserID() + 1, TenantID: owner.GetTenantID()}
	_, err = NewQuery(ctx).PreviewFRPClientConfigConversion(foreign, client.FRPClientID, 1, models.FRPConfigModeStructured)
	require.ErrorIs(t, err, gorm.ErrRecordNotFound)
	_, err = NewQuery(ctx).PreviewFRPClientConfigConversion(owner, client.FRPClientID, 2, models.FRPConfigModeStructured)
	require.ErrorIs(t, err, ErrFRPClientVersionConflict)

	client.RawConfig = []byte(`{"serverAddr":"changed.example.test"}`)
	require.NoError(t, NewMutation(ctx).UpdateFRPClient(owner, 1, client))
	_, err = NewMutation(ctx).ConvertFRPClientConfigMode(owner, client.FRPClientID, 1, models.FRPConfigModeStructured)
	require.ErrorIs(t, err, ErrFRPClientVersionConflict)
}

func TestFRPClientConfigConversionIsAtomicAndClearsInactiveSource(t *testing.T) {
	ctx, owner := newFRPClientConfigTestContext(t)
	client := rawFRPClient("client", convertibleClientJSON)
	require.NoError(t, NewMutation(ctx).CreateFRPClient(owner, client))

	converted, err := NewMutation(ctx).ConvertFRPClientConfigMode(owner, client.FRPClientID, 1, models.FRPConfigModeStructured)
	require.NoError(t, err)
	require.EqualValues(t, 2, converted.Version)
	require.Equal(t, models.FRPConfigModeStructured, converted.ConfigMode)
	require.Empty(t, converted.RawConfig)
	require.Equal(t, pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, converted.ConfigFormat)
	proxies, err := NewQuery(ctx).ListFRPClientProxies(owner, client.FRPClientID)
	require.NoError(t, err)
	require.Len(t, proxies, 1)
	require.NotEmpty(t, proxies[0].FRPClientProxyID)
	visitors, err := NewQuery(ctx).ListFRPClientVisitors(owner, client.FRPClientID)
	require.NoError(t, err)
	require.Len(t, visitors, 1)
	require.NotEmpty(t, visitors[0].FRPClientVisitorID)

	converted, err = NewMutation(ctx).ConvertFRPClientConfigMode(owner, client.FRPClientID, 2, models.FRPConfigModeRaw)
	require.NoError(t, err)
	require.EqualValues(t, 3, converted.Version)
	require.Equal(t, models.FRPConfigModeRaw, converted.ConfigMode)
	require.NotEmpty(t, converted.RawConfig)
	require.Equal(t, pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, converted.ConfigFormat)
	require.Zero(t, converted.CommonConfig.Data())
	proxies, err = NewQuery(ctx).ListFRPClientProxies(owner, client.FRPClientID)
	require.NoError(t, err)
	require.Empty(t, proxies)
	visitors, err = NewQuery(ctx).ListFRPClientVisitors(owner, client.FRPClientID)
	require.NoError(t, err)
	require.Empty(t, visitors)

	rollback := rawFRPClient("rollback", convertibleClientJSON)
	require.NoError(t, NewMutation(ctx).CreateFRPClient(owner, rollback))
	db := ctx.GetApp().GetDBManager().GetDefaultDB()
	require.NoError(t, db.Exec("CREATE TRIGGER reject_converted_proxy BEFORE INSERT ON frp_client_proxies BEGIN SELECT RAISE(ABORT, 'write failed'); END").Error)
	_, err = NewMutation(ctx).ConvertFRPClientConfigMode(owner, rollback.FRPClientID, 1, models.FRPConfigModeStructured)
	require.Error(t, err)
	reloaded, loadErr := NewQuery(ctx).GetFRPClient(owner, rollback.FRPClientID)
	require.NoError(t, loadErr)
	require.EqualValues(t, 1, reloaded.Version)
	require.Equal(t, models.FRPConfigModeRaw, reloaded.ConfigMode)
	require.Equal(t, convertibleClientJSON, reloaded.RawConfig)
}

func TestFRPServerConfigConversionRoundTrip(t *testing.T) {
	ctx, owner := newFRPClientConfigTestContext(t)
	server := rawFRPServer("server", []byte("# comment\nbindPort = 7000\n"))
	server.ConfigFormat = pb.FRPConfigFormat_FRP_CONFIG_FORMAT_TOML
	require.NoError(t, NewMutation(ctx).CreateFRPServer(owner, server))

	converted, err := NewMutation(ctx).ConvertFRPServerConfigMode(owner, server.FRPServerID, 1, models.FRPConfigModeStructured)
	require.NoError(t, err)
	require.EqualValues(t, 2, converted.Version)
	require.Equal(t, models.FRPConfigModeStructured, converted.ConfigMode)
	require.Empty(t, converted.RawConfig)
	require.Equal(t, 7000, converted.ServerConfig.Data().BindPort)

	converted, err = NewMutation(ctx).ConvertFRPServerConfigMode(owner, server.FRPServerID, 2, models.FRPConfigModeRaw)
	require.NoError(t, err)
	require.EqualValues(t, 3, converted.Version)
	require.Equal(t, models.FRPConfigModeRaw, converted.ConfigMode)
	require.Equal(t, pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, converted.ConfigFormat)
	require.Zero(t, converted.ServerConfig.Data())
	require.Contains(t, string(converted.RawConfig), `"bindPort":7000`)
}

func TestInvalidRawConfigCannotBeConverted(t *testing.T) {
	ctx, owner := newFRPClientConfigTestContext(t)
	client := rawFRPClient("invalid", []byte(`{"serverAddr":"frps.example.test","unknown":true}`))
	require.NoError(t, NewMutation(ctx).CreateFRPClient(owner, client))
	preview, err := NewQuery(ctx).PreviewFRPClientConfigConversion(owner, client.FRPClientID, 1, models.FRPConfigModeStructured)
	require.NoError(t, err)
	require.False(t, preview.Validation.Valid)
	_, err = NewMutation(ctx).ConvertFRPClientConfigMode(owner, client.FRPClientID, 1, models.FRPConfigModeStructured)
	require.Error(t, err)
	reloaded, loadErr := NewQuery(ctx).GetFRPClient(owner, client.FRPClientID)
	require.NoError(t, loadErr)
	require.EqualValues(t, 1, reloaded.Version)

	incompatible := rawFRPClient("agent-incompatible", []byte(`{"webServer":{"port":7400}}`))
	require.NoError(t, NewMutation(ctx).CreateFRPClient(owner, incompatible))
	preview, err = NewQuery(ctx).PreviewFRPClientConfigConversion(owner, incompatible.FRPClientID, 1, models.FRPConfigModeStructured)
	require.NoError(t, err)
	require.True(t, preview.Validation.Valid, preview.Validation.Errors)
	require.False(t, preview.Validation.AgentCompatible)
	_, err = NewMutation(ctx).ConvertFRPClientConfigMode(owner, incompatible.FRPClientID, 1, models.FRPConfigModeStructured)
	require.NoError(t, err)
}

func TestFRPConfigConversionPreservesNativeStartAndUnselectedEntries(t *testing.T) {
	ctx, owner := newFRPClientConfigTestContext(t)
	client := rawFRPClient("whitelist", []byte(`{"start":["one","visitor"],"proxies":[{"name":"one","type":"tcp","localPort":8080,"remotePort":18080},{"name":"two","type":"tcp","localPort":8081,"remotePort":18081}],"visitors":[{"name":"visitor","type":"stcp","serverName":"server","secretKey":"secret","bindPort":19000}]}`))
	require.NoError(t, NewMutation(ctx).CreateFRPClient(owner, client))
	structured, err := NewMutation(ctx).ConvertFRPClientConfigMode(owner, client.FRPClientID, 1, models.FRPConfigModeStructured)
	require.NoError(t, err)
	proxies, err := NewQuery(ctx).ListFRPClientProxies(owner, client.FRPClientID)
	require.NoError(t, err)
	require.Len(t, proxies, 2)
	visitors, err := NewQuery(ctx).ListFRPClientVisitors(owner, client.FRPClientID)
	require.NoError(t, err)
	runtime, err := frpconfig.ClientRuntimeConfigFromModels(structured, proxies, visitors)
	require.NoError(t, err)
	require.Len(t, runtime.Proxies, 1)
	require.Equal(t, "one", runtime.Proxies[0].GetBaseConfig().Name)
	require.Len(t, runtime.Visitors, 1)
	restored, err := NewMutation(ctx).ConvertFRPClientConfigMode(owner, client.FRPClientID, 2, models.FRPConfigModeRaw)
	require.NoError(t, err)
	full, validation := frpconfig.ParseClientRaw(restored.RawConfig)
	require.True(t, validation.Valid, validation.Errors)
	require.Len(t, full.Proxies, 2)
	require.Equal(t, []string{"one", "visitor"}, full.Common.Start)
}

func TestFRPSourceConversionKeepsCompleteFields(t *testing.T) {
	ctx, owner := newFRPClientConfigTestContext(t)
	client := structuredFRPClient("full-source", v1.ClientCommonConfig{ServerAddr: "frps.test"})
	require.NoError(t, NewMutation(ctx).CreateFRPClient(owner, client))
	raw := []byte(`{"proxies":[{"name":"web","type":"tcp","futureOption":{"count":9007199254740993}}]}`)
	_, err := NewMutation(ctx).CreateFRPClientProxy(owner, client.FRPClientID, 1, &models.FRPClientProxy{FRPClientProxyID: "source", Name: "web", ProxyType: "tcp", RawConfig: raw, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON})
	require.NoError(t, err)
	preview, err := NewQuery(ctx).PreviewFRPClientConfigConversion(owner, client.FRPClientID, 2, models.FRPConfigModeRaw)
	require.NoError(t, err)
	require.True(t, preview.Validation.Valid)
	require.NotEmpty(t, preview.Validation.Warnings)
	require.Contains(t, string(preview.RawConfig), `"futureOption":{"count":9007199254740993}`)
	converted, err := NewMutation(ctx).ConvertFRPClientConfigMode(owner, client.FRPClientID, 2, models.FRPConfigModeRaw)
	require.NoError(t, err)
	require.Contains(t, string(converted.RawConfig), `"futureOption":{"count":9007199254740993}`)
	_, err = NewQuery(ctx).PreviewFRPClientConfigConversion(owner, client.FRPClientID, 3, models.FRPConfigModeStructured)
	require.NoError(t, err)
	templated := rawFRPClient("templated", []byte(`{"serverAddr":"{{ .Envs.HOST }}"}`))
	require.NoError(t, NewMutation(ctx).CreateFRPClient(owner, templated))
	_, err = NewQuery(ctx).PreviewFRPClientConfigConversion(owner, templated.FRPClientID, 1, models.FRPConfigModeStructured)
	require.Error(t, err, "Master must not render node common settings")
}
