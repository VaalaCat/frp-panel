//go:build linux

package shared

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/netip"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/pb"
	wgsvc "github.com/VaalaCat/frp-panel/services/wg"
	"github.com/VaalaCat/frp-panel/utils/logger"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/require"
	"golang.zx2c4.com/wireguard/conn"
	"golang.zx2c4.com/wireguard/device"
	"golang.zx2c4.com/wireguard/tun/netstack"
	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"
	"google.golang.org/protobuf/proto"
)

// 使用真实 CLI 与 HTTP API；测试设备仅消费导出的标准 WireGuard 配置。
// FRPP_WG_BINARY 可复用已编译 CLI，FRPP_WG_ARTIFACT_DIR 保留日志与数据库供验收。
func TestWireGuardAgentEndToEnd(t *testing.T) {
	if testing.Short() {
		t.Skip("independent CLI networking test")
	}
	artifacts := os.Getenv("FRPP_WG_ARTIFACT_DIR")
	if artifacts == "" {
		artifacts = t.TempDir()
	}
	require.NoError(t, os.MkdirAll(artifacts, 0700))
	binary := os.Getenv("FRPP_WG_BINARY")
	if binary == "" {
		binary = buildAgentTestCLI(t, artifacts)
	}
	keep := os.Getenv("FRPP_WG_KEEP_LIVE") == "1"
	launch := func(name, role string, env []string) func() {
		return launchAgentTestCLI(t, binary, artifacts, artifacts, name, role, env, keep)
	}
	apiPort, rpcPort := wireGuardTestPort(t), wireGuardTestPort(t)
	apiURL := fmt.Sprintf("http://127.0.0.1:%d", apiPort)
	masterEnv := []string{"MASTER_API_HOST=127.0.0.1", "MASTER_RPC_HOST=127.0.0.1", fmt.Sprintf("MASTER_API_PORT=%d", apiPort), fmt.Sprintf("MASTER_RPC_PORT=%d", rpcPort), "APP_GLOBAL_SECRET=wireguard-e2e-isolated", "DB_DSN=" + filepath.Join(artifacts, "data.db") + "?_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)"}
	stopMaster := launch("master", "master", masterEnv)
	waitMaster := func() {
		require.Eventually(t, func() bool {
			c := http.Client{Timeout: time.Second}
			resp, err := c.Get(apiURL + "/health")
			if err != nil {
				return false
			}
			resp.Body.Close()
			return true
		}, 15*time.Second, 100*time.Millisecond)
	}
	waitMaster()
	endpoint, err := url.Parse(apiURL)
	require.NoError(t, err)
	router := httputil.NewSingleHostReverseProxy(endpoint)
	router.Transport = &http.Transport{ResponseHeaderTimeout: 15 * time.Second}
	token := ""
	api := func(path string, req, resp proto.Message) {
		t.Helper()
		require.Equal(t, 200, freshRequest(t, router, token, path, req, resp), "API %s", path)
	}
	api("/api/v2/auth/register", &pb.RegisterRequest{Username: proto.String("admin"), Password: proto.String("password"), Email: proto.String("admin@example.com")}, &pb.RegisterResponse{})
	login := &pb.LoginResponse{}
	api("/api/v2/auth/login", &pb.LoginRequest{Username: proto.String("admin"), Password: proto.String("password")}, login)
	token = login.GetToken()
	agents := [2]*pb.CreateAgentResponse{{}, {}}
	agentEnvs := [2][]string{}
	stops := [2]func(){}
	for i := range agents {
		api("/api/v2/agent/create", &pb.CreateAgentRequest{Name: fmt.Sprintf("wg-agent-%d", i)}, agents[i])
		rpcURL := fmt.Sprintf("grpc://127.0.0.1:%d", rpcPort)
		if i == 1 {
			rpcURL = fmt.Sprintf("ws://127.0.0.1:%d/api/v2/wsgrpc", apiPort)
		}
		agentEnvs[i] = []string{"AGENT_ID=" + agents[i].GetAgent().GetAgentId(), "AGENT_SECRET=" + agents[i].GetSecret(), "AGENT_API_URL=" + apiURL, "AGENT_RPC_URL=" + rpcURL, "AGENT_TLS_RPC=true", "AGENT_TLS_INSECURE_SKIP_VERIFY=false", "AGENT_WORKER_WORKERD_WORK_DIR=" + filepath.Join(artifacts, fmt.Sprintf("agent-%d", i))}
		stops[i] = launch(fmt.Sprintf("agent-%d", i), "agent", agentEnvs[i])
	}
	waitAgent := func(i int) {
		require.Eventually(t, func() bool {
			result := &pb.GetAgentResponse{}
			code, err := sendFreshRequest(router, token, "/api/v2/agent/get", &pb.GetAgentRequest{AgentId: agents[i].GetAgent().GetAgentId()}, result)
			return err == nil && code == 200 && result.GetAgent().GetConnection().GetOnline()
		}, 20*time.Second, 200*time.Millisecond)
	}
	for i := range agents {
		waitAgent(i)
	}
	t.Logf("HTTP API %s; controls: agent-0 gRPC TLS, agent-1 WS", apiURL)
	runtimeInfo := func(id uint32) (*pb.WGDeviceRuntimeInfo, bool) {
		response := &pb.GetWireGuardRuntimeInfoResponse{}
		code, err := sendFreshRequest(router, token, "/api/v2/wg/runtime/get", &pb.GetWireGuardRuntimeInfoRequest{Id: proto.Uint32(id)}, response)
		return response.GetWgDeviceRuntimeInfo(), err == nil && code == 200 && response.GetWgDeviceRuntimeInfo() != nil
	}
	type path struct {
		transport   string
		network     uint32
		managed     [2]*pb.WireGuardConfig
		external    [2]*pb.WireGuardConfig
		source      *netstack.Net
		destination netip.Addr
	}
	paths := []*path{}
	for n, name := range []string{"udp", "ws", "independent"} {
		transport := name
		if name == "independent" {
			transport = "udp"
		}
		api("/api/v2/wg/network/create", &pb.CreateNetworkRequest{Network: &pb.Network{Name: "e2e-" + name, Cidr: fmt.Sprintf("10.246.%d.0/24", n)}}, &pb.CreateNetworkResponse{})
		listed := &pb.ListNetworksResponse{}
		api("/api/v2/wg/network/list", &pb.ListNetworksRequest{Page: proto.Int32(1), PageSize: proto.Int32(100)}, listed)
		p := &path{transport: transport}
		for _, network := range listed.GetNetworks() {
			if network.GetName() == "e2e-"+name {
				p.network = network.GetId()
			}
		}
		require.NotZero(t, p.network)
		for i := range agents {
			agentIndex, interfaceName := i, "wg-"+name
			if name == "independent" {
				agentIndex, interfaceName = 0, fmt.Sprintf("wg-local-%d", i)
			}
			port := wireGuardTestPort(t)
			eps := []*pb.Endpoint{{Host: "127.0.0.1", Port: uint32(port), Type: "udp"}}
			if transport == "ws" {
				eps = append(eps, &pb.Endpoint{Host: "127.0.0.1", Port: uint32(port), Type: "ws", Uri: fmt.Sprintf("ws://127.0.0.1:%d", port)})
			}
			response := &pb.CreateWireGuardResponse{}
			api("/api/v2/wg/create", &pb.CreateWireGuardRequest{WireguardConfig: &pb.WireGuardConfig{AgentId: agents[agentIndex].GetAgent().GetAgentId(), InterfaceName: interfaceName, DisplayName: fmt.Sprintf("%s-%d", interfaceName, i), NetworkId: p.network, ListenPort: uint32(port), WsListenPort: uint32(port), UseGvisorNet: true, AdvertisedEndpoints: eps}}, response)
			// Get 返回已持久化的 Endpoint ID，供 Link 精确指定 UDP / WS 数据通道。
			got := &pb.GetWireGuardResponse{}
			api("/api/v2/wg/get", &pb.GetWireGuardRequest{Id: proto.Uint32(response.GetWireguardConfig().GetId())}, got)
			p.managed[i] = got.GetWireguardConfig()
			require.Eventually(t, func() bool { _, ok := runtimeInfo(p.managed[i].GetId()); return ok }, 10*time.Second, 200*time.Millisecond)
		}
		var target *pb.Endpoint
		for _, ep := range p.managed[1].GetAdvertisedEndpoints() {
			if ep.GetType() == transport {
				target = ep
			}
		}
		require.NotNil(t, target)
		api("/api/v2/wg/link/create", &pb.CreateWireGuardLinkRequest{WireguardLink: &pb.WireGuardLink{FromWireguardId: p.managed[0].GetId(), ToWireguardId: p.managed[1].GetId(), Active: true, ToEndpoint: target, UpBandwidthMbps: 100, DownBandwidthMbps: 100, LatencyMs: 1, DialMode: pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_ACTIVE}}, &pb.CreateWireGuardLinkResponse{})
		paths = append(paths, p)
	}
	// external 配置通过真实 API 创建、导出，不向 Master 注入运行状态。
	for _, p := range paths {
		for i := range agents {
			response := &pb.CreateWireGuardResponse{}
			require.Eventually(t, func() bool {
				code, err := sendFreshRequest(router, token, "/api/v2/wg/create", &pb.CreateWireGuardRequest{WireguardConfig: &pb.WireGuardConfig{MemberKind: defs.WGMemberExternal, DisplayName: fmt.Sprintf("external-%s-%d", p.transport, i), NetworkId: p.network, AccessPointWgId: p.managed[i].GetId()}}, response)
				return err == nil && code == 200
			}, 75*time.Second, time.Second, "creating external device")
			p.external[i] = response.GetWireguardConfig()
			require.Empty(t, p.external[i].GetAgentId())
			require.Equal(t, p.managed[i].GetId(), p.external[i].GetAccessPointWgId())
		}
		var dest *netstack.Net
		for i := range agents {
			exported := &pb.GetExternalDeviceConfResponse{}
			api("/api/v2/wg/external_device_conf", &pb.GetExternalDeviceConfRequest{WireguardId: proto.Uint32(p.external[i].GetId())}, exported)
			values := map[string]string{}
			for _, line := range strings.Split(exported.GetConf(), "\n") {
				if key, value, ok := strings.Cut(line, "="); ok {
					values[strings.TrimSpace(key)] = strings.TrimSpace(value)
				}
			}
			apKey, err := wgtypes.ParseKey(p.managed[i].GetPrivateKey())
			require.NoError(t, err)
			require.Equal(t, apKey.PublicKey().String(), values["PublicKey"])
			require.Equal(t, fmt.Sprintf("127.0.0.1:%d", p.managed[i].GetListenPort()), values["Endpoint"])
			cidr, err := netip.ParsePrefix(p.external[i].GetLocalAddress())
			require.NoError(t, err)
			require.Contains(t, values["AllowedIPs"], cidr.Masked().String())
			require.True(t, values["PrivateKey"] == p.external[i].GetPrivateKey(), "export must contain its own private key")
			stack, address := wireGuardExternalTestDevice(t, values)
			if i == 0 {
				p.source = stack
			} else {
				dest = stack
				p.destination = address
			}
		}
		echo, err := dest.ListenTCPAddrPort(netip.AddrPortFrom(p.destination, 8080))
		require.NoError(t, err)
		t.Cleanup(func() { echo.Close() })
		go func() {
			for {
				c, err := echo.Accept()
				if err != nil {
					return
				}
				go func() { defer c.Close(); _ = c.SetDeadline(time.Now().Add(5 * time.Second)); _, _ = io.Copy(c, c) }()
			}
		}()
	}
	checkTraffic := func(p *path, label string) {
		t.Helper()
		var lastErr error
		started, nextLog := time.Now(), time.Now().Add(20*time.Second)
		// 上报最多等 60 秒，沿用 180 秒选路冷却，再给完整同步与握手留时间。
		for time.Since(started) < 300*time.Second {
			lastErr = wireGuardTestEcho(p.source, p.destination, p.transport+":"+label)
			if lastErr == nil {
				info, ok := runtimeInfo(p.managed[0].GetId())
				key, err := wgtypes.ParseKey(p.managed[1].GetPrivateKey())
				require.NoError(t, err)
				publicKey := key.PublicKey()
				matched := false
				for _, peer := range info.GetPeers() {
					if peer.GetPublicKey() == publicKey.String() || peer.GetPublicKey() == hex.EncodeToString(publicKey[:]) {
						matched = peer.GetActiveTransport() == p.transport && peer.GetLastHandshakeTimeSec() > 0 && peer.GetRxBytes() > 0
					}
				}
				if !ok || !matched {
					lastErr = fmt.Errorf("waiting for exact peer and %s transport", p.transport)
				}
			}
			if lastErr == nil {
				t.Logf("traffic network=%d %s: %s passed (%s)", p.network, p.transport, label, time.Since(started).Round(time.Millisecond))
				return
			}
			if time.Now().After(nextLog) {
				t.Logf("traffic %s: %s after %s: %v", p.transport, label, time.Since(started).Round(time.Second), lastErr)
				for _, cfg := range p.managed {
					info, ok := runtimeInfo(cfg.GetId())
					t.Logf("runtime wg=%d available=%t peers=%d", cfg.GetId(), ok, len(info.GetPeers()))
					for _, peer := range info.GetPeers() {
						t.Logf("peer key=%s allowed=%v transport=%s handshake=%d rx=%d tx=%d", peer.GetPublicKey(), peer.GetAllowedIps(), peer.GetActiveTransport(), peer.GetLastHandshakeTimeSec(), peer.GetRxBytes(), peer.GetTxBytes())
					}
				}
				nextLog = time.Now().Add(20 * time.Second)
			}
			time.Sleep(300 * time.Millisecond)
		}
		require.NoError(t, lastErr, "%s: %s", p.transport, label)
	}
	for _, p := range paths {
		checkTraffic(p, "two-agent-relay")

	}
	// external 查询只读取 Master 收到的周期上报，不能被直接运行查询替代。
	checkReports := func() {
		for _, p := range paths {
			for _, cfg := range p.external {
				key, err := wgtypes.ParseKey(cfg.GetPrivateKey())
				require.NoError(t, err)
				publicKey := key.PublicKey()
				require.Eventually(t, func() bool {
					info, ok := runtimeInfo(cfg.GetId())
					if !ok || len(info.GetPeers()) != 1 {
						return false
					}
					peer := info.GetPeers()[0]
					return (peer.GetPublicKey() == publicKey.String() || peer.GetPublicKey() == hex.EncodeToString(publicKey[:])) && peer.GetLastHandshakeTimeSec() > 0 && peer.GetRxBytes() > 0
				}, 75*time.Second, time.Second, "periodic report for external %d", cfg.GetId())
			}
		}
		t.Log("periodic reports: all six interfaces matched their external peer keys")
	}
	checkReports()
	stopMaster()
	// 覆盖至少一次 30 秒完整同步；Master 不可达时不得清空正在运行的接口。
	for started := time.Now(); time.Since(started) < 35*time.Second; time.Sleep(time.Second) {
		for _, p := range paths {
			require.NoError(t, wireGuardTestEcho(p.source, p.destination, p.transport+":master-offline"))
		}
	}
	t.Log("master-offline: UDP and WS traffic stayed available for 35s")
	stopMaster = launch("master", "master", masterEnv)
	waitMaster()
	for i := range agents {
		waitAgent(i)
	}
	for _, p := range paths {
		checkTraffic(p, "master-restarted")
	}
	checkReports()
	// 独立网络只运行在 Agent 0；其他接口改动及 Agent 1 停启期间持续验证它。
	monitorCtx, stopMonitor := context.WithCancel(context.Background())
	monitorDone, monitorErrors := make(chan struct{}), make(chan error, 1)
	go func() {
		defer close(monitorDone)
		for {
			if err := wireGuardTestEcho(paths[2].source, paths[2].destination, "agent-0-independent"); err != nil {
				monitorErrors <- err
				return
			}
			select {
			case <-monitorCtx.Done():
				return
			case <-time.After(time.Second):
			}
		}
	}()
	t.Cleanup(func() { stopMonitor(); <-monitorDone })
	// 改名由完整清单删除旧接口，运行端口保持原值；同宿主的 WS 接口仍可通信。
	renamed := proto.Clone(paths[0].managed[0]).(*pb.WireGuardConfig)
	renamed.InterfaceName = "wg-renamed"
	api("/api/v2/wg/update", &pb.UpdateWireGuardRequest{WireguardConfig: renamed}, &pb.UpdateWireGuardResponse{})
	paths[0].managed[0] = renamed
	require.Eventually(t, func() bool {
		info, ok := runtimeInfo(renamed.GetId())
		return ok && info.GetInterfaceName() == "wg-renamed"
	}, 40*time.Second, 300*time.Millisecond)
	for _, p := range paths {
		checkTraffic(p, "interface-renamed")
	}
	require.NoError(t, wireGuardTestEcho(paths[0].source, paths[0].destination, strings.Repeat("restart-evidence", 2048)))
	beforeRestart, ok := runtimeInfo(paths[0].managed[0].GetId())
	require.True(t, ok)
	var beforeRx uint64
	for _, peer := range beforeRestart.GetPeers() {
		beforeRx += peer.GetRxBytes()
	}
	require.Greater(t, beforeRx, uint64(30000))
	api("/api/v2/wg/restart", &pb.RestartWireGuardRequest{Id: proto.Uint32(paths[0].managed[0].GetId())}, &pb.RestartWireGuardResponse{})
	require.Eventually(t, func() bool {
		info, ok := runtimeInfo(paths[0].managed[0].GetId())
		var rx uint64
		for _, peer := range info.GetPeers() {
			rx += peer.GetRxBytes()
		}
		return ok && rx < beforeRx
	}, 15*time.Second, 100*time.Millisecond, "restart must reset device counters")
	for _, p := range paths {
		checkTraffic(p, "interface-restarted")
	}

	paused := &pb.StopAgentResponse{}
	api("/api/v2/agent/stop", &pb.StopAgentRequest{AgentId: agents[1].GetAgent().GetAgentId(), ExpectedVersion: 1}, paused)
	require.Eventually(t, func() bool { _, ok := runtimeInfo(paths[0].managed[1].GetId()); return !ok }, 10*time.Second, 200*time.Millisecond)
	require.Error(t, wireGuardTestEcho(paths[0].source, paths[0].destination, "paused"))
	api("/api/v2/agent/start", &pb.StartAgentRequest{AgentId: agents[1].GetAgent().GetAgentId(), ExpectedVersion: paused.GetAgent().GetVersion()}, &pb.StartAgentResponse{})
	for _, p := range paths {
		checkTraffic(p, "agent-resumed")
	}
	stops[1]()
	stops[1] = launch("agent-1", "agent", agentEnvs[1])
	waitAgent(1)
	for _, p := range paths {
		checkTraffic(p, "agent-process-restarted")
	}
	// 离线删除 managed 接口前先删除依赖它的 external，保留原接入点约束。
	p := paths[0]
	api("/api/v2/wg/delete", &pb.DeleteWireGuardRequest{Id: proto.Uint32(p.external[1].GetId())}, &pb.DeleteWireGuardResponse{})
	stops[1]()
	api("/api/v2/wg/delete", &pb.DeleteWireGuardRequest{Id: proto.Uint32(p.managed[1].GetId())}, &pb.DeleteWireGuardResponse{})
	stops[1] = launch("agent-1", "agent", agentEnvs[1])
	waitAgent(1)
	checkTraffic(paths[1], "offline-delete-isolated")
	require.True(t, wireGuardPortFree(p.managed[1].GetListenPort()))
	require.Error(t, wireGuardTestEcho(p.source, p.destination, "offline-deleted"))
	stopMonitor()
	<-monitorDone
	select {
	case err := <-monitorErrors:
		require.NoError(t, err, "Agent 0 independent traffic interrupted")
	default:
	}
	t.Log("Agent 0 independent traffic survived sibling changes and Agent 1 lifecycle")
	api("/api/v2/wg/network/delete", &pb.DeleteNetworkRequest{Id: proto.Uint32(paths[1].network)}, &pb.DeleteNetworkResponse{})
	for _, cfg := range paths[1].managed {
		require.Eventually(t, func() bool { return wireGuardPortFree(cfg.GetListenPort()) }, 10*time.Second, 200*time.Millisecond)
	}
	require.Error(t, wireGuardTestEcho(paths[1].source, paths[1].destination, "deleted"))
	api("/api/v2/wg/network/delete", &pb.DeleteNetworkRequest{Id: proto.Uint32(paths[0].network)}, &pb.DeleteNetworkResponse{})
	require.Eventually(t, func() bool { return wireGuardPortFree(paths[0].managed[0].GetListenPort()) }, 10*time.Second, 200*time.Millisecond)
	api("/api/v2/wg/network/delete", &pb.DeleteNetworkRequest{Id: proto.Uint32(paths[2].network)}, &pb.DeleteNetworkResponse{})
	for _, cfg := range paths[2].managed {
		require.Eventually(t, func() bool { return wireGuardPortFree(cfg.GetListenPort()) }, 10*time.Second, 200*time.Millisecond)
	}
	require.Error(t, wireGuardTestEcho(paths[2].source, paths[2].destination, "deleted"))
	t.Logf("acceptance artifacts: %s", artifacts)
}

