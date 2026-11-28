package agent

import (
	"context"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/frpc"
	"github.com/VaalaCat/frp-panel/utils"
	v1 "github.com/fatedier/frp/pkg/config/v1"
	"github.com/fatedier/frp/server"
	"github.com/sourcegraph/conc"
	"github.com/stretchr/testify/require"
)

func runningFRPClient(id string, version int64, raw string) *pb.FRPClientInfo {
	return &pb.FRPClientInfo{FrpClientId: id, Version: version, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING, RawConfig: []byte(raw), ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON}
}

func TestApplyFRPClientVersionsAndRecovery(t *testing.T) {
	ctrl := frpc.NewFRPClientManager()
	defer ctrl.DeleteAll()
	root, cancel := context.WithCancel(context.Background())
	defer cancel()
	target := runningFRPClient("one", 1, `{"serverAddr":"127.0.0.1","serverPort":1,"loginFailExit":false}`)
	require.NoError(t, ApplyFRPClient(root, ctrl, target))
	first := ctrl.Get("one")
	require.NotNil(t, first)
	require.NoError(t, ApplyFRPClient(root, ctrl, target))
	require.Same(t, first, ctrl.Get("one"))
	target.Version = 2
	target.RawConfig = []byte(`{"serverAddr":"127.0.0.1","serverPort":1,"loginFailExit":false,"proxies":[{"name":"p","type":"tcp","localPort":8000,"remotePort":9000}]}`)
	require.NoError(t, ApplyFRPClient(root, ctrl, target))
	require.Same(t, first, ctrl.Get("one"))
	require.Contains(t, first.GetProxyCfgs(), "p")
	target.Version = 3
	target.RawConfig = []byte(`invalid = [`)
	require.Error(t, ApplyFRPClient(root, ctrl, target))
	state, _ := ctrl.GetRuntimeInfo("one")
	require.EqualValues(t, 3, state.AttemptedVersion)
	require.EqualValues(t, 2, state.AppliedVersion)
	require.NotEmpty(t, state.ApplyError)
	require.Same(t, first, ctrl.Get("one"))
	target.Version = 1
	require.NoError(t, ApplyFRPClient(root, ctrl, target))
	state, _ = ctrl.GetRuntimeInfo("one")
	require.EqualValues(t, 3, state.AttemptedVersion)
	target.Version = 4
	target.DesiredState = pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED
	require.NoError(t, ApplyFRPClient(root, ctrl, target))
	state, _ = ctrl.GetRuntimeInfo("one")
	require.False(t, state.Running)
	require.EqualValues(t, 4, state.AppliedVersion)
	require.NoError(t, ApplyFRPClient(root, ctrl, target))
}

func TestApplyFRPClientValidationAndExit(t *testing.T) {
	ctrl := frpc.NewFRPClientManager()
	defer ctrl.DeleteAll()
	for _, target := range []*pb.FRPClientInfo{nil, {}, runningFRPClient("one", 0, "{}"), runningFRPClient("", 1, "{}"), runningFRPClient("empty", 1, "")} {
		require.Error(t, ApplyFRPClient(context.Background(), ctrl, target))
	}
	target := runningFRPClient("exit", 1, `{"serverAddr":"127.0.0.1","serverPort":1,"loginFailExit":true}`)
	require.NoError(t, ApplyFRPClient(context.Background(), ctrl, target))
	require.Eventually(t, func() bool { state, _ := ctrl.GetRuntimeInfo("exit"); return state.RunError != "" }, 3*time.Second, time.Millisecond)
	first := ctrl.Get("exit")
	state, _ := ctrl.GetRuntimeInfo("exit")
	require.EqualValues(t, 1, state.AppliedVersion)
	require.Empty(t, state.ApplyError)
	require.NoError(t, ApplyFRPClient(context.Background(), ctrl, target))
	require.NotSame(t, first, ctrl.Get("exit"))
}

func TestApplyFRPClientConfigSnapshotsAndRoot(t *testing.T) {
	ctrl := frpc.NewFRPClientManager()
	defer ctrl.DeleteAll()
	root, cancel := context.WithCancel(context.Background())
	defer cancel()
	target := runningFRPClient("one", 1, `{"serverAddr":"127.0.0.1","serverPort":1,"loginFailExit":false,"metadatas":{"x":"original"}}`)
	require.NoError(t, ApplyFRPClient(root, ctrl, target))
	require.NoError(t, ctrl.WithClientLock("one", func(i app.FRPClientInstance) error {
		config := i.CurrentConfig()
		config.Common.Metadatas["x"] = "changed"
		require.Equal(t, "original", i.CurrentConfig().Common.Metadatas["x"])
		require.Equal(t, "original", i.Get().GetCommonCfg().Metadatas["x"])
		return nil
	}))
	cancel()
	require.Eventually(t, func() bool { state, _ := ctrl.GetRuntimeInfo("one"); return !state.Running }, 3*time.Second, time.Millisecond)
}

