package frps

import (
	"context"
	"crypto/sha256"
	"fmt"
	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/frpconfig"
	"github.com/samber/lo"
	"net"
	"testing"

	v1 "github.com/fatedier/frp/pkg/config/v1"
	"github.com/stretchr/testify/require"
)

func TestFRPServerHTTPListenerReleasedForRestart(t *testing.T) {
	port := func() int {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		require.NoError(t, err)
		value := listener.Addr().(*net.TCPAddr).Port
		require.NoError(t, listener.Close())
		return value
	}
	cfg := &v1.ServerConfig{BindAddr: "127.0.0.1", ProxyBindAddr: "127.0.0.1", BindPort: port(), VhostHTTPPort: port()}
	service, err := NewFRPServerService(cfg, nil)
	require.NoError(t, err)
	service.Stop()
	restarted, err := NewFRPServerService(cfg, nil)
	require.NoError(t, err, "stopped HTTP ingress must release both listeners for restart")
	restarted.Stop()

	occupied, err := net.Listen("tcp", net.JoinHostPort(cfg.ProxyBindAddr, fmt.Sprint(cfg.VhostHTTPPort)))
	require.NoError(t, err)
	defer occupied.Close()
	_, err = NewFRPServerService(cfg, nil)
	require.Error(t, err, "occupied HTTP listener rejects replacement")
	main, err := net.Listen("tcp", net.JoinHostPort(cfg.BindAddr, fmt.Sprint(cfg.BindPort)))
	require.NoError(t, err, "failed construction must release its already opened tunnel listener")
	main.Close()
}

func TestFRPServerServiceValidatesAndCopiesConfig(t *testing.T) {
	for _, cfg := range []*v1.ServerConfig{nil, {BindPort: -1}} {
		service, err := NewFRPServerService(cfg, nil)
		require.Error(t, err)
		require.Nil(t, service)
	}

	cfg := &v1.ServerConfig{BindPort: 17000}
	service, err := NewFRPServerService(cfg, nil)
	require.NoError(t, err)
	defer service.Stop()
	cfg.BindPort = 18000
	require.Equal(t, 17000, service.GetCommonCfg().BindPort)
	got := service.GetCommonCfg()
	got.BindPort = 19000
	require.Equal(t, 17000, service.GetCommonCfg().BindPort)
}

func TestFRPServerServiceRejectsCanceledRun(t *testing.T) {
	service, err := NewFRPServerService(&v1.ServerConfig{BindPort: 17001}, nil)
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	require.ErrorIs(t, service.Run(ctx), context.Canceled)
}

func TestRawServerKeepsPlatformAuthAndNativeToken(t *testing.T) {
	raw := []byte("bindAddr = \"127.0.0.1\"\nbindPort = 17002\n[auth]\ntoken = \"native-secret\"\n")
	cfg, result := frpconfig.ParseServerRaw(raw)
	require.True(t, result.Valid, result.Errors)
	owner := &models.UserEntity{UserID: 1, TenantID: 1, UserName: "owner", Token: "platform-secret"}
	record := &models.FRPServer{FRPServerID: "entry", OwnerUserID: 1, TenantID: 1, AgentID: lo.ToPtr("node"), ConnectURLs: []string{"tcp://entry.test:17002"}, ConfigMode: models.FRPConfigModeRaw, RawConfig: raw, PlatformAuth: true}
	bound, err := frpconfig.BindClientServer(v1.ClientCommonConfig{}, record, owner, "client", "")
	require.NoError(t, err)
	require.Equal(t, "native-secret", bound.Auth.Token)
	require.Equal(t, "platform-secret", bound.Metadatas[defs.FRPAuthTokenKey])
	digest := sha256.Sum256([]byte(owner.Token))
	service, err := NewFRPServerService(&cfg, &pb.FRPServerAuth{User: owner.UserName, TokenSha256: digest[:]})
	require.NoError(t, err)
	defer service.Stop()
	require.NotNil(t, service.GetPlatformAuth())
	require.Equal(t, "native-secret", service.GetCommonCfg().Auth.Token)
	record.PlatformAuth = false
	native, err := frpconfig.BindClientServer(bound, record, nil, "client", "")
	require.NoError(t, err)
	require.Equal(t, "native-secret", native.Auth.Token)
	require.NotContains(t, native.Metadatas, defs.FRPAuthTokenKey)
	record.RawConfig = []byte("bindPort = 17002\n[auth]\nmethod = \"oidc\"\n[auth.oidc]\nissuer = \"https://issuer.test\"\naudience = \"frp\"\n")
	_, err = frpconfig.BindClientServer(v1.ClientCommonConfig{}, record, nil, "client", "")
	require.ErrorContains(t, err, "explicit client OIDC credentials")
}