func wireGuardTestPort(t *testing.T) int {
	t.Helper()
	for range 20 {
		tcp, err := net.Listen("tcp", "127.0.0.1:0")
		require.NoError(t, err)
		port := tcp.Addr().(*net.TCPAddr).Port
		udp, err := net.ListenPacket("udp", fmt.Sprintf("127.0.0.1:%d", port))
		tcp.Close()
		if err == nil {
			udp.Close()
			return port
		}
	}
	t.Fatal("no free TCP/UDP port")
	return 0
}

func wireGuardPortFree(port uint32) bool {
	udp, err := net.ListenPacket("udp", fmt.Sprintf("0.0.0.0:%d", port))
	if err != nil {
		return false
	}
	udp.Close()
	tcp, err := net.Listen("tcp", fmt.Sprintf("0.0.0.0:%d", port))
	if err != nil {
		return false
	}
	tcp.Close()
	return true
}

func wireGuardExternalTestDevice(t *testing.T, values map[string]string) (*netstack.Net, netip.Addr) {
	t.Helper()
	address, err := netip.ParsePrefix(values["Address"])
	require.NoError(t, err)
	privateKey, err := wgtypes.ParseKey(values["PrivateKey"])
	require.NoError(t, err)
	host, portText, err := net.SplitHostPort(values["Endpoint"])
	require.NoError(t, err)
	port, err := strconv.Atoi(portText)
	require.NoError(t, err)
	tun, stack, err := netstack.CreateNetTUN([]netip.Addr{address.Addr()}, nil, 1200)
	require.NoError(t, err)
	dev := device.NewDevice(tun, conn.NewDefaultBind(), device.NewLogger(device.LogLevelError, "external: "))
	t.Cleanup(dev.Close)
	peers := &defs.WireGuardPeerConfig{WireGuardPeerConfig: &pb.WireGuardPeerConfig{PublicKey: values["PublicKey"], Endpoint: &pb.Endpoint{Host: host, Port: uint32(port), Type: "udp"}, AllowedIps: strings.Split(values["AllowedIPs"], ", "), PersistentKeepalive: 1}}
	require.NoError(t, dev.IpcSet(wgsvc.NewUAPIBuilder().WithPrivateKey(privateKey).AddPeerConfig(peers).Build()))
	require.NoError(t, dev.Up())
	return stack, address.Addr()
}