func TestApplyFRPClientRebuildFailureRestoresPrevious(t *testing.T) {
	ctrl := frpc.NewFRPClientManager()
	defer ctrl.DeleteAll()
	target := runningFRPClient("one", 1, `{"serverAddr":"127.0.0.1","serverPort":1,"loginFailExit":false}`)
	require.NoError(t, ApplyFRPClient(context.Background(), ctrl, target))
	first := ctrl.Get("one")
	target.Version = 2
	target.RawConfig = []byte(`{"auth":{"method":"oidc","oidc":{"trustedCaFile":"` + t.TempDir() + `/missing.pem"}}}`)
	require.ErrorContains(t, ApplyFRPClient(context.Background(), ctrl, target), "OIDC")
	state, _ := ctrl.GetRuntimeInfo("one")
	require.EqualValues(t, 1, state.AppliedVersion)
	require.EqualValues(t, 2, state.AttemptedVersion)
	require.NotEmpty(t, state.ApplyError)
	require.Empty(t, state.RestoreError)
	require.NotSame(t, first, ctrl.Get("one"))
	require.Equal(t, "127.0.0.1", ctrl.Get("one").GetCommonCfg().ServerAddr)
	require.True(t, state.Running)
}

func TestApplyFRPClientRestoreFailure(t *testing.T) {
	tlsServer := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer tlsServer.Close()
	certPath := filepath.Join(t.TempDir(), "ca.pem")
	require.NoError(t, os.WriteFile(certPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: tlsServer.Certificate().Raw}), 0600))
	ctrl := frpc.NewFRPClientManager()
	defer ctrl.DeleteAll()
	target := runningFRPClient("one", 1, `{"serverAddr":"127.0.0.1","serverPort":1,"loginFailExit":false,"auth":{"method":"oidc","oidc":{"trustedCaFile":"`+certPath+`"}}}`)
	require.NoError(t, ApplyFRPClient(context.Background(), ctrl, target))
	require.NoError(t, os.Remove(certPath))
	target.Version = 2
	target.RawConfig = []byte(`{"auth":{"method":"oidc","oidc":{"trustedCaFile":"` + certPath + `.new"}}}`)
	require.ErrorContains(t, ApplyFRPClient(context.Background(), ctrl, target), "restore previous")
	state, _ := ctrl.GetRuntimeInfo("one")
	require.EqualValues(t, 1, state.AppliedVersion)
	require.NotEmpty(t, state.ApplyError)
	require.NotEmpty(t, state.RestoreError)
	require.False(t, state.Running)
}

type failingUpdateService struct{ app.FRPClientService }

func (h *failingUpdateService) Update(p []v1.ProxyConfigurer, v []v1.VisitorConfigurer) error {
	if err := h.FRPClientService.Update(p, v); err != nil {
		return err
	}
	return errors.New("update failed after changing runtime configuration")
}

func TestApplyFRPClientPartialUpdateRecovery(t *testing.T) {
	ctrl := frpc.NewFRPClientManager()
	defer ctrl.DeleteAll()
	target := runningFRPClient("one", 1, `{"serverAddr":"127.0.0.1","serverPort":1,"loginFailExit":false}`)
	require.NoError(t, ApplyFRPClient(context.Background(), ctrl, target))
	common, proxies, visitors, err := utils.LoadClientConfig(target.RawConfig, true)
	require.NoError(t, err)
	client, err := frpc.NewFRPClientService(common, proxies, visitors)
	require.NoError(t, err)
	ctrl.Add("one", &failingUpdateService{client})
	ctrl.Run(context.Background(), "one")
	target.Version = 2
	target.RawConfig = []byte(`{"serverAddr":"127.0.0.1","serverPort":1,"loginFailExit":false,"proxies":[{"type":"tcp","name":"new","localPort":8000}]}`)
	require.ErrorContains(t, ApplyFRPClient(context.Background(), ctrl, target), "update failed")
	state, _ := ctrl.GetRuntimeInfo("one")
	require.EqualValues(t, 1, state.AppliedVersion)
	require.Empty(t, ctrl.Get("one").GetProxyCfgs())
	require.NoError(t, ctrl.WithClientLock("one", func(i app.FRPClientInstance) error {
		require.Empty(t, i.CurrentConfig().Proxies)
		return nil
	}))
	require.True(t, state.Running)
}

