package agent

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net"
	"testing"
	"time"

	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/frps"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
)

func TestFRPServerAuthenticationRefreshWithoutRestart(t *testing.T) {
	digest := sha256.Sum256([]byte("old-token"))
	auth := &pb.FRPServerAuth{User: "alice", TokenSha256: digest[:]}
	target := runningFRPServer("private", 1, freeFRPServerPort(t))
	target.AgentId, target.PlatformAuth = proto.String("agent"), true
	master := &syncTestMaster{pullServer: func(context.Context, *pb.PullFRPServerConfigRequest) (*pb.PullFRPServerConfigResponse, error) {
		return &pb.PullFRPServerConfigResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS}, Server: target, PlatformAuth: auth}, nil
	}}
	instance := newSyncTestApp(master)
	manager := instance.GetFRPServerManager()
	defer manager.DeleteAll()
	controller := NewAgentController(instance).(*agentControllerImpl)
	base := &pb.AgentBase{AgentId: "agent", Secret: "secret"}
	version := &pb.FRPServerVersion{FrpServerId: "private", Version: 1, PlatformAuth: auth}
	require.Error(t, ApplyFRPServer(context.Background(), manager, target, nil), "missing snapshot must not start an unauthenticated Server")
	require.NoError(t, controller.pullFRPServer(context.Background(), base, version))
	server := manager.Get("private")
	digest = sha256.Sum256([]byte("new-token"))
	version.PlatformAuth = &pb.FRPServerAuth{User: "alice", TokenSha256: digest[:]}
	require.NoError(t, controller.pullFRPServer(context.Background(), base, version))
	require.Same(t, server, manager.Get("private"), "credential refresh must not restart FRPS")
	require.Equal(t, digest[:], server.GetPlatformAuth().TokenSha256)
	// 配置损坏时仍保留旧服务，但不能阻止独立的认证撤销。
	target.Version, version.Version = 2, 2
	target.RawConfig = []byte("invalid = [")
	auth = &pb.FRPServerAuth{}
	version.PlatformAuth = &pb.FRPServerAuth{}
	require.Error(t, controller.pullFRPServer(context.Background(), base, version))
	require.Same(t, server, manager.Get("private"))
	require.NotNil(t, server.GetPlatformAuth())
	require.Empty(t, server.GetPlatformAuth().TokenSha256)
}

func freeFRPServerPort(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	port := listener.Addr().(*net.TCPAddr).Port
	require.NoError(t, listener.Close())
	return port
}

func runningFRPServer(id string, version int64, port int) *pb.FRPServerInfo {
	return &pb.FRPServerInfo{
		FrpServerId: id, Version: version,
		DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING,
		ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON,
		RawConfig:    []byte(fmt.Sprintf(`{"bindAddr":"127.0.0.1","bindPort":%d}`, port)),
	}
}

func TestApplyFRPServerVersionsAndLifecycle(t *testing.T) {
	manager := frps.NewFRPServerManager()
	defer manager.DeleteAll()
	root, cancel := context.WithCancel(context.Background())
	defer cancel()
	port := freeFRPServerPort(t)
	one := runningFRPServer("one", 1, port)
	require.NoError(t, ApplyFRPServer(root, manager, one, nil))
	require.Eventually(t, func() bool { state, _ := manager.GetRuntimeInfo("one"); return state.Running }, time.Second, time.Millisecond)
	first := manager.Get("one")
	require.NoError(t, ApplyFRPServer(root, manager, one, nil))
	require.Same(t, first, manager.Get("one"))

	one.Version = 2
	one.RawConfig = []byte("invalid = [")
	require.Error(t, ApplyFRPServer(root, manager, one, nil))
	state, _ := manager.GetRuntimeInfo("one")
	require.EqualValues(t, 2, state.AttemptedVersion)
	require.EqualValues(t, 1, state.AppliedVersion)
	require.True(t, state.Running)
	require.Same(t, first, manager.Get("one"))

	one.Version = 1
	require.NoError(t, ApplyFRPServer(root, manager, one, nil))
	state, _ = manager.GetRuntimeInfo("one")
	require.EqualValues(t, 2, state.AttemptedVersion)
	one.Version = 3
	one.RawConfig = []byte(fmt.Sprintf(`{"bindAddr":"127.0.0.1","bindPort":%d,"transport":{"tls":{"certFile":"/missing/cert","keyFile":"/missing/key"}}}`, port))
	require.Error(t, ApplyFRPServer(root, manager, one, nil))
	state, _ = manager.GetRuntimeInfo("one")
	require.EqualValues(t, 3, state.AttemptedVersion)
	require.EqualValues(t, 1, state.AppliedVersion)
	require.NotEmpty(t, state.ApplyError)
	require.Empty(t, state.RestoreError)
	require.True(t, state.Running)
	require.NotSame(t, first, manager.Get("one"))

	one.Version = 4
	one.DesiredState = pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED
	require.NoError(t, ApplyFRPServer(root, manager, one, nil))
	state, _ = manager.GetRuntimeInfo("one")
	require.False(t, state.Running)
	require.EqualValues(t, 4, state.AppliedVersion)
}