func wireGuardTestEcho(stack *netstack.Net, destination netip.Addr, body string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	c, err := stack.DialContextTCPAddrPort(ctx, netip.AddrPortFrom(destination, 8080))
	if err != nil {
		return err
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(2 * time.Second))
	if _, err = c.Write([]byte(body)); err != nil {
		return err
	}
	response := make([]byte, len(body))
	if _, err = io.ReadFull(c, response); err != nil {
		return err
	}
	if string(response) != body {
		return fmt.Errorf("echo payload mismatch")
	}
	return nil
}

func TestWorkerIngressAgentEndToEnd(t *testing.T) {
	binaryPath := os.Getenv("WORKER_INGRESS_WORKERD_BINARY")
	if binaryPath == "" {
		t.Skip("设置 WORKER_INGRESS_WORKERD_BINARY 以验证真实 workerd 流量")
	}
	binaryPath, err := exec.LookPath(binaryPath)
	require.NoError(t, err)
	version, err := exec.Command(binaryPath, "--version").CombinedOutput()
	require.NoError(t, err)
	t.Logf("workerd: %s", version)
	master := newFreshInstallMaster(t, filepath.Join(t.TempDir(), "data.db")+"?_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)")
	require.Equal(t, 200, freshRequest(t, master.router, "", "/api/v2/auth/register", &pb.RegisterRequest{
		Username: proto.String("admin"), Password: proto.String("password"), Email: proto.String("admin@example.com"),
	}, &pb.RegisterResponse{}))
	token := freshLogin(t, master, "admin", "password")
	agents := []*pb.CreateAgentResponse{createWorkerAgent(t, master, token, "agent-a"), createWorkerAgent(t, master, token, "agent-b")}
	workers := make([]*pb.Worker, 2)
	servers := make([]*pb.FRPServerInfo, 2)
	bindPorts := []int{structuredConfigUnusedPort(t), structuredConfigUnusedPort(t)}
	httpPorts := []int{structuredConfigUnusedPort(t), structuredConfigUnusedPort(t)}
	for i, agent := range agents {
		name := fmt.Sprintf("worker-%c", 'a'+i)
		created := &pb.CreateWorkerResponse{}
		require.Equal(t, 200, freshRequest(t, master.router, token, "/api/v2/worker/create", &pb.CreateWorkerRequest{
			AgentIds: []string{agent.GetAgent().GetAgentId()}, Worker: &pb.Worker{Name: proto.String(name), CodeEntry: proto.String("entry.js"),
				Code: proto.String(fmt.Sprintf(`export default { async fetch(request) { return new Response(%q + new URL(request.url).pathname); } };`, name+":")),
			},
		}, created))
		workers[i] = created.GetWorker()
		server := &pb.CreateFRPServerResponse{}
		require.Equal(t, 200, freshRequest(t, master.router, token, "/api/v2/frp/server/create", &pb.CreateFRPServerRequest{ConnectUrls: []string{"tcp://entry.test:7000"},
			Name: fmt.Sprintf("server-%d", i), AgentId: proto.String(agent.GetAgent().GetAgentId()),
			ConfigMode: pb.FRPConfigMode_FRP_CONFIG_MODE_STRUCTURED, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING,
			ServerConfigJson: []byte(fmt.Sprintf(`{"bindAddr":"127.0.0.1","bindPort":%d,"proxyBindAddr":"127.0.0.1","vhostHTTPPort":%d,"subDomainHost":"example.test"}`, bindPorts[i], httpPorts[i])),
		}, server))
		servers[i] = server.GetServer()
	}
	type ingress struct {
		clientID, proxyID, host, subdomain string
		version                            int64
	}
	ingresses := make([]ingress, 4)
	for i := range ingresses {
		agentIndex, serverIndex := i/2, i%2
		client := &pb.CreateFRPClientResponse{}
		require.Equal(t, 200, freshRequest(t, master.router, token, "/api/v2/frp/client/create", &pb.CreateFRPClientRequest{
			Name: fmt.Sprintf("client-%d", i), AgentId: proto.String(agents[agentIndex].GetAgent().GetAgentId()),
			ConfigMode: pb.FRPConfigMode_FRP_CONFIG_MODE_STRUCTURED, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING,
			CommonConfigJson: []byte(fmt.Sprintf(`{"serverAddr":"127.0.0.1","serverPort":%d,"loginFailExit":false}`, bindPorts[serverIndex])),
		}, client))
		item := &ingresses[i]
		item.clientID = client.GetClient().GetFrpClientId()
		item.host, item.subdomain = fmt.Sprintf("client-%d.ingress.test", i), fmt.Sprintf("client-%d", i)
		created := &pb.CreateWorkerIngressV2Response{}
		require.Equal(t, 200, freshRequest(t, master.router, token, "/api/v2/worker/ingress/create", &pb.CreateWorkerIngressV2Request{
			WorkerId: workers[agentIndex].GetWorkerId(), FrpClientId: item.clientID, ExpectedVersion: 1,
			TypedConfigJson: []byte(fmt.Sprintf(`{"name":"ingress-%d","type":"http","customDomains":[%q]}`, i, item.host)),
		}, created))
		item.proxyID, item.version = created.GetProxy().GetFrpClientProxyId(), created.GetVersion()
	}
	address, _ := startStructuredConfigMaster(t, master)
	for _, agent := range agents {
		startWorkerAgentProcessWithBinary(t, address, agent, binaryPath, t.TempDir())
	}
	for i, item := range ingresses {
		requireStructuredConfigRuntime(t, master, token, item.clientID, servers[i%2].GetFrpServerId(), item.version)
		expected := fmt.Sprintf("worker-%c:/initial", 'a'+i/2)
		requireWorkerIngressHTTP(t, httpPorts[i%2], item.host, "/initial", http.StatusOK, expected)
	}
	// 上游 HTTP 负载均衡组只能使用同一个域名，分别验证两种域名配置。
	for i := range ingresses {
		item := &ingresses[i]
		updated := &pb.UpdateFRPClientProxyResponse{}
		require.Equal(t, 200, freshRequest(t, master.router, token, "/api/v2/frp/client/proxy/update", &pb.UpdateFRPClientProxyRequest{
			FrpClientId: item.clientID, FrpClientProxyId: item.proxyID, ExpectedVersion: item.version,
			TypedConfigJson: []byte(fmt.Sprintf(`{"name":"ingress-%d","type":"http","subdomain":%q}`, i, item.subdomain)),
		}, updated))
		previousHost := item.host
		item.host, item.version = item.subdomain+".example.test", updated.GetVersion()
		requireWorkerIngressHTTP(t, httpPorts[i%2], item.host, "/subdomain", http.StatusOK, fmt.Sprintf("worker-%c:/subdomain", 'a'+i/2))
		requireWorkerIngressHTTP(t, httpPorts[i%2], previousHost, "/subdomain", http.StatusNotFound, "")
	}
	t.Log("2 Agents / 2 FRPS / 4 FRPC: customDomains and subdomain traffic passed")

	first := &ingresses[0]
	previousHost := first.host
	first.host = "updated.ingress.test"
	updatedProxy := &pb.UpdateFRPClientProxyResponse{}
	require.Equal(t, 200, freshRequest(t, master.router, token, "/api/v2/frp/client/proxy/update", &pb.UpdateFRPClientProxyRequest{
		FrpClientId: first.clientID, FrpClientProxyId: first.proxyID, ExpectedVersion: first.version,
		TypedConfigJson: []byte(fmt.Sprintf(`{"name":"ingress-0","type":"http","customDomains":[%q]}`, first.host)),
	}, updatedProxy))
	first.version = updatedProxy.GetVersion()
	requireWorkerIngressHTTP(t, httpPorts[0], first.host, "/updated", http.StatusOK, "worker-a:/updated")
	requireWorkerIngressHTTP(t, httpPorts[0], previousHost, "/updated", http.StatusNotFound, "")

	updatedWorker := &pb.UpdateWorkerResponse{}
	require.Equal(t, 200, freshRequest(t, master.router, token, "/api/v2/worker/update", &pb.UpdateWorkerRequest{
		ExpectedVersion: workers[0].GetVersion(), AgentIds: workers[0].GetAgentIds(),
		Worker: &pb.Worker{WorkerId: proto.String(workers[0].GetWorkerId()), Socket: &pb.Socket{Address: proto.String("unix-abstract:" + workers[0].GetWorkerId() + "-updated")}},
	}, updatedWorker))
	workers[0] = updatedWorker.GetWorker()
	for i := 0; i < 2; i++ {
		item := &ingresses[i]
		item.version++
		fetched := &pb.GetFRPClientProxyResponse{}
		require.Equal(t, 200, freshRequest(t, master.router, token, "/api/v2/frp/client/proxy/get", &pb.GetFRPClientProxyRequest{FrpClientId: item.clientID, FrpClientProxyId: item.proxyID}, fetched))
		require.Equal(t, item.proxyID, fetched.GetProxy().GetFrpClientProxyId())
		require.Contains(t, string(fetched.GetProxy().GetTypedConfigJson()), "@"+workers[0].GetWorkerId()+"-updated")
		requireStructuredConfigRuntime(t, master, token, item.clientID, servers[i].GetFrpServerId(), item.version)
		requireWorkerIngressHTTP(t, httpPorts[i], item.host, "/socket", http.StatusOK, "worker-a:/socket")
	}
	t.Log("generic Proxy domain update and Worker Socket cascade passed")

	require.Equal(t, 200, freshRequest(t, master.router, token, "/api/v2/worker/update", &pb.UpdateWorkerRequest{
		ExpectedVersion: workers[0].GetVersion(), AgentIds: []string{}, Worker: &pb.Worker{WorkerId: proto.String(workers[0].GetWorkerId())},
	}, &pb.UpdateWorkerResponse{}))
	listed := &pb.ListWorkerIngressesResponse{}
	require.Equal(t, 200, freshRequest(t, master.router, token, "/api/v2/worker/ingress/list", &pb.ListWorkerIngressesRequest{WorkerId: workers[0].GetWorkerId()}, listed))
	require.Empty(t, listed.GetProxies())
	for i, item := range ingresses {
		if i < 2 {
			requireStructuredConfigRuntime(t, master, token, item.clientID, servers[i%2].GetFrpServerId(), item.version+1)
			requireWorkerIngressHTTP(t, httpPorts[i%2], item.host, "/removed", http.StatusNotFound, "")
			requireWorkerIngressHTTP(t, httpPorts[i%2], item.subdomain+".example.test", "/removed", http.StatusNotFound, "")
		} else {
			requireWorkerIngressHTTP(t, httpPorts[i%2], item.host, "/unaffected", http.StatusOK, "worker-b:/unaffected")
		}
	}
	require.Equal(t, 200, freshRequest(t, master.router, token, "/api/v2/worker/delete", &pb.RemoveWorkerRequest{WorkerId: proto.String(workers[1].GetWorkerId()), ExpectedVersion: workers[1].GetVersion()}, &pb.RemoveWorkerResponse{}))
	for i := 2; i < 4; i++ {
		item := ingresses[i]
		proxies := &pb.ListFRPClientProxiesResponse{}
		require.Equal(t, 200, freshRequest(t, master.router, token, "/api/v2/frp/client/proxy/list", &pb.ListFRPClientProxiesRequest{FrpClientId: item.clientID}, proxies))
		require.Empty(t, proxies.GetProxies())
		requireStructuredConfigRuntime(t, master, token, item.clientID, servers[i%2].GetFrpServerId(), item.version+1)
		requireWorkerIngressHTTP(t, httpPorts[i%2], item.host, "/deleted", http.StatusNotFound, "")
		requireWorkerIngressHTTP(t, httpPorts[i%2], item.subdomain+".example.test", "/deleted", http.StatusNotFound, "")
	}
	t.Log("Agent removal and Worker deletion removed routes; other Worker stayed available")
}