func TestApplyFRPClientFormatsAndStop(t *testing.T) {
	for _, tt := range []struct {
		name, raw string
		format    pb.FRPConfigFormat
	}{
		{"json", `{"serverAddr":"127.0.0.1","serverPort":1,"loginFailExit":false}`, pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON},
		{"toml", "serverAddr = '127.0.0.1'\nserverPort = 1\nloginFailExit = false", pb.FRPConfigFormat_FRP_CONFIG_FORMAT_TOML},
		{"yaml", "serverAddr: 127.0.0.1\nserverPort: 1\nloginFailExit: false", pb.FRPConfigFormat_FRP_CONFIG_FORMAT_YAML},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctrl := frpc.NewFRPClientManager()
			defer ctrl.DeleteAll()
			target := runningFRPClient("one", 1, tt.raw)
			target.ConfigFormat = tt.format
			require.NoError(t, ApplyFRPClient(context.Background(), ctrl, target))
			target.Version = 2
			target.RawConfig = []byte("invalid")
			target.DesiredState = pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED
			require.NoError(t, ApplyFRPClient(context.Background(), ctrl, target))
			state, _ := ctrl.GetRuntimeInfo("one")
			require.False(t, state.Running)
			ctrl.Delete("one")
			require.Empty(t, ctrl.List())
		})
	}
}

func TestApplyFRPClientInvalidConfigPreservesRuntime(t *testing.T) {
	ctrl := frpc.NewFRPClientManager()
	defer ctrl.DeleteAll()
	target := runningFRPClient("one", 1, `{"serverAddr":"127.0.0.1","serverPort":1,"loginFailExit":false}`)
	require.NoError(t, ApplyFRPClient(context.Background(), ctrl, target))
	first := ctrl.Get("one")
	for n, raw := range []string{`{"includes":["anything"]}`, `{"proxies":[{"type":"tcp","name":"bad","localPort":-1}]}`, `{"proxies":[null]}`, `{"visitors":[null]}`} {
		target.Version = int64(n + 2)
		target.RawConfig = []byte(raw)
		require.Error(t, ApplyFRPClient(context.Background(), ctrl, target))
		require.Same(t, first, ctrl.Get("one"))
		state, _ := ctrl.GetRuntimeInfo("one")
		require.EqualValues(t, 1, state.AppliedVersion)
		require.EqualValues(t, n+2, state.AttemptedVersion)
		require.NotEmpty(t, state.ApplyError)
		require.NoError(t, ctrl.WithClientLock("one", func(instance app.FRPClientInstance) error {
			require.Equal(t, "127.0.0.1", instance.CurrentConfig().Common.ServerAddr)
			return nil
		}))
	}
}

func TestApplyFRPClientEmptyFieldsRemainIdempotent(t *testing.T) {
	for _, field := range []string{`"metadatas":{}`, `"start":[]`, `"metadatas":{"x":"y"}`} {
		t.Run(field, func(t *testing.T) {
			ctrl := frpc.NewFRPClientManager()
			defer ctrl.DeleteAll()
			target := runningFRPClient("one", 1, `{"serverAddr":"127.0.0.1","serverPort":1,"loginFailExit":false,`+field+`}`)
			require.NoError(t, ApplyFRPClient(context.Background(), ctrl, target))
			first := ctrl.Get("one")
			require.NoError(t, ApplyFRPClient(context.Background(), ctrl, target))
			require.Same(t, first, ctrl.Get("one"))
			target.Version = 2
			require.NoError(t, ApplyFRPClient(context.Background(), ctrl, target))
			require.Same(t, first, ctrl.Get("one"))
			state, _ := ctrl.GetRuntimeInfo("one")
			require.EqualValues(t, 2, state.AppliedVersion)
			require.Error(t, ctrl.WithClientLock("one", func(i app.FRPClientInstance) error {
				return ApplyFRPClientConfig(context.Background(), i, &defs.FRPClientConfig{})
			}))
		})
	}
}

// 使用独立 FRPS 进程，避免服务端全局状态影响被测 Agent。
func TestFRPServerProcess(t *testing.T) {
	port := os.Getenv("FRPP_TEST_FRPS_PORT")
	if port == "" {
		return
	}
	n, err := strconv.Atoi(port)
	require.NoError(t, err)
	cfg := &v1.ServerConfig{BindAddr: "127.0.0.1", BindPort: n, ProxyBindAddr: "127.0.0.1"}
	cfg.Complete()
	svc, err := server.NewService(cfg)
	require.NoError(t, err)
	svc.Run(context.Background())
}

func unusedTCPPort(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	port := listener.Addr().(*net.TCPAddr).Port
	require.NoError(t, listener.Close())
	return port
}