func TestApplyFRPServerReplacesOneInstance(t *testing.T) {
	manager := frps.NewFRPServerManager()
	defer manager.DeleteAll()
	root, cancel := context.WithCancel(context.Background())
	defer cancel()
	one := runningFRPServer("one", 1, freeFRPServerPort(t))
	two := runningFRPServer("two", 1, freeFRPServerPort(t))
	require.NoError(t, ApplyFRPServer(root, manager, one, nil))
	require.NoError(t, ApplyFRPServer(root, manager, two, nil))
	secondServer := manager.Get("two")
	one.Version = 2
	one.RawConfig = []byte(fmt.Sprintf(`{"bindAddr":"127.0.0.1","bindPort":%d}`, freeFRPServerPort(t)))
	require.NoError(t, ApplyFRPServer(root, manager, one, nil))
	require.NotSame(t, secondServer, manager.Get("one"))
	require.Same(t, secondServer, manager.Get("two"))
	runtimeInfo, _ := manager.GetRuntimeInfo("one")
	require.EqualValues(t, 2, runtimeInfo.AppliedVersion)
	require.NoError(t, manager.WithServerLock("one", func(instance app.FRPServerInstance) error {
		config := instance.CurrentConfig()
		require.NotNil(t, config)
		config.BindPort = 1
		require.NotEqual(t, 1, instance.CurrentConfig().BindPort)
		return nil
	}))
}

func TestApplyFRPServerValidationAndRootCancellation(t *testing.T) {
	manager := frps.NewFRPServerManager()
	defer manager.DeleteAll()
	for _, target := range []*pb.FRPServerInfo{nil, {}, runningFRPServer("one", 0, 17000), runningFRPServer("", 1, 17000), runningFRPServer("empty", 1, 17000)} {
		if target != nil && target.GetFrpServerId() == "empty" {
			target.RawConfig = nil
		}
		require.Error(t, ApplyFRPServer(context.Background(), manager, target, nil))
	}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	require.ErrorIs(t, ApplyFRPServer(canceled, manager, runningFRPServer("canceled", 1, 17000), nil), context.Canceled)

	root, stop := context.WithCancel(context.Background())
	require.NoError(t, ApplyFRPServer(root, manager, runningFRPServer("root", 1, freeFRPServerPort(t)), nil))
	stop()
	require.Eventually(t, func() bool { state, _ := manager.GetRuntimeInfo("root"); return !state.Running }, time.Second, time.Millisecond)
}

func TestApplyFRPServerKeepsCurrentInstanceWhenTokenSourceFails(t *testing.T) {
	manager := frps.NewFRPServerManager()
	defer manager.DeleteAll()
	root, cancel := context.WithCancel(context.Background())
	defer cancel()
	one := runningFRPServer("one", 1, freeFRPServerPort(t))
	require.NoError(t, ApplyFRPServer(root, manager, one, nil))
	current := manager.Get("one")

	one.Version = 2
	one.RawConfig = []byte(`{"bindAddr":"127.0.0.1","bindPort":17000,"auth":{"method":"token","tokenSource":{"type":"file","file":{"path":"/missing/frp-panel-token"}}}}`)
	require.Error(t, ApplyFRPServer(root, manager, one, nil))

	state, found := manager.GetRuntimeInfo("one")
	require.True(t, found)
	require.EqualValues(t, 2, state.AttemptedVersion)
	require.EqualValues(t, 1, state.AppliedVersion)
	require.NotEmpty(t, state.ApplyError)
	require.True(t, state.Running)
	require.Same(t, current, manager.Get("one"))
}