func requireWorkerIngressHTTP(t *testing.T, port int, host, path string, status int, expected string) {
	t.Helper()
	client := &http.Client{Timeout: 2 * time.Second}
	var last string
	defer func() {
		if t.Failed() {
			t.Log(last)
		}
	}()
	require.Eventually(t, func() bool {
		request, err := http.NewRequest(http.MethodGet, fmt.Sprintf("http://127.0.0.1:%d%s", port, path), nil)
		if err != nil {
			last = err.Error()
			return false
		}
		request.Host = host
		response, err := client.Do(request)
		if err != nil {
			last = err.Error()
			return false
		}
		defer response.Body.Close()
		body, err := io.ReadAll(response.Body)
		last = fmt.Sprintf("status=%d body=%s error=%v", response.StatusCode, body, err)
		return err == nil && response.StatusCode == status && (expected == "" || string(body) == expected)
	}, 2*defs.PullConfigDuration+15*time.Second, 100*time.Millisecond, "host=%s path=%s", host, path)

}

// 两个独立进程验收复用编译与收尾；场景本身仍通过正常 API 驱动。
func buildAgentTestCLI(t *testing.T, artifacts string) string {
	t.Helper()
	binary := filepath.Join(artifacts, "frpp")
	build := exec.Command("go", "build", "-o", binary, "./cmd/frpp")
	build.Dir = "../../.."
	output, err := build.CombinedOutput()
	require.NoError(t, err, "%s", output)
	return binary
}

func launchAgentTestCLI(t *testing.T, binary, artifacts, workDir, name, role string, env []string, keep bool, args ...string) func() {
	t.Helper()
	require.NoError(t, os.MkdirAll(workDir, 0700))
	log, err := os.OpenFile(filepath.Join(artifacts, name+".log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	require.NoError(t, err)
	command := exec.Command(binary, append([]string{role}, args...)...)
	command.Dir = workDir
	command.Env = append([]string{"PATH=" + os.Getenv("PATH"), "HOME=" + os.Getenv("HOME"), "GIN_MODE=release", "AGENT_FEATURES_ENABLE_FUNCTIONS=false", "LOGGER_DEFAULT_LOGGER_LEVEL=warn"}, env...)
	command.Stdout, command.Stderr = log, log
	require.NoError(t, command.Start(), "start %s", name)
	t.Logf("%s pid=%d", name, command.Process.Pid)
	done := make(chan error, 1)
	go func() { done <- command.Wait(); log.Close() }()
	stop := sync.OnceFunc(func() {
		_ = command.Process.Signal(syscall.SIGTERM)
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("%s exited unsuccessfully: %v; see %s.log", name, err, name)
			}
		case <-time.After(15 * time.Second):
			_ = command.Process.Kill()
			<-done
			t.Errorf("%s did not stop", name)
		}
	})
	t.Cleanup(func() {
		if !keep || t.Failed() {
			stop()
		}
	})
	return stop
}