func TestApplyFRPClientTwoRealInstances(t *testing.T) {
	frpsPort := unusedTCPPort(t)
	command := exec.Command(os.Args[0], "-test.run=^TestFRPServerProcess$")
	command.Env = append(os.Environ(), fmt.Sprintf("FRPP_TEST_FRPS_PORT=%d", frpsPort))
	output, err := os.CreateTemp(t.TempDir(), "frps-*.log")
	require.NoError(t, err)
	command.Stdout = output
	command.Stderr = output
	require.NoError(t, command.Start())
	t.Cleanup(func() { _ = command.Process.Kill(); _ = command.Wait(); _ = output.Close() })
	require.Eventually(t, func() bool {
		conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", frpsPort), 50*time.Millisecond)
		if err != nil {
			return false
		}
		conn.Close()
		return true
	}, 10*time.Second, 10*time.Millisecond)

	one := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "one") }))
	defer one.Close()
	two := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "two") }))
	defer two.Close()
	portOne, portTwo := unusedTCPPort(t), unusedTCPPort(t)
	localOne := one.Listener.Addr().(*net.TCPAddr).Port
	localTwo := two.Listener.Addr().(*net.TCPAddr).Port
	config := func(name string, localPort, remotePort int, metadata string) string {
		return fmt.Sprintf(`{"serverAddr":"127.0.0.1","serverPort":%d,"loginFailExit":false,"metadatas":{"revision":"%s"},"proxies":[{"type":"tcp","name":"%s","localIP":"127.0.0.1","localPort":%d,"remotePort":%d}]}`, frpsPort, metadata, name, localPort, remotePort)
	}
	root, cancel := context.WithCancel(context.Background())
	defer cancel()
	ctrl := frpc.NewFRPClientManager()
	defer ctrl.DeleteAll()
	first := runningFRPClient("first", 1, config("first", localOne, portOne, "1"))
	second := runningFRPClient("second", 1, config("second", localTwo, portTwo, "1"))
	require.NoError(t, ApplyFRPClient(root, ctrl, first))
	require.NoError(t, ApplyFRPClient(root, ctrl, second))
	transport := &http.Transport{DisableKeepAlives: true}
	defer transport.CloseIdleConnections()
	httpClient := &http.Client{Transport: transport, Timeout: 300 * time.Millisecond}
	assertForward := func(port int, want string) {
		t.Helper()
		require.Eventually(t, func() bool {
			resp, err := httpClient.Get(fmt.Sprintf("http://127.0.0.1:%d", port))
			if err != nil {
				return false
			}
			defer resp.Body.Close()
			raw, err := io.ReadAll(resp.Body)
			return err == nil && string(raw) == want
		}, 10*time.Second, 20*time.Millisecond)
	}
	assertForward(portOne, "one")
	assertForward(portTwo, "two")
	original := ctrl.Get("first")
	status, ok := original.GetProxyStatus("first")
	require.True(t, ok)
	status.Cfg.GetBaseConfig().Name = "changed snapshot"
	require.Equal(t, "first", original.GetProxyCfgs()["first"].GetBaseConfig().Name)
	first.Version = 2
	first.RawConfig = []byte(config("first", localTwo, portOne, "1"))
	require.NoError(t, ApplyFRPClient(root, ctrl, first))
	require.Same(t, original, ctrl.Get("first"))
	assertForward(portOne, "two")
	assertForward(portTwo, "two")
	first.Version = 3
	first.RawConfig = []byte(config("first", localOne, portOne, "2"))
	require.NoError(t, ApplyFRPClient(root, ctrl, first))
	require.NotSame(t, original, ctrl.Get("first"))
	assertForward(portOne, "one")
	assertForward(portTwo, "two")
	first.Version = 4
	first.RawConfig = nil
	first.DesiredState = pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED
	require.NoError(t, ApplyFRPClient(root, ctrl, first))
	assertForward(portTwo, "two")
	require.Eventually(t, func() bool {
		conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", portOne), 50*time.Millisecond)
		if err == nil {
			conn.Close()
		}
		return err != nil
	}, 3*time.Second, 10*time.Millisecond)
	ctrl.Delete("first")
	assertForward(portTwo, "two")
	// 在剩余客户端重连期间实际更新配置，再让根取消与后续配置应用并发执行。
	require.NoError(t, command.Process.Kill())
	require.Eventually(t, func() bool { _, ok := ctrl.Get("second").GetProxyStatus("second"); return !ok }, 3*time.Second, time.Millisecond)
	workers := conc.NewWaitGroup()
	updated := make(chan error, 1)
	workers.Go(func() {
		for n := range 20 {
			second.Version++
			localPort := localOne
			if n%2 == 1 {
				localPort = localTwo
			}
			second.RawConfig = []byte(config("second", localPort, portTwo, "1"))
			err := ApplyFRPClient(root, ctrl, second)
			if n == 0 {
				updated <- err
			}
		}
	})
	require.NoError(t, <-updated)
	cancel()
	workers.Wait()
	require.Eventually(t, func() bool { state, _ := ctrl.GetRuntimeInfo("second"); return !state.Running }, 3*time.Second, time.Millisecond)
}
