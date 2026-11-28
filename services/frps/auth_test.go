package frps

import (
	"context"
	"crypto/sha256"
	"net"
	"testing"
	"time"

	"github.com/VaalaCat/frp-panel/pb"
	v1 "github.com/fatedier/frp/pkg/config/v1"
	"github.com/fatedier/frp/pkg/msg"
	plugin "github.com/fatedier/frp/pkg/plugin/server"
	"github.com/stretchr/testify/require"
)

func TestFRPServerLocalAuthenticationAndLifecycle(t *testing.T) {
	digest := sha256.Sum256([]byte("alice-token"))
	snapshot := &pb.FRPServerAuth{User: "alice", TokenSha256: digest[:]}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	port := listener.Addr().(*net.TCPAddr).Port
	require.NoError(t, listener.Close())
	service, err := NewFRPServerService(&v1.ServerConfig{BindAddr: "127.0.0.1", BindPort: port}, snapshot)
	require.NoError(t, err)
	defer service.Stop()
	local := service.(*frpServerService).auth
	client := plugin.NewHTTPPluginOptions(local.plugin())
	login := func(name, token string) *plugin.Response {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		result, _, err := client.Handle(ctx, plugin.OpLogin, plugin.LoginContent{Login: msg.Login{User: name, Metas: map[string]string{"token": token}}})
		require.NoError(t, err)
		return result
	}
	require.True(t, login("alice", "alice-token").Unchange)
	require.True(t, login("alice", "wrong").Reject)
	require.True(t, login("bob", "alice-token").Reject)
	snapshot.TokenSha256[0] ^= 1
	require.True(t, login("alice", "alice-token").Unchange, "caller cannot mutate the active snapshot")
	digest = sha256.Sum256([]byte("rotated"))
	require.NoError(t, service.UpdatePlatformAuth(&pb.FRPServerAuth{User: "alice", TokenSha256: digest[:]}))
	require.True(t, login("alice", "alice-token").Reject)
	require.True(t, login("alice", "rotated").Unchange)
	require.NoError(t, service.UpdatePlatformAuth(&pb.FRPServerAuth{}))
	require.True(t, login("alice", "rotated").Reject, "revocation is a deny-all snapshot")
	service.Stop()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_, _, err = client.Handle(ctx, plugin.OpLogin, plugin.LoginContent{})
	require.Error(t, err, "stopping FRPS also closes its local authentication endpoint")
}