// 验收真实 API、双传输与 CLI。仅显式指定目录时保留隔离日志和数据库。
func TestAgentManagementEndToEnd(t *testing.T) {
	if testing.Short() {
		t.Skip("independent CLI management test")
	}
	artifacts := os.Getenv("FRPP_MANAGEMENT_ARTIFACT_DIR")
	if artifacts == "" {
		artifacts = t.TempDir()
	}
	artifacts, err := filepath.Abs(artifacts)
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(artifacts, 0700))
	binary := buildAgentTestCLI(t, artifacts)
	launch := func(name, role string, env []string) func() {
		workDir := filepath.Join(artifacts, name)
		return launchAgentTestCLI(t, binary, artifacts, workDir, name, role, append(append([]string{}, env...), "HOME="+workDir), false)
	}
	apiPort, rpcPort := wireGuardTestPort(t), wireGuardTestPort(t)
	apiURL := fmt.Sprintf("http://127.0.0.1:%d", apiPort)
	dbPath := filepath.Join(artifacts, "master.db")
	masterEnv := []string{
		"MASTER_API_HOST=127.0.0.1", "MASTER_RPC_HOST=127.0.0.1",
		fmt.Sprintf("MASTER_API_PORT=%d", apiPort), fmt.Sprintf("MASTER_RPC_PORT=%d", rpcPort),
		"APP_GLOBAL_SECRET=management-e2e-isolated", "APP_ENABLE_REGISTER=true", "DB_DSN=" + dbPath + "?_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)",
	}
	stopMaster := launch("master", "master", masterEnv)
	waitMaster := func() {
		require.Eventually(t, func() bool {
			client := http.Client{Timeout: time.Second}
			resp, err := client.Get(apiURL + "/health")
			if err != nil {
				return false
			}
			resp.Body.Close()
			return true
		}, 15*time.Second, 100*time.Millisecond, "Master HTTP ready")
	}
	waitMaster()
	endpoint, err := url.Parse(apiURL)
	require.NoError(t, err)
	router := httputil.NewSingleHostReverseProxy(endpoint)
	router.Transport = &http.Transport{ResponseHeaderTimeout: 10 * time.Second}
	token := ""
	api := func(path string, req, resp proto.Message) {
		t.Helper()
		require.Equal(t, 200, freshRequest(t, router, token, path, req, resp), "API %s", path)
	}
	login := func(name string) string {
		response := &pb.LoginResponse{}
		api("/api/v2/auth/login", &pb.LoginRequest{Username: proto.String(name), Password: proto.String("password")}, response)
		require.True(t, response.GetToken() != "", "login %s", name)
		return response.GetToken()
	}
	for _, name := range []string{"admin", "other-user", "other-tenant"} {
		api("/api/v2/auth/register", &pb.RegisterRequest{Username: proto.String(name), Password: proto.String("password"), Email: proto.String(name + "@example.com")}, &pb.RegisterResponse{})
	}
	// 暂无租户管理 API；只准备用户归属，鉴权仍通过真实登录和管理请求。
	db, err := sql.Open("sqlite", dbPath)
	require.NoError(t, err)
	_, err = db.Exec("UPDATE users SET tenant_id = 2 WHERE user_name = ?", "other-tenant")
	require.NoError(t, err)
	require.NoError(t, db.Close())
	token = login("admin")
	otherUser, otherTenant := login("other-user"), login("other-tenant")
	agents := [2]*pb.CreateAgentResponse{{}, {}}
	agentEnvs := [2][]string{}
	stops := [2]func(){}
	for i := range agents {
		api("/api/v2/agent/create", &pb.CreateAgentRequest{Name: fmt.Sprintf("management-agent-%d", i)}, agents[i])
		rpcURL := fmt.Sprintf("grpc://127.0.0.1:%d", rpcPort)
		if i == 1 {
			rpcURL = fmt.Sprintf("ws://127.0.0.1:%d/api/v2/wsgrpc", apiPort)
		}
		agentEnvs[i] = []string{
			"AGENT_ID=" + agents[i].GetAgent().GetAgentId(), "AGENT_SECRET=" + agents[i].GetSecret(),
			"AGENT_API_URL=" + apiURL, "AGENT_RPC_URL=" + rpcURL, "AGENT_TLS_RPC=true", "AGENT_TLS_INSECURE_SKIP_VERIFY=false",
			"LOGGER_DEFAULT_LOGGER_LEVEL=info", "AGENT_FEATURES_ENABLE_FUNCTIONS=true", "AGENT_WORKER_WORKERD_DOWNLOAD_URL_USE_PROXY=false", fmt.Sprintf("FRPP_MANAGEMENT_MARKER=agent-%d", i),
			"DB_DSN=" + filepath.Join(artifacts, fmt.Sprintf("agent-%d.db", i)),
			"AGENT_WORKER_WORKERD_WORK_DIR=" + filepath.Join(artifacts, fmt.Sprintf("agent-%d/worker", i)),
		}
		stops[i] = launch(fmt.Sprintf("agent-%d", i), "agent", agentEnvs[i])
	}
	waitAgent := func(i int) {
		require.Eventually(t, func() bool {
			response := &pb.GetAgentResponse{}
			code, err := sendFreshRequest(router, token, "/api/v2/agent/get", &pb.GetAgentRequest{AgentId: agents[i].GetAgent().GetAgentId()}, response)
			return err == nil && code == 200 && response.GetAgent().GetConnection().GetOnline()
		}, 20*time.Second, 100*time.Millisecond, "Agent %d online", i)
	}
	for i := range agents {
		waitAgent(i)
	}
	checkAgentOperations(t, router, token, []string{otherUser, otherTenant}, agents, artifacts, binary)
	t.Logf("topology: HTTP %s; agent-0 gRPC TLS, agent-1 WS; isolated process directories", apiURL)
	managementURL := func(i int, path string) string {
		return apiURL + "/api/v2/agent/" + agents[i].GetAgent().GetAgentId() + "/" + path
	}
	client := &http.Client{Transport: &http.Transport{ResponseHeaderTimeout: 5 * time.Second}}
	t.Cleanup(client.CloseIdleConnections)
	request := func(i int, path, bearer string) *http.Response {
		t.Helper()
		req, err := http.NewRequest(http.MethodGet, managementURL(i, path), nil)
		require.NoError(t, err)
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		resp, err := client.Do(req)
		require.NoError(t, err, "GET agent-%d/%s", i, path)
		return resp
	}
	for _, bearer := range []string{otherUser, otherTenant} {
		for _, path := range []string{"pty", "tunnel/dial?host=127.0.0.1&port=1", "log"} {
			resp := request(0, path, bearer)
			require.Equal(t, http.StatusForbidden, resp.StatusCode, "cross-owner/tenant %s", path)
			resp.Body.Close()
		}
	}
	invalidToken := "management-invalid-credential"
	restricted := &pb.SignTokenResponse{}
	api("/api/v2/user/sign-token", &pb.SignTokenRequest{ExpiresIn: proto.Int64(3600)}, restricted)
	for _, bearer := range []string{"", invalidToken, restricted.GetToken()} {
		for _, path := range []string{"pty", "tunnel/dial?host=127.0.0.1&port=1", "log"} {
			resp := request(0, path, bearer)
			body, err := io.ReadAll(resp.Body)
			resp.Body.Close()
			require.NoError(t, err)
			require.NotEqual(t, http.StatusSwitchingProtocols, resp.StatusCode)
			if resp.StatusCode == http.StatusOK {
				var envelope freshHTTPResponse
				require.NoError(t, json.Unmarshal(body, &envelope))
				require.NotEqual(t, 200, envelope.Code, "unauthorized %s", path)
			}
		}
	}
	masterLog := requireReadFile(t, filepath.Join(artifacts, "master.log"))
	for _, credential := range []string{token, otherUser, otherTenant, invalidToken, restricted.GetToken()} {
		require.False(t, bytes.Contains(masterLog, []byte(credential)), "authentication logs contain a credential")
	}
	t.Log("permissions: other user, other tenant, missing/invalid/restricted token rejected; logs redacted")

	openShell := func(i int) (*websocket.Conn, <-chan string, <-chan struct{}, int) {
		t.Helper()
		header := http.Header{"Authorization": []string{"Bearer " + token}}
		dialer := websocket.Dialer{HandshakeTimeout: 5 * time.Second}
		conn, _, err := dialer.Dial(strings.Replace(managementURL(i, "pty"), "http:", "ws:", 1), header)
		require.NoError(t, err, "shell agent-%d", i)
		frames, done := make(chan string, 64), make(chan struct{})
		go func() {
			defer close(done)
			defer close(frames)
			for {
				_, frame, err := conn.ReadMessage()
				if err != nil {
					return
				}
				select {
				case frames <- string(frame):
				default:
					return
				}
			}
		}()
		t.Cleanup(func() { conn.Close(); <-done })
		require.NoError(t, conn.SetWriteDeadline(time.Now().Add(5*time.Second)))
		// 宿主可能默认选择 fish；验收命令显式进入 POSIX shell，避免读取宿主个人配置。
		require.NoError(t, conn.WriteJSON(map[string]string{"data": "exec /bin/sh -c 'printf \"<POSIX_%s>\\n\" READY; exec /bin/sh -i'\n"}))
		managementReadUntil(t, frames, "<POSIX_READY>")
		require.NoError(t, conn.WriteJSON(map[string]any{"height": 32, "width": 100}))
		require.NoError(t, conn.WriteJSON(map[string]string{"data": "stty -echo; printf '\\n<ENV:%s>\\n<PID:%s>\\n' \"$FRPP_MANAGEMENT_MARKER\" \"$$\"; stty size\n"}))
		output := managementReadUntil(t, frames, "32 100")
		require.Contains(t, output, fmt.Sprintf("<ENV:agent-%d>", i))
		require.NotContains(t, output, fmt.Sprintf("<ENV:agent-%d>", 1-i))
		pidMatch := regexp.MustCompile(`<PID:(\d+)>`).FindStringSubmatch(output)
		require.Len(t, pidMatch, 2)
		pid, err := strconv.Atoi(pidMatch[1])
		require.NoError(t, err)
		return conn, frames, done, pid
	}
	waitPID := func(pid int) {
		require.Eventually(t, func() bool { return errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) }, 5*time.Second, 50*time.Millisecond, "PTY pid=%d released", pid)
	}
	for i := range agents {
		first, firstFrames, _, firstPID := openShell(i)
		second, secondFrames, _, secondPID := openShell(i)
		require.NotEqual(t, firstPID, secondPID)
		require.NoError(t, first.WriteJSON(map[string]string{"data": "printf '<first-%s>\\n' one\n"}))
		require.Contains(t, managementReadUntil(t, firstFrames, "<first-one>"), "<first-one>")
		require.NoError(t, second.WriteJSON(map[string]string{"data": "printf '<second-%s>\\n' two\n"}))
		require.NotContains(t, managementReadUntil(t, secondFrames, "<second-two>"), "<first-one>")
		first.Close()
		second.Close()
		waitPID(firstPID)
		waitPID(secondPID)
	}
	t.Log("shell: both transports, process markers, resize, concurrent PTYs and process cleanup passed")

	target, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { target.Close() })
	accepted := make(chan chan struct{}, 64)
	go func() {
		for {
			conn, err := target.Accept()
			if err != nil {
				return
			}
			released := make(chan struct{})
			accepted <- released
			go func() {
				defer close(released)
				defer conn.Close()
				conn.SetDeadline(time.Now().Add(45 * time.Second))
				body, err := io.ReadAll(conn)
				if err == nil {
					conn.Write(append([]byte("reply:"), body...))
				}
			}()
		}
	}()
	payload := []byte{'a', 0, 0xff, 'b'}
	checkDial := func(i int) {
		t.Helper()
		for _, listenMode := range []bool{false, true} {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			t.Cleanup(cancel)
			args := []string{"dial", agents[i].GetAgent().GetAgentId(), "--api", apiURL, "--target", target.Addr().String()}
			listenAddr := fmt.Sprintf("127.0.0.1:%d", wireGuardTestPort(t))
			if listenMode {
				args = append(args, "--listen", listenAddr)
			}
			command := exec.CommandContext(ctx, binary, args...)
			command.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + os.Getenv("HOME"), "FRPP_TOKEN=" + token}
			var stdout, stderr bytes.Buffer
			command.Stdout, command.Stderr = &stdout, &stderr
			if !listenMode {
				command.Stdin = bytes.NewReader(payload)
			}
			require.NoError(t, command.Start())
			t.Cleanup(func() {
				if command.ProcessState == nil {
					cancel()
					_ = command.Wait()
				}
			})
			if listenMode {
				var conn net.Conn
				require.Eventually(t, func() bool { conn, err = net.DialTimeout("tcp", listenAddr, 100*time.Millisecond); return err == nil }, 5*time.Second, 50*time.Millisecond, "CLI listen agent-%d", i)
				require.NoError(t, conn.SetDeadline(time.Now().Add(5*time.Second)))
				_, err = conn.Write(payload)
				require.NoError(t, err)
				require.NoError(t, conn.(*net.TCPConn).CloseWrite())
				response, err := io.ReadAll(conn)
				conn.Close()
				require.NoError(t, err)
				require.Equal(t, append([]byte("reply:"), payload...), response)
				require.NoError(t, command.Process.Signal(syscall.SIGTERM))
			}
			err = command.Wait()
			cancel()
			if listenMode {
				require.Equal(t, syscall.SIGTERM, command.ProcessState.Sys().(syscall.WaitStatus).Signal(), "CLI listener terminated")
			} else {
				require.NoError(t, err, "CLI agent-%d stdio", i)
			}
			if listenMode {
				require.Empty(t, stdout.Bytes())
			} else {
				require.Equal(t, append([]byte("reply:"), payload...), stdout.Bytes())
			}
			require.False(t, strings.Contains(stderr.String(), token), "CLI stderr exposes token")
			select {
			case released := <-accepted:
				select {
				case <-released:
				case <-time.After(time.Second):
					t.Fatal("CLI target was not released")
				}
			case <-time.After(time.Second):
				t.Fatal("CLI target was not reached")
			}
		}
	}
	for i := range agents {
		checkDial(i)
	}
	t.Log("dial: real CLI stdio/listen, binary payload, half-close and target release passed")

	type logStream struct {
		conn  *websocket.Conn
		lines <-chan string
		done  <-chan struct{}
	}
	openLog := func(i int, pkgs string) logStream {
		t.Helper()
		header := http.Header{"Authorization": []string{"Bearer " + token}}
		dialer := websocket.Dialer{HandshakeTimeout: 5 * time.Second}
		logURL := strings.Replace(managementURL(i, "log?pkgs="+url.QueryEscape(pkgs)), "http:", "ws:", 1)
		conn, _, err := dialer.Dial(logURL, header)
		require.NoError(t, err, "logs agent-%d", i)
		t.Cleanup(func() { conn.Close() })

		require.NoError(t, conn.SetReadDeadline(time.Now().Add(15*time.Second)))
		var history logger.LogFrame
		require.NoError(t, conn.ReadJSON(&history), "log history agent-%d", i)
		require.Equal(t, "history", history.Type, "first log frame agent-%d", i)
		require.NoError(t, conn.SetReadDeadline(time.Time{}))

		lines, done := make(chan string, 4096), make(chan struct{})
		go func() {
			defer close(done)
			defer close(lines)
			for {
				var frame logger.LogFrame
				if err := conn.ReadJSON(&frame); err != nil {
					return
				}
				if frame.Type != "log" {
					t.Errorf("unexpected log frame type %q from agent-%d", frame.Type, i)
					return
				}
				for _, entry := range frame.Entries {
					select {
					case lines <- entry.Raw:
					default:
						t.Errorf("log buffer full for agent-%d", i)
						return
					}
				}
			}
		}()
		t.Cleanup(func() { conn.Close(); <-done })
		return logStream{conn, lines, done}
	}
	logs := [2]logStream{openLog(0, "frp"), openLog(1, "frp")}
	frpEcho, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { frpEcho.Close() })
	go func() {
		for {
			conn, err := frpEcho.Accept()
			if err != nil {
				return
			}
			go func() { defer conn.Close(); conn.SetDeadline(time.Now().Add(5 * time.Second)); io.Copy(conn, conn) }()
		}
	}()
	remotePorts := [2]int{wireGuardTestPort(t), wireGuardTestPort(t)}
	clients := [2]*pb.CreateFRPClientResponse{{}, {}}
	servers := [2]*pb.CreateFRPServerResponse{{}, {}}
	clientConfigs := [2]string{}
	for i := range agents {
		frpBind := wireGuardTestPort(t)
		api("/api/v2/frp/server/create", &pb.CreateFRPServerRequest{ConnectUrls: []string{"tcp://entry.test:7000"}, Name: fmt.Sprintf("management-frps-%d", i), AgentId: proto.String(agents[i].GetAgent().GetAgentId()), ConfigMode: pb.FRPConfigMode_FRP_CONFIG_MODE_RAW,
			ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING,
			RawConfig: []byte(fmt.Sprintf(`{"bindAddr":"127.0.0.1","bindPort":%d}`, frpBind))}, servers[i])
		config := fmt.Sprintf(`{"serverAddr":"127.0.0.1","serverPort":%d,"loginFailExit":false,"proxies":[{"name":"management-marker-%d","type":"tcp","localIP":"127.0.0.1","localPort":%d,"remotePort":%d}]}`, frpBind, i, frpEcho.Addr().(*net.TCPAddr).Port, remotePorts[i])
		clientConfigs[i] = config
		api("/api/v2/frp/client/create", &pb.CreateFRPClientRequest{Name: fmt.Sprintf("management-client-%d", i), AgentId: proto.String(agents[i].GetAgent().GetAgentId()), ConfigMode: pb.FRPConfigMode_FRP_CONFIG_MODE_RAW,
			ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING,
			RawConfig: []byte(config)}, clients[i])
		require.NotContains(t, managementReadUntil(t, logs[i].lines, fmt.Sprintf("[management-marker-%d]", i)), fmt.Sprintf("management-marker-%d", 1-i))
	}
	checkLog := func(i int, phase string) {
		t.Helper()
		marker := fmt.Sprintf("management-marker-%d-%s", i, phase)
		config := strings.ReplaceAll(clientConfigs[i], fmt.Sprintf("management-marker-%d", i), marker)
		response := &pb.UpdateFRPClientResponse{}
		api("/api/v2/frp/client/update", &pb.UpdateFRPClientRequest{FrpClientId: clients[i].GetClient().GetFrpClientId(), ExpectedVersion: clients[i].GetClient().GetVersion(), RawConfig: []byte(config)}, response)
		clients[i].Client = response.GetClient()
		managementReadUntil(t, logs[i].lines, marker)
	}
	excluded := openLog(0, "missing-package")
	checkLog(0, "parallel-log")
	select {
	case line, ok := <-excluded.lines:
		require.True(t, ok, "filtered log stream closed")
		t.Fatalf("excluded package emitted a line (%d bytes)", len(line))
	case <-time.After(500 * time.Millisecond):
	}
	excluded.conn.Close()
	<-excluded.done
	checkLog(0, "after-filtered-log-close")
	logs[0].conn.Close()
	<-logs[0].done
	logs[0] = openLog(0, "frp")
	t.Log("logs: actual FRP output, concurrent filtering and resubscription passed")

	// 生命周期场景在所有三种管理流打开时进行；独立业务流量持续检查。
	wgTraffic := managementWireGuardTraffic(t, api, agents[1].GetAgent().GetAgentId())
	frpTraffic := func(i int) error {
		conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", remotePorts[i]), time.Second)
		if err != nil {
			return err
		}
		defer conn.Close()
		conn.SetDeadline(time.Now().Add(2 * time.Second))
		if _, err = conn.Write(payload); err != nil {
			return err
		}
		response := make([]byte, len(payload))
		_, err = io.ReadFull(conn, response)
		if err == nil && !bytes.Equal(response, payload) {
			err = fmt.Errorf("FRP payload mismatch")
		}
		return err
	}
	require.Eventually(t, func() bool { return frpTraffic(1) == nil }, 10*time.Second, 100*time.Millisecond, "FRP traffic ready")
	require.Eventually(t, func() bool { return wgTraffic() == nil }, 300*time.Second, time.Second, "WireGuard traffic ready")
	trafficQuery := &pb.GetFRPTrafficRequest{FrpServerId: servers[1].GetServer().GetFrpServerId(), ProxyName: "management-marker-1"}
	for _, denied := range []string{otherUser, otherTenant} {
		code, err := sendFreshRequest(router, denied, "/api/v2/frp/traffic/history", trafficQuery, &pb.GetFRPTrafficResponse{})
		require.NoError(t, err)
		require.NotEqual(t, 200, code)
	}
	var initialTraffic int64
	require.Eventually(t, func() bool {
		response := &pb.GetFRPTrafficResponse{}
		code, err := sendFreshRequest(router, token, "/api/v2/frp/traffic/history", trafficQuery, response)
		if err != nil || code != 200 || len(response.GetSamples()) == 0 {
			return false
		}
		initialTraffic = response.Samples[0].GetTrafficIn()
		return initialTraffic >= int64(len(payload)) && response.Samples[0].GetTrafficOut() >= int64(len(payload))
	}, 30*time.Second, 100*time.Millisecond, "real FRP traffic persisted and queried through v2")
	t.Logf("FRP traffic history: actual forwarded bytes recorded, owner/tenant checks passed")
	monitorCtx, stopMonitor := context.WithCancel(context.Background())
	monitorDone, monitorErrors := make(chan struct{}), make(chan error, 1)
	go func() {
		defer close(monitorDone)
		for {
			if err := frpTraffic(1); err != nil {
				monitorErrors <- fmt.Errorf("FRP: %w", err)
				return
			}
			if err := wgTraffic(); err != nil {
				monitorErrors <- fmt.Errorf("WireGuard: %w", err)
				return
			}
			select {
			case <-monitorCtx.Done():
				return
			case <-time.After(200 * time.Millisecond):
			}
		}
	}()
	t.Cleanup(func() { stopMonitor(); <-monitorDone })
	header := http.Header{"Authorization": []string{"Bearer " + token}}
	openDial := func(i int) (*websocket.Conn, <-chan struct{}) {
		t.Helper()
		path := fmt.Sprintf("tunnel/dial?host=127.0.0.1&port=%d", target.Addr().(*net.TCPAddr).Port)
		dialer := websocket.Dialer{HandshakeTimeout: 5 * time.Second}
		conn, _, err := dialer.Dial(strings.Replace(managementURL(i, path), "http:", "ws:", 1), header)
		require.NoError(t, err, "dial agent-%d", i)
		t.Cleanup(func() { conn.Close() })
		select {
		case released := <-accepted:
			return conn, released
		case <-time.After(time.Second):
			t.Fatal("lifecycle dial target not reached")
			return nil, nil
		}
	}
	waitDone := func(done <-chan struct{}, label string) {
		t.Helper()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatalf("%s did not end", label)
		}
	}
	for _, phase := range []string{"long-running", "stopped", "agent-restart", "duplicate-agent", "master-restart"} {
		shell, frames, shellDone, pid := openShell(0)
		dial, targetReleased := openDial(0)
		dial.SetWriteDeadline(time.Now().Add(5 * time.Second))
		require.NoError(t, dial.WriteMessage(websocket.BinaryMessage, payload))
		switch phase {
		case "long-running":
			// 等待连接超过 30 秒，reader 持续处理服务端心跳。
			time.Sleep(32 * time.Second)
			shell.SetWriteDeadline(time.Now().Add(5 * time.Second))
			command := fmt.Sprintf("printf '<management-%%s>\\n' %s\n", phase)
			require.NoError(t, shell.WriteJSON(map[string]string{"data": command}))
			managementReadUntil(t, frames, "<management-"+phase+">")
			dial.SetWriteDeadline(time.Now().Add(5 * time.Second))
			require.NoError(t, dial.WriteMessage(websocket.TextMessage, []byte(defs.TunnelWebSocketCloseWriteControl)))
			dial.SetReadDeadline(time.Now().Add(5 * time.Second))
			_, response, err := dial.ReadMessage()
			require.NoError(t, err)
			require.Equal(t, append([]byte("reply:"), payload...), response)
			shell.Close()
			dial.Close()
			waitPID(pid)
		case "duplicate-agent":
			// 1. 启动同 ID 的第二个 Agent，等 Master 发布新会话。
			getAgent := &pb.GetAgentRequest{AgentId: agents[0].GetAgent().GetAgentId()}
			previous := &pb.GetAgentResponse{}
			api("/api/v2/agent/get", getAgent, previous)
			previousSession := previous.GetAgent().GetConnection().GetSessionId()
			require.NotEmpty(t, previousSession)
			duplicateEnv := append([]string{}, agentEnvs[0]...)
			duplicateEnv = append(duplicateEnv,
				"DB_DSN="+filepath.Join(artifacts, "duplicate-agent.db"),
				"AGENT_WORKER_WORKERD_WORK_DIR="+filepath.Join(artifacts, "duplicate-agent", "worker"),
			)
			stopDuplicate := launch("duplicate-agent", "agent", duplicateEnv)
			var replacementSession string
			require.Eventually(t, func() bool {
				response := &pb.GetAgentResponse{}
				code, err := sendFreshRequest(router, token, "/api/v2/agent/get", getAgent, response)
				replacementSession = response.GetAgent().GetConnection().GetSessionId()
				return err == nil && code == 200 && replacementSession != "" && replacementSession != previousSession
			}, 10*time.Second, 100*time.Millisecond, "duplicate Agent replaces the active session")

			// 2. 停止旧进程，核对旧请求结束、新会话仍可建立隧道。
			stops[0]()
			stops[0] = stopDuplicate
			waitDone(shellDone, "replaced shell")
			waitPID(pid)
			waitDone(logs[0].done, "replaced logs")
			dial.SetReadDeadline(time.Now().Add(5 * time.Second))
			_, _, err := dial.ReadMessage()
			requireManagementStreamClosed(t, err)
			waitDone(targetReleased, "replaced dial target")
			current := &pb.GetAgentResponse{}
			api("/api/v2/agent/get", getAgent, current)
			require.Equal(t, replacementSession, current.GetAgent().GetConnection().GetSessionId())
			logs[0] = openLog(0, "frp")
			checkDial(0)
		case "stopped":
			paused := &pb.StopAgentResponse{}
			api("/api/v2/agent/stop", &pb.StopAgentRequest{AgentId: agents[0].GetAgent().GetAgentId(), ExpectedVersion: 1}, paused)
			require.Eventually(t, func() bool { return frpTraffic(0) != nil }, 10*time.Second, 100*time.Millisecond, "Agent stopped workload")
			checkDial(0)
			logs[0].conn.Close()
			waitDone(logs[0].done, "logs closed")
			logs[0] = openLog(0, "all")
			stoppedShell, _, _, stoppedPID := openShell(0)
			stoppedShell.Close()
			waitPID(stoppedPID)
			managementReadUntil(t, logs[0].lines, "close pty")
			require.Error(t, frpTraffic(0), "management must not resume FRP")
			api("/api/v2/agent/start", &pb.StartAgentRequest{AgentId: agents[0].GetAgent().GetAgentId(), ExpectedVersion: paused.GetAgent().GetVersion()}, &pb.StartAgentResponse{})
			require.Eventually(t, func() bool { return frpTraffic(0) == nil }, 15*time.Second, 100*time.Millisecond, "workload resumed")
			shell.Close()
			dial.Close()
			waitPID(pid)
		case "agent-restart":
			stops[0]()
			stops[0] = launch("agent-0", "agent", agentEnvs[0])
			waitDone(shellDone, "old shell")
			waitPID(pid)
			waitDone(logs[0].done, "old logs")
			waitAgent(0)
			logs[0] = openLog(0, "frp")
			newShell, _, _, newPID := openShell(0)
			newShell.Close()
			waitPID(newPID)
			dial.SetReadDeadline(time.Now().Add(5 * time.Second))
			_, _, err := dial.ReadMessage()
			requireManagementStreamClosed(t, err)
			waitDone(targetReleased, "old dial target")
			checkDial(0)
		case "master-restart":
			stopMaster()
			waitDone(shellDone, "master-ended shell")
			waitPID(pid)
			waitDone(logs[0].done, "master-ended logs")
			stopMaster = launch("master", "master", masterEnv)
			waitMaster()
			for i := range agents {
				waitAgent(i)
			}
			logs[0] = openLog(0, "frp")
			newShell, _, _, newPID := openShell(0)
			newShell.Close()
			waitPID(newPID)
			dial.SetReadDeadline(time.Now().Add(5 * time.Second))
			_, _, err := dial.ReadMessage()
			requireManagementStreamClosed(t, err)
			waitDone(targetReleased, "master-ended dial target")
			checkDial(0)
		}
		waitDone(targetReleased, "lifecycle target released")
		checkLog(0, phase)
		t.Logf("lifecycle %s passed while Agent 1 FRP/WireGuard traffic continued", phase)
	}
	stopMonitor()
	<-monitorDone
	select {
	case err := <-monitorErrors:
		require.NoError(t, err, "sibling traffic interrupted")
	default:
	}
	stops[0]()
	require.Eventually(t, func() bool {
		response := &pb.GetAgentResponse{}
		code, err := sendFreshRequest(router, token, "/api/v2/agent/get", &pb.GetAgentRequest{AgentId: agents[0].GetAgent().GetAgentId()}, response)
		return err == nil && code == 200 && !response.GetAgent().GetConnection().GetOnline()
	}, 5*time.Second, 50*time.Millisecond)
	for path, command := range map[string]proto.Message{
		"/api/v2/agent/upgrade":         &pb.UpgradeAgentRequest{AgentIds: []string{agents[0].GetAgent().GetAgentId()}},
		"/api/v2/agent/install_workerd": &pb.InstallAgentWorkerdRequest{AgentId: agents[0].GetAgent().GetAgentId()},
		"/api/v2/agent/status":          &pb.GetAgentRequest{AgentId: agents[0].GetAgent().GetAgentId()},
	} {
		code, err := sendFreshRequest(router, token, path, command, &pb.CommonResponse{})
		require.NoError(t, err)
		require.NotEqual(t, 200, code, "offline operation %s", path)
	}
	disabledEnv := append(append([]string{}, agentEnvs[0]...), "AGENT_FEATURES_ENABLE_REMOTE_SHELL=false", "AGENT_FEATURES_ENABLE_REMOTE_DIAL=false", "AGENT_FEATURES_ENABLE_FUNCTIONS=false")
	stops[0] = launch("agent-0", "agent", disabledEnv)
	waitAgent(0)
	code, err := sendFreshRequest(router, token, "/api/v2/agent/install_workerd", &pb.InstallAgentWorkerdRequest{AgentId: agents[0].GetAgent().GetAgentId()}, &pb.CommonResponse{})
	require.NoError(t, err)
	require.NotEqual(t, 200, code, "disabled function installation")
	dialer := websocket.Dialer{HandshakeTimeout: 5 * time.Second}
	shell, _, err := dialer.Dial(strings.Replace(managementURL(0, "pty"), "http:", "ws:", 1), header)
	require.NoError(t, err)
	shell.SetReadDeadline(time.Now().Add(5 * time.Second))
	_, _, err = shell.ReadMessage()
	shell.Close()
	requireManagementStreamClosed(t, err)
	resp := request(0, fmt.Sprintf("tunnel/dial?host=127.0.0.1&port=%d", target.Addr().(*net.TCPAddr).Port), token)
	require.Equal(t, http.StatusBadGateway, resp.StatusCode)
	resp.Body.Close()
	trafficAfterRestart := &pb.GetFRPTrafficResponse{}
	api("/api/v2/frp/traffic/history", trafficQuery, trafficAfterRestart)
	require.NotEmpty(t, trafficAfterRestart.GetSamples())
	require.GreaterOrEqual(t, trafficAfterRestart.Samples[0].GetTrafficIn(), initialTraffic)
	for _, stop := range stops {
		stop()
	}
	stopMaster()
	for _, name := range []string{"master", "agent-0", "agent-1"} {
		content := requireReadFile(t, filepath.Join(artifacts, name+".log"))
		for i, credential := range []string{token, otherUser, otherTenant, agents[0].GetSecret(), agents[1].GetSecret()} {
			require.False(t, bytes.Contains(content, []byte(credential)), "%s contains credential %d", name, i)
		}
	}
	t.Log("management acceptance: flags rejected, all CLI processes stopped, credentials absent from logs")
}

