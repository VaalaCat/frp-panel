//go:build linux

package shared

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/VaalaCat/frp-panel/pb"
	frps "github.com/VaalaCat/frp-panel/services/frps"
	v1 "github.com/fatedier/frp/pkg/config/v1"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
)

// 真实 Master 与两个 Agent 进程，验证入口配置最终能承载 TCP、UDP 和 HTTP。
func TestPublicIngressAgentEndToEnd(t *testing.T) {
	if testing.Short() {
		t.Skip("independent CLI ingress test")
	}
	artifacts := t.TempDir()
	t.Cleanup(func() {
		if t.Failed() {
			for _, name := range []string{"master", "agent-0", "agent-1"} {
				if content, err := os.ReadFile(filepath.Join(artifacts, name+".log")); err == nil {
					t.Logf("%s log: %s", name, content)
				}
			}
		}
	})
	binary := buildAgentTestCLI(t, artifacts)
	launch := func(name, role string, env []string) func() {
		return launchAgentTestCLI(t, binary, artifacts, filepath.Join(artifacts, name), name, role, env, false)
	}
	apiPort, rpcPort := wireGuardTestPort(t), wireGuardTestPort(t)
	apiURL := fmt.Sprintf("http://127.0.0.1:%d", apiPort)
	launch("master", "master", []string{"MASTER_API_HOST=127.0.0.1", "MASTER_RPC_HOST=127.0.0.1", fmt.Sprintf("MASTER_API_PORT=%d", apiPort), fmt.Sprintf("MASTER_RPC_PORT=%d", rpcPort), "APP_ENABLE_REGISTER=true", "APP_GLOBAL_SECRET=public-ingress-test", "DB_DSN=" + filepath.Join(artifacts, "master.db") + "?_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)"})
	require.Eventually(t, func() bool {
		client := http.Client{Timeout: time.Second}
		response, err := client.Get(apiURL + "/health")
		if err != nil {
			return false
		}
		response.Body.Close()
		return true
	}, 20*time.Second, 100*time.Millisecond)
	endpoint, err := url.Parse(apiURL)
	require.NoError(t, err)
	router := httputil.NewSingleHostReverseProxy(endpoint)
	router.Transport = &http.Transport{ResponseHeaderTimeout: 10 * time.Second}
	token := ""
	api := func(path string, request, response proto.Message) {
		t.Helper()
		require.Equal(t, 200, freshRequest(t, router, token, path, request, response), path)
	}
	api("/api/v2/auth/register", &pb.RegisterRequest{Username: proto.String("admin"), Password: proto.String("password"), Email: proto.String("ingress@example.com")}, &pb.RegisterResponse{})
	login := &pb.LoginResponse{}
	api("/api/v2/auth/login", &pb.LoginRequest{Username: proto.String("admin"), Password: proto.String("password")}, login)
	token = login.GetToken()
	agents := [2]*pb.CreateAgentResponse{{}, {}}
	for i := range agents {
		api("/api/v2/agent/create", &pb.CreateAgentRequest{Name: fmt.Sprintf("ingress-node-%d", i)}, agents[i])
	}
	serverPort, remotePort := wireGuardTestPort(t), wireGuardTestPort(t)
	config := []byte(fmt.Sprintf(`{"bindAddr":"127.0.0.1","bindPort":%d,"proxyBindAddr":"127.0.0.1","vhostHTTPPort":%d,"auth":{"method":"token","token":"ingress-secret"},"transport":{"maxPoolCount":17}}`, serverPort, serverPort))
	created := &pb.CreateFRPServerResponse{}
	api("/api/v2/frp/server/create", &pb.CreateFRPServerRequest{Name: "ingress", AgentId: proto.String(agents[0].GetAgent().GetAgentId()), ConnectUrls: []string{fmt.Sprintf("tcp://127.0.0.1:%d", serverPort)}, ConfigMode: pb.FRPConfigMode_FRP_CONFIG_MODE_STRUCTURED, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING, ServerConfigJson: config}, created)
	server := created.GetServer()
	// 离线创建没有伪造运行结果。
	offline := &pb.GetFRPServerRuntimeResponse{}
	api("/api/v2/frp/server/runtime", &pb.GetFRPServerRuntimeRequest{FrpServerId: server.GetFrpServerId()}, offline)
	require.Nil(t, offline.Runtime)
	stops := [2]func(){}
	for i := range agents {
		rpcURL := fmt.Sprintf("grpc://127.0.0.1:%d", rpcPort)
		if i == 1 {
			rpcURL = fmt.Sprintf("ws://127.0.0.1:%d/api/v2/wsgrpc", apiPort)
		}
		stops[i] = launch(fmt.Sprintf("agent-%d", i), "agent", []string{"AGENT_ID=" + agents[i].GetAgent().GetAgentId(), "AGENT_SECRET=" + agents[i].GetSecret(), "AGENT_API_URL=" + apiURL, "AGENT_RPC_URL=" + rpcURL, "AGENT_TLS_RPC=true", "AGENT_TLS_INSECURE_SKIP_VERIFY=false", "DB_DSN=" + filepath.Join(artifacts, fmt.Sprintf("agent-%d.db", i)), "AGENT_WORKER_WORKERD_WORK_DIR=" + filepath.Join(artifacts, fmt.Sprintf("agent-%d-worker", i))})
	}
	runtime := func() *pb.GetFRPServerRuntimeResponse {
		response := &pb.GetFRPServerRuntimeResponse{}
		_, _ = sendFreshRequest(router, token, "/api/v2/frp/server/runtime", &pb.GetFRPServerRuntimeRequest{FrpServerId: server.GetFrpServerId()}, response)
		return response
	}
	waitRuntime := func(version int64, running bool) {
		t.Helper()
		require.Eventually(t, func() bool {
			response := runtime()
			return response.GetFreshness() == pb.FRPRuntimeFreshness_FRP_RUNTIME_FRESHNESS_FRESH && response.GetRuntime().GetAppliedVersion() == version && response.GetRuntime().GetRunning() == running
		}, 30*time.Second, 100*time.Millisecond, "runtime version %d running %v", version, running)
	}
	waitRuntime(1, true)
	// 上游只使用标准库；TCP/UDP 对外使用同一个端口号。
	tcpUpstream, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { tcpUpstream.Close() })
	go func() {
		for {
			connection, err := tcpUpstream.Accept()
			if err != nil {
				return
			}
			go func() {
				defer connection.Close()
				_ = connection.SetDeadline(time.Now().Add(5 * time.Second))
				_, _ = io.Copy(connection, connection)
			}()
		}
	}()
	udpUpstream, err := net.ListenPacket("udp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { udpUpstream.Close() })
	go func() {
		buffer := make([]byte, 4096)
		for {
			n, address, err := udpUpstream.ReadFrom(buffer)
			if err != nil {
				return
			}
			_, _ = udpUpstream.WriteTo(buffer[:n], address)
		}
	}()
	httpUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "public-ingress-http") }))
	t.Cleanup(httpUpstream.Close)
	httpURL, err := url.Parse(httpUpstream.URL)
	require.NoError(t, err)
	clientCreated := &pb.CreateFRPClientResponse{}
	api("/api/v2/frp/client/create", &pb.CreateFRPClientRequest{Name: "ingress-client", AgentId: proto.String(agents[1].GetAgent().GetAgentId()), FrpServerId: proto.String(server.GetFrpServerId()), ConfigMode: pb.FRPConfigMode_FRP_CONFIG_MODE_STRUCTURED, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING, CommonConfigJson: []byte(`{"loginFailExit":false}`)}, clientCreated)
	client := clientCreated.GetClient()
	configs := [][]byte{
		[]byte(fmt.Sprintf(`{"name":"ingress-tcp","type":"tcp","localIP":"127.0.0.1","localPort":%d,"remotePort":%d}`, tcpUpstream.Addr().(*net.TCPAddr).Port, remotePort)),
		[]byte(fmt.Sprintf(`{"name":"ingress-udp","type":"udp","localIP":"127.0.0.1","localPort":%d,"remotePort":%d}`, udpUpstream.LocalAddr().(*net.UDPAddr).Port, remotePort)),
		[]byte(fmt.Sprintf(`{"name":"ingress-http","type":"http","localIP":"127.0.0.1","localPort":%s,"customDomains":["ingress.test"]}`, httpURL.Port())),
	}
	for _, config := range configs {
		response := &pb.CreateFRPClientProxyResponse{}
		api("/api/v2/frp/client/proxy/create", &pb.CreateFRPClientProxyRequest{FrpClientId: client.GetFrpClientId(), ExpectedVersion: client.GetVersion(), TypedConfigJson: config}, response)
		got := &pb.GetFRPClientResponse{}
		api("/api/v2/frp/client/get", &pb.GetFRPClientRequest{FrpClientId: client.GetFrpClientId()}, got)
		client = got.GetClient()
	}
	echo := func(network string) bool {
		connection, err := net.DialTimeout(network, fmt.Sprintf("127.0.0.1:%d", remotePort), time.Second)
		if err != nil {
			return false
		}
		defer connection.Close()
		connection.SetDeadline(time.Now().Add(2 * time.Second))
		payload := []byte("ingress-" + network)
		if _, err = connection.Write(payload); err != nil {
			return false
		}
		buffer := make([]byte, len(payload))
		_, err = io.ReadFull(connection, buffer)
		return err == nil && bytes.Equal(payload, buffer)
	}
	httpTraffic := func() bool {
		client := http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
		req, _ := http.NewRequest(http.MethodGet, fmt.Sprintf("http://127.0.0.1:%d/", serverPort), nil)
		req.Host = "ingress.test"
		response, err := client.Do(req)
		if err != nil {
			return false
		}
		defer response.Body.Close()
		body, err := io.ReadAll(response.Body)
		if err != nil || string(body) != "public-ingress-http" {
			t.Logf("http probe status=%d body=%q error=%v", response.StatusCode, body, err)
		}
		return err == nil && string(body) == "public-ingress-http"
	}
	traffic := func() {
		t.Helper()
		require.Eventually(t, func() bool {
			tcp, udp, httpOK := echo("tcp"), echo("udp"), httpTraffic()
			if !tcp || !udp || !httpOK {
				t.Logf("traffic tcp=%v udp=%v http=%v", tcp, udp, httpOK)
			}
			return tcp && udp && httpOK
		}, 30*time.Second, 100*time.Millisecond, "TCP/UDP same number and HTTP/control multiplexing")
	}
	traffic()
	update := func(request *pb.UpdateFRPServerRequest) {
		t.Helper()
		request.FrpServerId = server.GetFrpServerId()
		request.ExpectedVersion = server.GetVersion()
		response := &pb.UpdateFRPServerResponse{}
		api("/api/v2/frp/server/update", request, response)
		server = response.GetServer()
	}
	// 确定错误不推进版本。
	code, err := sendFreshRequest(router, token, "/api/v2/frp/server/update", &pb.UpdateFRPServerRequest{FrpServerId: server.GetFrpServerId(), ExpectedVersion: server.GetVersion(), ServerConfigJson: []byte(`{"bindPort":70000}`)}, &pb.UpdateFRPServerResponse{})
	require.NoError(t, err)
	require.NotEqual(t, 200, code)
	traffic()
	// 转换后高级原文的警告可持久化，节点失败时继续提供旧实例流量。
	preview := &pb.PreviewFRPServerConfigConversionResponse{}
	api("/api/v2/frp/server/config_conversion/preview", &pb.PreviewFRPServerConfigConversionRequest{FrpServerId: server.GetFrpServerId(), ExpectedVersion: server.GetVersion(), TargetMode: pb.FRPConfigMode_FRP_CONFIG_MODE_RAW}, preview)
	require.True(t, preview.GetValidation().GetValid())
	converted := &pb.ConvertFRPServerConfigModeResponse{}
	api("/api/v2/frp/server/config_conversion/convert", &pb.ConvertFRPServerConfigModeRequest{FrpServerId: server.GetFrpServerId(), ExpectedVersion: preview.GetSourceVersion(), TargetMode: pb.FRPConfigMode_FRP_CONFIG_MODE_RAW}, converted)
	gotServer := &pb.GetFRPServerResponse{}
	api("/api/v2/frp/server/get", &pb.GetFRPServerRequest{FrpServerId: server.GetFrpServerId()}, gotServer)
	server = gotServer.GetServer()
	waitRuntime(server.GetVersion(), true)
	traffic()
	invalidRaw := []byte(fmt.Sprintf("bindAddr = \"127.0.0.1\"\nbindPort = %d\nfutureOption = true\n", serverPort))
	update(&pb.UpdateFRPServerRequest{RawConfig: invalidRaw, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_TOML.Enum()})
	failedVersion := server.GetVersion()
	require.Eventually(t, func() bool {
		report := runtime().GetRuntime()
		return report.GetAttemptedVersion() == failedVersion && report.GetApplyError() != "" && report.GetRunning()
	}, 30*time.Second, 100*time.Millisecond)
	traffic()
	templateRaw := []byte("bindAddr = \"127.0.0.1\"\nbindPort = {{ .Envs.INGRESS_MISSING_PORT }}\n")
	update(&pb.UpdateFRPServerRequest{RawConfig: templateRaw})
	templateVersion := server.GetVersion()
	require.Eventually(t, func() bool {
		return runtime().GetRuntime().GetAttemptedVersion() == templateVersion && runtime().GetRuntime().GetApplyError() != ""
	}, 30*time.Second, 100*time.Millisecond)
	traffic()
	update(&pb.UpdateFRPServerRequest{RawConfig: preview.GetRawConfig(), ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON.Enum(), DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED.Enum()})
	waitRuntime(server.GetVersion(), false)
	update(&pb.UpdateFRPServerRequest{Name: proto.String("renamed-stopped")})
	waitRuntime(server.GetVersion(), false)
	update(&pb.UpdateFRPServerRequest{DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING.Enum()})
	waitRuntime(server.GetVersion(), true)
	traffic()
	agentGet := &pb.GetAgentResponse{}
	api("/api/v2/agent/get", &pb.GetAgentRequest{AgentId: agents[0].GetAgent().GetAgentId()}, agentGet)
	api("/api/v2/agent/stop", &pb.StopAgentRequest{AgentId: agentGet.GetAgent().GetAgentId(), ExpectedVersion: agentGet.GetAgent().GetVersion()}, &pb.StopAgentResponse{})
	require.Eventually(t, func() bool { return !runtime().GetRuntime().GetRunning() }, 30*time.Second, 100*time.Millisecond)
	api("/api/v2/frp/server/get", &pb.GetFRPServerRequest{FrpServerId: server.GetFrpServerId()}, gotServer)
	require.Equal(t, pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING, gotServer.GetServer().GetDesiredState())
	api("/api/v2/agent/get", &pb.GetAgentRequest{AgentId: agents[0].GetAgent().GetAgentId()}, agentGet)
	api("/api/v2/agent/start", &pb.StartAgentRequest{AgentId: agentGet.GetAgent().GetAgentId(), ExpectedVersion: agentGet.GetAgent().GetVersion()}, &pb.StartAgentResponse{})
	traffic()
	update(&pb.UpdateFRPServerRequest{AgentId: proto.String(agents[1].GetAgent().GetAgentId())})
	waitRuntime(server.GetVersion(), true)
	traffic()
	code, err = sendFreshRequest(router, token, "/api/v2/frp/server/delete", &pb.DeleteFRPServerRequest{FrpServerId: server.GetFrpServerId(), ExpectedVersion: server.GetVersion()}, &pb.DeleteFRPServerResponse{})
	require.NoError(t, err)
	require.NotEqual(t, 200, code)
	api("/api/v2/frp/client/delete", &pb.DeleteFRPClientRequest{FrpClientId: client.GetFrpClientId(), ExpectedVersion: client.GetVersion()}, &pb.DeleteFRPClientResponse{})
	api("/api/v2/frp/server/delete", &pb.DeleteFRPServerRequest{FrpServerId: server.GetFrpServerId(), ExpectedVersion: server.GetVersion()}, &pb.DeleteFRPServerResponse{})
	// 外部登记只创建配置记录，独立 FRPS 的监听不受平台删除影响。
	externalPort := wireGuardTestPort(t)
	externalConfig := &v1.ServerConfig{BindAddr: "127.0.0.1", BindPort: externalPort}
	externalConfig.Complete()
	externalService, err := frps.NewFRPServerService(externalConfig, nil)
	require.NoError(t, err)
	externalContext, cancelExternal := context.WithCancel(context.Background())
	externalDone := make(chan struct{})
	go func() { defer close(externalDone); _ = externalService.Run(externalContext) }()
	t.Cleanup(func() { cancelExternal(); externalService.Stop(); <-externalDone })
	checkExternal := func() {
		connection, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", externalPort), time.Second)
		require.NoError(t, err)
		connection.Close()
	}
	checkExternal()
	external := &pb.CreateFRPServerResponse{}
	api("/api/v2/frp/server/create", &pb.CreateFRPServerRequest{Name: "external", ConnectUrls: []string{fmt.Sprintf("tcp://127.0.0.1:%d", externalPort)}, ConfigMode: pb.FRPConfigMode_FRP_CONFIG_MODE_STRUCTURED, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED, ServerConfigJson: []byte(`{"auth":{"method":"token","token":"external"}}`)}, external)
	api("/api/v2/frp/server/runtime", &pb.GetFRPServerRuntimeRequest{FrpServerId: external.GetServer().GetFrpServerId()}, offline)
	require.Nil(t, offline.Runtime)
	api("/api/v2/frp/server/delete", &pb.DeleteFRPServerRequest{FrpServerId: external.GetServer().GetFrpServerId(), ExpectedVersion: external.GetServer().GetVersion()}, &pb.DeleteFRPServerResponse{})
	checkExternal()
	stops[0]()
	stops[1]()
	t.Log("TCP/UDP/HTTP, offline apply, failures, stop, rebind, references and external records passed")
}
