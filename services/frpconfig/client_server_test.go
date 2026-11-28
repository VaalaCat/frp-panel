package frpconfig

import (
	"testing"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	v1 "github.com/fatedier/frp/pkg/config/v1"
	"github.com/stretchr/testify/require"
	"gorm.io/datatypes"
)

func TestBindClientServerKeepsCredentialsAndSnapshotSeparate(t *testing.T) {
	owner := &models.UserEntity{UserID: 1, TenantID: 1, UserName: "owner", Token: "platform-secret"}
	server := &models.FRPServer{FRPServerID: "entry", OwnerUserID: 1, TenantID: 1, ConnectURLs: []string{"tcp://entry.test:7000"}, ConfigMode: models.FRPConfigModeStructured, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, ServerConfig: datatypes.NewJSONType(v1.ServerConfig{Auth: v1.AuthServerConfig{Method: v1.AuthMethodToken, Token: "native-secret"}}), PlatformAuth: true}
	original := v1.ClientCommonConfig{Metadatas: map[string]string{"keep": "value"}}
	bound, err := BindClientServer(original, server, owner, "client", "")
	require.NoError(t, err)
	require.Equal(t, "entry.test", bound.ServerAddr)
	require.Equal(t, 7000, bound.ServerPort)
	require.Equal(t, "owner", bound.User)
	require.Equal(t, "platform-secret", bound.Metadatas[defs.FRPAuthTokenKey])
	require.Equal(t, "client", bound.Metadatas[defs.FRPClientIDKey])
	require.Equal(t, map[string]string{"keep": "value"}, original.Metadatas)
	server.PlatformAuth = false
	thirdParty, err := BindClientServer(bound, server, nil, "client", "")
	require.NoError(t, err)
	require.Equal(t, "native-secret", thirdParty.Auth.Token)
	require.Empty(t, thirdParty.User)
	require.NotContains(t, thirdParty.Metadatas, defs.FRPAuthTokenKey)
	require.Equal(t, "platform-secret", bound.Metadatas[defs.FRPAuthTokenKey])
	server.PlatformAuth = true
	_, err = BindClientServer(original, server, nil, "client", "")
	require.Error(t, err)
}

func TestBindClientServerSelectsOneAddress(t *testing.T) {
	server := &models.FRPServer{ConnectURLs: datatypes.JSONSlice[string]{"tcp://entry.test:7000", "quic://[2001:db8::1]:7001"}, ConfigMode: models.FRPConfigModeStructured}
	bound, err := BindClientServer(v1.ClientCommonConfig{}, server, nil, "client", "quic://[2001:db8::1]:7001")
	require.NoError(t, err)
	require.Equal(t, "2001:db8::1", bound.ServerAddr)
	require.Equal(t, 7001, bound.ServerPort)
	require.Equal(t, "quic", bound.Transport.Protocol)
	require.Equal(t, "quic://[2001:db8::1]:7001", ClientServerURL(bound))
	_, err = BindClientServer(v1.ClientCommonConfig{}, server, nil, "client", "tcp://other.test:7000")
	require.Error(t, err)
}