func managementReadUntil(t *testing.T, frames <-chan string, marker string) string {
	t.Helper()
	var output strings.Builder
	deadline := time.NewTimer(15 * time.Second)
	defer deadline.Stop()
	for {
		select {
		case frame, ok := <-frames:
			require.True(t, ok, "stream ended before %q", marker)
			output.WriteString(frame)
			if strings.Contains(output.String(), marker) {
				return output.String()
			}
		case <-deadline.C:
			t.Fatalf("stream did not produce %q (%d bytes received)", marker, output.Len())
			return ""
		}
	}
}

func managementWireGuardTraffic(t *testing.T, api func(string, proto.Message, proto.Message), agentID string) func() error {
	t.Helper()
	api("/api/v2/wg/network/create", &pb.CreateNetworkRequest{Network: &pb.Network{Name: "management-isolation", Cidr: "10.245.0.0/24"}}, &pb.CreateNetworkResponse{})
	listed := &pb.ListNetworksResponse{}
	api("/api/v2/wg/network/list", &pb.ListNetworksRequest{Page: proto.Int32(1), PageSize: proto.Int32(100)}, listed)
	var networkID uint32
	for _, network := range listed.GetNetworks() {
		if network.GetName() == "management-isolation" {
			networkID = network.GetId()
		}
	}
	require.NotZero(t, networkID)
	managed := [2]*pb.WireGuardConfig{}
	for i := range managed {
		port := uint32(wireGuardTestPort(t))
		response := &pb.CreateWireGuardResponse{}
		api("/api/v2/wg/create", &pb.CreateWireGuardRequest{WireguardConfig: &pb.WireGuardConfig{
			AgentId: agentID, InterfaceName: fmt.Sprintf("management-wg-%d", i), DisplayName: fmt.Sprintf("management-wg-%d", i), NetworkId: networkID, ListenPort: port, WsListenPort: port, UseGvisorNet: true,
			AdvertisedEndpoints: []*pb.Endpoint{{Host: "127.0.0.1", Port: port, Type: "udp"}}}}, response)
		got := &pb.GetWireGuardResponse{}
		api("/api/v2/wg/get", &pb.GetWireGuardRequest{Id: proto.Uint32(response.GetWireguardConfig().GetId())}, got)
		managed[i] = got.GetWireguardConfig()
	}
	api("/api/v2/wg/link/create", &pb.CreateWireGuardLinkRequest{WireguardLink: &pb.WireGuardLink{
		FromWireguardId: managed[0].GetId(), ToWireguardId: managed[1].GetId(), Active: true,
		ToEndpoint: managed[1].GetAdvertisedEndpoints()[0], UpBandwidthMbps: 100, DownBandwidthMbps: 100, LatencyMs: 1,
		DialMode: pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_ACTIVE}}, &pb.CreateWireGuardLinkResponse{})
	stacks := [2]*netstack.Net{}
	addresses := [2]netip.Addr{}
	for i := range managed {
		created := &pb.CreateWireGuardResponse{}
		api("/api/v2/wg/create", &pb.CreateWireGuardRequest{WireguardConfig: &pb.WireGuardConfig{
			MemberKind: defs.WGMemberExternal, DisplayName: fmt.Sprintf("management-external-%d", i), NetworkId: networkID, AccessPointWgId: managed[i].GetId()}}, created)
		exported := &pb.GetExternalDeviceConfResponse{}
		api("/api/v2/wg/external_device_conf", &pb.GetExternalDeviceConfRequest{WireguardId: proto.Uint32(created.GetWireguardConfig().GetId())}, exported)
		values := map[string]string{}
		for _, line := range strings.Split(exported.GetConf(), "\n") {
			if key, value, ok := strings.Cut(line, "="); ok {
				values[strings.TrimSpace(key)] = strings.TrimSpace(value)
			}
		}
		stacks[i], addresses[i] = wireGuardExternalTestDevice(t, values)
	}
	echo, err := stacks[1].ListenTCPAddrPort(netip.AddrPortFrom(addresses[1], 8080))
	require.NoError(t, err)
	t.Cleanup(func() { echo.Close() })
	go func() {
		for {
			conn, err := echo.Accept()
			if err != nil {
				return
			}
			go func() { defer conn.Close(); conn.SetDeadline(time.Now().Add(5 * time.Second)); io.Copy(conn, conn) }()
		}
	}()
	return func() error { return wireGuardTestEcho(stacks[0], addresses[1], "management-isolation-payload") }
}

func requireManagementStreamClosed(t *testing.T, err error) {
	t.Helper()
	require.Error(t, err, "stream must close")
	var netErr net.Error
	if errors.As(err, &netErr) {
		require.False(t, netErr.Timeout(), "read timeout is not evidence of stream closure")
	}
}
