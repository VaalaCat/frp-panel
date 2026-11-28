package shared

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"time"

	bizagent "github.com/VaalaCat/frp-panel/biz/agent"
	bizmaster "github.com/VaalaCat/frp-panel/biz/master"
	"github.com/VaalaCat/frp-panel/biz/master/shell"
	"github.com/VaalaCat/frp-panel/biz/master/tunnel"
	masterwg "github.com/VaalaCat/frp-panel/biz/master/wg"
	"github.com/VaalaCat/frp-panel/conf"
	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/agentrpc"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/frpc"
	"github.com/VaalaCat/frp-panel/services/frps"
	"github.com/VaalaCat/frp-panel/services/rpc"
	"github.com/VaalaCat/frp-panel/services/wg"
	"github.com/VaalaCat/frp-panel/services/workerd"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"go.uber.org/fx"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

type structuredConfigMasterClient struct{ client pb.MasterClient }

func (c *structuredConfigMasterClient) Call() pb.MasterClient { return c.client }

func TestStructuredConfigAgentEndToEnd(t *testing.T) {
	oldUpstream, oldConnections := startStructuredConfigUpstream(t, "old")
	newUpstream, newConnections := startStructuredConfigUpstream(t, "new")
	frpsPort := structuredConfigUnusedPort(t)
	proxyPort := structuredConfigUnusedPort(t)
	dsn := filepath.Join(t.TempDir(), "data.db") + "?_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)"

	master := newFreshInstallMaster(t, dsn)
	token, resources := createStructuredConfigResources(t, master, frpsPort, proxyPort, oldUpstream)
	address, stopMaster := startStructuredConfigMaster(t, master)

	conn, err := grpc.NewClient(address, grpc.WithTransportCredentials(insecure.NewCredentials()))
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	stopAgent := startStructuredConfigAgent(
		t,
		pb.NewMasterClient(conn),
		resources.agentID,
		resources.agentSecret,
	)

	requireStructuredConfigRuntime(t, master, token, resources.frpClientID, resources.frpServerID, 2)
	payload := []byte{'f', 'r', 'p', 0x00, 'p', 'a', 'n', 'e', 'l', 0xff}
	requireStructuredConfigForward(t, proxyPort, payload)
	require.Equal(t, "old", <-oldConnections)
	drainStructuredConfigConnections(oldConnections)

	updated := &pb.UpdateFRPClientProxyResponse{}
	require.Equal(t, 200, freshRequest(t, master.router, token, "/api/v2/frp/client/proxy/update", &pb.UpdateFRPClientProxyRequest{
		FrpClientId:      resources.frpClientID,
		FrpClientProxyId: resources.frpClientProxyID,
		ExpectedVersion:  2,
		TypedConfigJson:  structuredConfigProxyJSON("proxy", newUpstream, proxyPort),
	}, updated))
	require.EqualValues(t, 3, updated.GetVersion())
	requireStructuredConfigRuntime(t, master, token, resources.frpClientID, resources.frpServerID, 3)
	requireStructuredConfigForward(t, proxyPort, payload)
	require.Equal(t, "new", <-newConnections)
	select {
	case tag := <-oldConnections:
		t.Fatalf("updated proxy reached %s upstream", tag)
	case <-time.After(100 * time.Millisecond):
	}

	persistent := requireStructuredConfigConnection(t, proxyPort, payload)
	require.Equal(t, "new", <-newConnections)
	stopMaster()
	require.NoError(t, structuredConfigEcho(persistent, append(bytes.Clone(payload), 0x01)))
	require.NoError(t, persistent.Close())
	require.NoError(t, master.Close())

	master = newFreshInstallMaster(t, dsn)
	token = freshLogin(t, master, "admin", "password")
	restartedListener, err := net.Listen("tcp", address)
	require.NoError(t, err)
	stopMaster = serveStructuredConfigMaster(t, master, restartedListener)
	requireStructuredConfigRuntime(t, master, token, resources.frpClientID, resources.frpServerID, 3)
	requireStructuredConfigForward(t, proxyPort, payload)
	require.Equal(t, "new", <-newConnections)

	stopAgent()
	stopMaster()
}

func startStructuredConfigAgent(
	t *testing.T,
	masterClient pb.MasterClient,
	agentID string,
	agentSecret string,
) func() {
	t.Helper()
	agentApp := app.NewApp()
	cfg := conf.Config{}
	cfg.Agent.ID, cfg.Agent.Secret = agentID, agentSecret
	agentApp.SetConfig(cfg)
	agentApp.SetMasterCli(&structuredConfigMasterClient{client: masterClient})
	agentApp.SetFRPClientManager(frpc.NewFRPClientManager())
	agentApp.SetFRPServerManager(frps.NewFRPServerManager())
	agentApp.SetWorkersManager(workerd.NewWorkersManager())
	agentApp.SetWireGuardManager(wg.NewWireGuardManager(agentApp))
	controller := bizagent.NewAgentController(agentApp)
	agentApp.SetAgentController(controller)
	handler := agentrpc.NewAgentRPCHandler(agentApp, cfg.Agent.ID, cfg.Agent.Secret, bizagent.HandleMasterMessage)
	agentApp.SetAgentRPCHandler(handler)
	agentCtx, cancelAgent := context.WithCancel(context.Background())
	var agentWorkers sync.WaitGroup
	agentWorkers.Add(2)
	go func() { defer agentWorkers.Done(); handler.Run() }()
	go func() { defer agentWorkers.Done(); controller.Run(agentCtx) }()
	stopAgent := sync.OnceFunc(func() {
		cancelAgent()
		handler.Stop()
		agentWorkers.Wait()
		agentApp.GetFRPClientManager().DeleteAll()
		agentApp.GetFRPServerManager().DeleteAll()
		agentApp.GetWorkersManager().DeleteAllWorkers(app.NewContext(context.Background(), agentApp))
	})
	t.Cleanup(stopAgent)
	return stopAgent
}

type structuredConfigResources struct {
	agentID          string
	agentSecret      string
	frpClientID      string
	frpServerID      string
	frpClientProxyID string
}

func createStructuredConfigResources(
	t *testing.T,
	master *freshInstallMaster,
	frpsPort int,
	proxyPort int,
	upstream net.Listener,
) (string, structuredConfigResources) {
	t.Helper()
	registered := &pb.RegisterResponse{}
	require.Equal(t, 200, freshRequest(t, master.router, "", "/api/v2/auth/register", &pb.RegisterRequest{
		Username: proto.String("admin"), Password: proto.String("password"), Email: proto.String("admin@example.com"),
	}, registered))
	token := freshLogin(t, master, "admin", "password")
	agent := &pb.CreateAgentResponse{}
	require.Equal(t, 200, freshRequest(t, master.router, token, "/api/v2/agent/create", &pb.CreateAgentRequest{Name: "home"}, agent))

	server := &pb.CreateFRPServerResponse{}
	require.Equal(t, 200, freshRequest(t, master.router, token, "/api/v2/frp/server/create", &pb.CreateFRPServerRequest{ConnectUrls: []string{"tcp://entry.test:7000"},
		Name:             "structured-server",
		AgentId:          proto.String(agent.GetAgent().GetAgentId()),
		ConfigMode:       pb.FRPConfigMode_FRP_CONFIG_MODE_STRUCTURED,
		ConfigFormat:     pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON,
		DesiredState:     pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING,
		ServerConfigJson: []byte(fmt.Sprintf(`{"bindAddr":"127.0.0.1","bindPort":%d,"proxyBindAddr":"127.0.0.1"}`, frpsPort)),
	}, server))
	client := &pb.CreateFRPClientResponse{}
	require.Equal(t, 200, freshRequest(t, master.router, token, "/api/v2/frp/client/create", &pb.CreateFRPClientRequest{
		Name:             "structured-client",
		AgentId:          proto.String(agent.GetAgent().GetAgentId()),
		ConfigMode:       pb.FRPConfigMode_FRP_CONFIG_MODE_STRUCTURED,
		ConfigFormat:     pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON,
		DesiredState:     pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING,
		CommonConfigJson: []byte(fmt.Sprintf(`{"serverAddr":"127.0.0.1","serverPort":%d,"loginFailExit":false}`, frpsPort)),
	}, client))
	proxy := &pb.CreateFRPClientProxyResponse{}
	require.Equal(t, 200, freshRequest(t, master.router, token, "/api/v2/frp/client/proxy/create", &pb.CreateFRPClientProxyRequest{
		FrpClientId:     client.GetClient().GetFrpClientId(),
		ExpectedVersion: 1,
		TypedConfigJson: structuredConfigProxyJSON("proxy", upstream, proxyPort),
	}, proxy))
	return token, structuredConfigResources{
		agentID:          agent.GetAgent().GetAgentId(),
		agentSecret:      agent.GetSecret(),
		frpClientID:      client.GetClient().GetFrpClientId(),
		frpServerID:      server.GetServer().GetFrpServerId(),
		frpClientProxyID: proxy.GetProxy().GetFrpClientProxyId(),
	}
}

func structuredConfigProxyJSON(name string, upstream net.Listener, remotePort int) []byte {
	return []byte(fmt.Sprintf(
		`{"name":%q,"type":"tcp","localIP":"127.0.0.1","localPort":%d,"remotePort":%d}`,
		name, upstream.Addr().(*net.TCPAddr).Port, remotePort,
	))
}

func startStructuredConfigMaster(t *testing.T, master *freshInstallMaster) (string, func()) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	return listener.Addr().String(), serveStructuredConfigMaster(t, master, listener)
}

func serveStructuredConfigMaster(t *testing.T, master *freshInstallMaster, listener net.Listener) func() {
	t.Helper()
	service := NewHTTPMasterService(master.instance)
	var worker sync.WaitGroup
	worker.Add(1)
	go func() {
		defer worker.Done()
		_ = service.GetServer().Serve(listener)
	}()
	stop := sync.OnceFunc(func() {
		service.Stop()
		worker.Wait()
	})
	t.Cleanup(stop)
	return stop
}

func requireStructuredConfigRuntime(
	t *testing.T,
	master *freshInstallMaster,
	token string,
	clientID string,
	serverID string,
	clientVersion int64,
) {
	t.Helper()
	require.Eventually(t, func() bool {
		client := &pb.GetFRPClientRuntimeResponse{}
		server := &pb.GetFRPServerRuntimeResponse{}
		clientCode, clientErr := sendFreshRequest(master.router, token, "/api/v2/frp/client/runtime", &pb.GetFRPClientRuntimeRequest{FrpClientId: clientID}, client)
		serverCode, serverErr := sendFreshRequest(master.router, token, "/api/v2/frp/server/runtime", &pb.GetFRPServerRuntimeRequest{FrpServerId: serverID}, server)
		return clientErr == nil && serverErr == nil && clientCode == 200 && serverCode == 200 &&
			client.GetFreshness() == pb.FRPRuntimeFreshness_FRP_RUNTIME_FRESHNESS_FRESH &&
			client.GetRuntime().GetAppliedVersion() == clientVersion && client.GetRuntime().GetRunning() &&
			server.GetFreshness() == pb.FRPRuntimeFreshness_FRP_RUNTIME_FRESHNESS_FRESH &&
			server.GetRuntime().GetAppliedVersion() == 1 && server.GetRuntime().GetRunning()
	}, 15*time.Second, 20*time.Millisecond)
}

func startStructuredConfigUpstream(t *testing.T, tag string) (net.Listener, <-chan string) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	connections := make(chan string, 8)
	var activeMu sync.Mutex
	active := make(map[net.Conn]struct{})
	var workers sync.WaitGroup
	workers.Add(1)
	go func() {
		defer workers.Done()
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			activeMu.Lock()
			active[conn] = struct{}{}
			activeMu.Unlock()
			connections <- tag
			workers.Add(1)
			go func() {
				defer workers.Done()
				defer func() {
					_ = conn.Close()
					activeMu.Lock()
					delete(active, conn)
					activeMu.Unlock()
				}()
				_, _ = io.Copy(conn, conn)
			}()
		}
	}()
	t.Cleanup(func() {
		_ = listener.Close()
		activeMu.Lock()
		for conn := range active {
			_ = conn.Close()
		}
		activeMu.Unlock()
		workers.Wait()
	})
	return listener, connections
}

func drainStructuredConfigConnections(connections <-chan string) {
	for {
		select {
		case <-connections:
		default:
			return
		}
	}
}

func structuredConfigUnusedPort(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	port := listener.Addr().(*net.TCPAddr).Port
	require.NoError(t, listener.Close())
	return port
}

func requireStructuredConfigForward(t *testing.T, port int, payload []byte) {
	t.Helper()
	require.Eventually(t, func() bool {
		conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 300*time.Millisecond)
		if err != nil {
			return false
		}
		defer conn.Close()
		return structuredConfigEcho(conn, payload) == nil
	}, 15*time.Second, 20*time.Millisecond)
}

func requireStructuredConfigConnection(t *testing.T, port int, payload []byte) net.Conn {
	t.Helper()
	var conn net.Conn
	require.Eventually(t, func() bool {
		var err error
		conn, err = net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 300*time.Millisecond)
		if err != nil {
			return false
		}
		if err = structuredConfigEcho(conn, payload); err != nil {
			_ = conn.Close()
			conn = nil
			return false
		}
		return true
	}, 15*time.Second, 20*time.Millisecond)
	return conn
}

func structuredConfigEcho(conn net.Conn, payload []byte) error {
	if err := conn.SetDeadline(time.Now().Add(time.Second)); err != nil {
		return err
	}
	if _, err := conn.Write(payload); err != nil {
		return err
	}
	got := make([]byte, len(payload))
	if _, err := io.ReadFull(conn, got); err != nil {
		return err
	}
	if !bytes.Equal(got, payload) {
		return fmt.Errorf("echo = %x, want %x", got, payload)
	}
	return nil
}

func TestWireGuardAgentHTTPAPI(t *testing.T) {
	master := newFreshInstallMaster(t, filepath.Join(t.TempDir(), "data.db")+"?_pragma=foreign_keys(1)")
	resources := createFreshInstallResources(t, master)
	token := freshLogin(t, master, "admin", "password")
	network := &pb.CreateNetworkResponse{}
	require.Equal(t, 200, freshRequest(t, master.router, token, "/api/v2/wg/network/create", &pb.CreateNetworkRequest{
		Network: &pb.Network{Name: "agent-network", Cidr: "10.240.0.0/24"},
	}, network))
	listedNetworks := &pb.ListNetworksResponse{}
	require.Equal(t, 200, freshRequest(t, master.router, token, "/api/v2/wg/network/list", &pb.ListNetworksRequest{Page: proto.Int32(1), PageSize: proto.Int32(10)}, listedNetworks))
	require.Len(t, listedNetworks.GetNetworks(), 1)
	created := &pb.CreateWireGuardResponse{}
	require.Equal(t, 200, freshRequest(t, master.router, token, "/api/v2/wg/create", &pb.CreateWireGuardRequest{
		WireguardConfig: &pb.WireGuardConfig{AgentId: resources.agentID, InterfaceName: "wg0", NetworkId: listedNetworks.GetNetworks()[0].GetId(), UseGvisorNet: true},
	}, created))
	require.Equal(t, pb.RespCode_RESP_CODE_SUCCESS, created.GetStatus().GetCode())
	require.NotZero(t, created.GetWireguardConfig().GetId())
	got := &pb.GetWireGuardResponse{}
	require.Equal(t, 200, freshRequest(t, master.router, token, "/api/v2/wg/get", &pb.GetWireGuardRequest{Id: proto.Uint32(created.GetWireguardConfig().GetId())}, got))
	require.Equal(t, resources.agentID, got.GetWireguardConfig().GetAgentId())
	listed := &pb.ListWireGuardsResponse{}
	require.Equal(t, 200, freshRequest(t, master.router, token, "/api/v2/wg/list", &pb.ListWireGuardsRequest{Page: proto.Int32(1), PageSize: proto.Int32(10), AgentId: proto.String(resources.agentID)}, listed))
	require.Len(t, listed.GetWireguardConfigs(), 1)
	require.Equal(t, created.GetWireguardConfig().GetId(), listed.GetWireguardConfigs()[0].GetId())
	endpoint := &pb.Endpoint{AgentId: resources.agentID, Host: "127.0.0.1", Port: 51921, Type: "udp"}
	require.Equal(t, 200, freshRequest(t, master.router, token, "/api/v2/wg/endpoint/create", &pb.CreateEndpointRequest{Endpoint: endpoint}, &pb.CreateEndpointResponse{}))
	endpoints := &pb.ListEndpointsResponse{}
	require.Equal(t, 200, freshRequest(t, master.router, token, "/api/v2/wg/endpoint/list", &pb.ListEndpointsRequest{Page: proto.Int32(1), PageSize: proto.Int32(10), AgentId: proto.String(resources.agentID)}, endpoints))
	require.Len(t, endpoints.GetEndpoints(), 1)
	ep := &pb.GetEndpointResponse{}
	require.Equal(t, 200, freshRequest(t, master.router, token, "/api/v2/wg/endpoint/get", &pb.GetEndpointRequest{Id: proto.Uint32(endpoints.GetEndpoints()[0].GetId())}, ep))
	require.Equal(t, resources.agentID, ep.GetEndpoint().GetAgentId())
	for _, foreign := range []*models.Agent{
		{AgentID: "other-user", OwnerUserID: 2, TenantID: 1, Secret: "s"},
		{AgentID: "other-tenant", OwnerUserID: 1, TenantID: 2, Secret: "s"},
	} {
		require.NoError(t, master.dbManager.GetDefaultDB().Create(foreign).Error)
		cfg := proto.Clone(got.GetWireguardConfig()).(*pb.WireGuardConfig)
		cfg.AgentId = foreign.AgentID
		require.Equal(t, 500, freshRequest(t, master.router, token, "/api/v2/wg/update", &pb.UpdateWireGuardRequest{WireguardConfig: cfg}, &pb.UpdateWireGuardResponse{}))
		cfg.Id = 0
		require.Equal(t, 500, freshRequest(t, master.router, token, "/api/v2/wg/create", &pb.CreateWireGuardRequest{WireguardConfig: cfg}, &pb.CreateWireGuardResponse{}))
		endpoint.AgentId = foreign.AgentID
		require.Equal(t, 500, freshRequest(t, master.router, token, "/api/v2/wg/endpoint/create", &pb.CreateEndpointRequest{Endpoint: endpoint}, &pb.CreateEndpointResponse{}))
	}
	require.Equal(t, 200, freshRequest(t, master.router, token, "/api/v2/wg/get", &pb.GetWireGuardRequest{Id: proto.Uint32(created.GetWireguardConfig().GetId())}, got))
	require.Equal(t, resources.agentID, got.GetWireguardConfig().GetAgentId())
	requireNoLegacyResources(t, master)
}

func TestWireGuardAgentFreshInstallRestarts(t *testing.T) {
	dsn := filepath.Join(t.TempDir(), "data.db") + "?_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)"
	first := newFreshInstallMaster(t, dsn)
	resources := createFreshInstallResources(t, first)
	token := freshLogin(t, first, "admin", "password")
	require.Equal(t, 200, freshRequest(t, first.router, token, "/api/v2/wg/network/create", &pb.CreateNetworkRequest{
		Network: &pb.Network{Name: "persistent", Cidr: "10.243.0.0/24"},
	}, &pb.CreateNetworkResponse{}))
	networks := &pb.ListNetworksResponse{}
	require.Equal(t, 200, freshRequest(t, first.router, token, "/api/v2/wg/network/list", &pb.ListNetworksRequest{Page: proto.Int32(1), PageSize: proto.Int32(10)}, networks))
	require.Len(t, networks.GetNetworks(), 1)
	created := &pb.CreateWireGuardResponse{}
	require.Equal(t, 200, freshRequest(t, first.router, token, "/api/v2/wg/create", &pb.CreateWireGuardRequest{WireguardConfig: &pb.WireGuardConfig{
		AgentId: resources.agentID, InterfaceName: "wg0", NetworkId: networks.GetNetworks()[0].GetId(), UseGvisorNet: true,
		AdvertisedEndpoints: []*pb.Endpoint{{Host: "127.0.0.1", Port: 51920, Type: "udp"}},
	}}, created))
	require.NoError(t, first.Close())

	second := newFreshInstallMaster(t, dsn)
	token = freshLogin(t, second, "admin", "password")
	got := &pb.GetWireGuardResponse{}
	require.Equal(t, 200, freshRequest(t, second.router, token, "/api/v2/wg/get", &pb.GetWireGuardRequest{Id: proto.Uint32(created.GetWireguardConfig().GetId())}, got))
	require.Equal(t, resources.agentID, got.GetWireguardConfig().GetAgentId())
	require.Len(t, got.GetWireguardConfig().GetAdvertisedEndpoints(), 1)
	require.Equal(t, resources.agentID, got.GetWireguardConfig().GetAdvertisedEndpoints()[0].GetAgentId())
	requireNoLegacyResources(t, second)
}

func TestWireGuardAgentRebindAndNetworkDelete(t *testing.T) {
	master := newFreshInstallMaster(t, filepath.Join(t.TempDir(), "data.db")+"?_pragma=foreign_keys(1)")
	resources := createFreshInstallResources(t, master)
	token := freshLogin(t, master, "admin", "password")
	second := &pb.CreateAgentResponse{}
	require.Equal(t, 200, freshRequest(t, master.router, token, "/api/v2/agent/create", &pb.CreateAgentRequest{Name: "second"}, second))
	require.Equal(t, 200, freshRequest(t, master.router, token, "/api/v2/wg/network/create", &pb.CreateNetworkRequest{Network: &pb.Network{Name: "movable", Cidr: "10.245.0.0/24"}}, &pb.CreateNetworkResponse{}))
	networks := &pb.ListNetworksResponse{}
	require.Equal(t, 200, freshRequest(t, master.router, token, "/api/v2/wg/network/list", &pb.ListNetworksRequest{Page: proto.Int32(1), PageSize: proto.Int32(10)}, networks))
	networkID := networks.GetNetworks()[0].GetId()
	created := &pb.CreateWireGuardResponse{}
	require.Equal(t, 200, freshRequest(t, master.router, token, "/api/v2/wg/create", &pb.CreateWireGuardRequest{WireguardConfig: &pb.WireGuardConfig{AgentId: resources.agentID, InterfaceName: "before", NetworkId: networkID, UseGvisorNet: true}}, created))
	moved := proto.Clone(created.GetWireguardConfig()).(*pb.WireGuardConfig)
	moved.AgentId, moved.InterfaceName = second.GetAgent().GetAgentId(), "after"
	moved.AdvertisedEndpoints = []*pb.Endpoint{{Host: "127.0.0.1", Port: 51950, Type: "udp"}}
	require.Equal(t, 200, freshRequest(t, master.router, token, "/api/v2/wg/update", &pb.UpdateWireGuardRequest{WireguardConfig: moved}, &pb.UpdateWireGuardResponse{}))
	oldList, err := masterwg.ListAgentWireGuards(app.NewContext(context.Background(), master.instance), &pb.ListAgentWireGuardsRequest{Base: &pb.AgentBase{AgentId: resources.agentID, Secret: resources.agentSecret}})
	require.NoError(t, err)
	require.Empty(t, oldList.GetWireguardConfigs())
	newList, err := masterwg.ListAgentWireGuards(app.NewContext(context.Background(), master.instance), &pb.ListAgentWireGuardsRequest{Base: &pb.AgentBase{AgentId: second.GetAgent().GetAgentId(), Secret: second.GetSecret()}})
	require.NoError(t, err)
	require.Len(t, newList.GetWireguardConfigs(), 1)
	require.Equal(t, "after", newList.GetWireguardConfigs()[0].GetInterfaceName())
	require.Equal(t, created.GetWireguardConfig().GetId(), newList.GetWireguardConfigs()[0].GetId())
	require.Len(t, newList.GetWireguardConfigs()[0].GetAdvertisedEndpoints(), 1)
	require.Equal(t, moved.AgentId, newList.GetWireguardConfigs()[0].GetAdvertisedEndpoints()[0].GetAgentId())
	// Agent 离线时通知失败不撤销 DB 删除；恢复后的完整清单为空。
	require.Equal(t, 200, freshRequest(t, master.router, token, "/api/v2/wg/network/delete", &pb.DeleteNetworkRequest{Id: proto.Uint32(networkID)}, &pb.DeleteNetworkResponse{}))
	empty, err := masterwg.ListAgentWireGuards(app.NewContext(context.Background(), master.instance), &pb.ListAgentWireGuardsRequest{Base: &pb.AgentBase{AgentId: second.GetAgent().GetAgentId(), Secret: second.GetSecret()}})
	require.NoError(t, err)
	require.Empty(t, empty.GetWireguardConfigs())
	endpoints := &pb.ListEndpointsResponse{}
	require.Equal(t, 200, freshRequest(t, master.router, token, "/api/v2/wg/endpoint/list", &pb.ListEndpointsRequest{Page: proto.Int32(1), PageSize: proto.Int32(10)}, endpoints))
	require.Empty(t, endpoints.GetEndpoints())
}

type freshInstallMaster struct {
	container  *fx.App
	instance   app.Application
	dbManager  app.DBManager
	tlsConfig  *tls.Config
	permission app.PermissionManager
	router     http.Handler
	closeOnce  sync.Once
	closeErr   error
}

type freshInstallResources struct {
	agentID      string
	agentSecret  string
	frpClientID  string
	frpClientRaw []byte
	frpServerID  string
	frpServerRaw []byte
	certificate  []byte
}

type freshHTTPResponse struct {
	Code int             `json:"code"`
	Body json.RawMessage `json:"body"`
}

func TestMasterFreshInstallPersistsAgentResources(t *testing.T) {
	dsn := filepath.Join(t.TempDir(), "data.db") + "?_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)"
	first := newFreshInstallMaster(t, dsn)
	created := createFreshInstallResources(t, first)
	requireNoLegacyResources(t, first)
	require.NoError(t, first.Close())

	second := newFreshInstallMaster(t, dsn)
	require.NotNil(t, second.permission)
	verifyFreshInstallResources(t, second, created)
	requireNoLegacyResources(t, second)
	require.NoError(t, second.Close())
}

func newFreshInstallMaster(t *testing.T, dsn string) *freshInstallMaster {
	t.Helper()
	cfg := conf.Config{}
	cfg.DB.Type = defs.DBTypeSQLite3
	cfg.DB.DSN = dsn
	cfg.App.GlobalSecret = "fresh-install-global-secret"
	cfg.App.CookieAge = 3600
	cfg.App.EnableRegister = false
	cfg.Master.APIHost = "127.0.0.1"

	result := &freshInstallMaster{}
	result.container = fx.New(
		fx.NopLogger,
		fx.Supply(fx.Annotate(cfg, fx.ResultTags(`name:"originConfig"`))),
		fx.Provide(
			NewBaseApp,
			NewContext,
			NewLogHookManager,
			shell.NewPTYMgr,
			tunnel.NewTunnelMgr,
			rpc.NewControlConnections,
			NewDBManager,
			NewMasterTLSConfig,
			NewEnforcer,
			NewPermissionManager,
		),
		fx.Populate(&result.instance, &result.dbManager, &result.tlsConfig, &result.permission),
	)
	require.NoError(t, result.container.Err())
	require.NoError(t, result.container.Start(context.Background()))
	t.Cleanup(func() { require.NoError(t, result.Close()) })
	router := gin.New()
	bizmaster.ConfigureRouter(result.instance, router)
	result.router = router
	return result
}

func createFreshInstallResources(t *testing.T, master *freshInstallMaster) freshInstallResources {
	t.Helper()
	registered := &pb.RegisterResponse{}
	require.Equal(t, 200, freshRequest(t, master.router, "", "/api/v2/auth/register", &pb.RegisterRequest{Username: proto.String("admin"), Password: proto.String("password"), Email: proto.String("admin@example.com")}, registered))
	require.Equal(t, pb.RespCode_RESP_CODE_SUCCESS, registered.GetStatus().GetCode())
	token := freshLogin(t, master, "admin", "password")

	agent := &pb.CreateAgentResponse{}
	require.Equal(t, 200, freshRequest(t, master.router, token, "/api/v2/agent/create", &pb.CreateAgentRequest{Name: "home"}, agent))
	require.Equal(t, pb.RespCode_RESP_CODE_SUCCESS, agent.GetStatus().GetCode())
	require.NotEmpty(t, agent.GetAgent().GetAgentId())
	require.Regexp(t, `^[0-9a-f]{64}$`, agent.GetSecret())

	frpClientRaw := []byte("# original\r\nserverAddr = \"127.0.0.1\"\x00")
	frpClient := &pb.CreateFRPClientResponse{}
	require.Equal(t, 200, freshRequest(t, master.router, token, "/api/v2/frp/client/create", &pb.CreateFRPClientRequest{ConfigMode: pb.FRPConfigMode_FRP_CONFIG_MODE_RAW,
		Name: "client", AgentId: proto.String(agent.GetAgent().GetAgentId()), RawConfig: frpClientRaw,
		ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_TOML, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED,
	}, frpClient))
	require.Equal(t, pb.RespCode_RESP_CODE_SUCCESS, frpClient.GetStatus().GetCode())
	require.EqualValues(t, 1, frpClient.GetClient().GetVersion())
	frpServerRaw := []byte("# original\r\nbindPort: 7000\x00")
	frpServer := &pb.CreateFRPServerResponse{}
	require.Equal(t, 200, freshRequest(t, master.router, token, "/api/v2/frp/server/create", &pb.CreateFRPServerRequest{ConnectUrls: []string{"tcp://entry.test:7000"}, ConfigMode: pb.FRPConfigMode_FRP_CONFIG_MODE_RAW,
		Name: "server", AgentId: proto.String(agent.GetAgent().GetAgentId()), RawConfig: frpServerRaw,
		ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_YAML, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED,
	}, frpServer))
	require.Equal(t, pb.RespCode_RESP_CODE_SUCCESS, frpServer.GetStatus().GetCode())
	require.EqualValues(t, 1, frpServer.GetServer().GetVersion())

	return freshInstallResources{
		agentID: agent.GetAgent().GetAgentId(), agentSecret: agent.GetSecret(),
		frpClientID: frpClient.GetClient().GetFrpClientId(), frpClientRaw: frpClientRaw,
		frpServerID: frpServer.GetServer().GetFrpServerId(), frpServerRaw: frpServerRaw,
		certificate: bytes.Clone(master.tlsConfig.Certificates[0].Certificate[0]),
	}
}

func verifyFreshInstallResources(t *testing.T, master *freshInstallMaster, want freshInstallResources) {
	t.Helper()
	require.Equal(t, want.certificate, master.tlsConfig.Certificates[0].Certificate[0])
	failedRegistration := &pb.RegisterResponse{}
	require.Equal(t, 500, freshRequest(t, master.router, "", "/api/v2/auth/register", &pb.RegisterRequest{Username: proto.String("other"), Password: proto.String("password"), Email: proto.String("other@example.com")}, failedRegistration))
	require.Equal(t, pb.RespCode_RESP_CODE_INVALID, failedRegistration.GetStatus().GetCode())
	token := freshLogin(t, master, "admin", "password")

	agent := &pb.GetAgentResponse{}
	require.Equal(t, 200, freshRequest(t, master.router, token, "/api/v2/agent/get", &pb.GetAgentRequest{AgentId: want.agentID}, agent))
	require.Equal(t, want.agentID, agent.GetAgent().GetAgentId())
	require.Equal(t, want.agentSecret, agent.GetSecret())
	require.EqualValues(t, 1, agent.GetAgent().GetVersion())

	frpClient := &pb.GetFRPClientResponse{}
	require.Equal(t, 200, freshRequest(t, master.router, token, "/api/v2/frp/client/get", &pb.GetFRPClientRequest{FrpClientId: want.frpClientID}, frpClient))
	require.Equal(t, want.agentID, frpClient.GetClient().GetAgentId())
	require.EqualValues(t, 1, frpClient.GetClient().GetVersion())
	require.Equal(t, pb.FRPConfigFormat_FRP_CONFIG_FORMAT_TOML, frpClient.GetClient().GetConfigFormat())
	require.Equal(t, pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED, frpClient.GetClient().GetDesiredState())
	require.Equal(t, want.frpClientRaw, frpClient.GetClient().GetRawConfig())

	frpServer := &pb.GetFRPServerResponse{}
	require.Equal(t, 200, freshRequest(t, master.router, token, "/api/v2/frp/server/get", &pb.GetFRPServerRequest{FrpServerId: want.frpServerID}, frpServer))
	require.Equal(t, want.frpServerID, frpServer.GetServer().GetFrpServerId())
	require.Equal(t, want.agentID, frpServer.GetServer().GetAgentId())
	require.EqualValues(t, 1, frpServer.GetServer().GetVersion())
	require.Equal(t, pb.FRPConfigFormat_FRP_CONFIG_FORMAT_YAML, frpServer.GetServer().GetConfigFormat())
	require.Equal(t, pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED, frpServer.GetServer().GetDesiredState())
	require.Equal(t, want.frpServerRaw, frpServer.GetServer().GetRawConfig())
}

func freshLogin(t *testing.T, master *freshInstallMaster, username, password string) string {
	t.Helper()
	response := &pb.LoginResponse{}
	require.Equal(t, 200, freshRequest(t, master.router, "", "/api/v2/auth/login", &pb.LoginRequest{Username: proto.String(username), Password: proto.String(password)}, response))
	require.Equal(t, pb.RespCode_RESP_CODE_SUCCESS, response.GetStatus().GetCode())
	require.NotEmpty(t, response.GetToken())
	return response.GetToken()
}

func freshRequest(t *testing.T, router http.Handler, token, path string, request, response proto.Message) int {
	t.Helper()
	code, err := sendFreshRequest(router, token, path, request, response)
	require.NoError(t, err)
	return code
}

func sendFreshRequest(router http.Handler, token, path string, request, response proto.Message) (int, error) {
	data, err := protojson.Marshal(request)
	if err != nil {
		return 0, err
	}
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(data))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set(defs.AuthorizationKey, "Bearer "+token)
	}
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, req)
	if recorder.Code != http.StatusOK {
		return 0, fmt.Errorf("http status %d: %s", recorder.Code, recorder.Body.String())
	}
	result := freshHTTPResponse{}
	if err := json.Unmarshal(recorder.Body.Bytes(), &result); err != nil {
		return 0, err
	}
	if response != nil && len(result.Body) > 0 && !bytes.Equal(result.Body, []byte("null")) {
		if err := protojson.Unmarshal(result.Body, response); err != nil {
			return 0, err
		}
	}
	return result.Code, nil
}

func requireNoLegacyResources(t *testing.T, master *freshInstallMaster) {
	t.Helper()
	for _, table := range []string{"clients", "servers", "proxy_config", "proxy_stats", "history_proxy_stats", "worker_clients"} {
		require.False(t, master.dbManager.GetDefaultDB().Migrator().HasTable(table), table)
	}
}

func (m *freshInstallMaster) Close() error {
	m.closeOnce.Do(func() {
		m.closeErr = m.container.Stop(context.Background())
	})
	return m.closeErr
}

func TestWorkerIngressHTTPAPIPersistsProxy(t *testing.T) {
	master := newFreshInstallMaster(t, filepath.Join(t.TempDir(), "data.db")+"?_pragma=foreign_keys(1)")
	require.Equal(t, 200, freshRequest(t, master.router, "", "/api/v2/auth/register", &pb.RegisterRequest{
		Username: proto.String("admin"), Password: proto.String("password"), Email: proto.String("admin@example.com"),
	}, &pb.RegisterResponse{}))
	token := freshLogin(t, master, "admin", "password")
	agent := createWorkerAgent(t, master, token, "ingress-agent")
	worker := &pb.CreateWorkerResponse{}
	require.Equal(t, 200, freshRequest(t, master.router, token, "/api/v2/worker/create", &pb.CreateWorkerRequest{
		AgentIds: []string{agent.GetAgent().GetAgentId()}, Worker: &pb.Worker{Name: proto.String("http-worker")},
	}, worker))
	client := &pb.CreateFRPClientResponse{}
	require.Equal(t, 200, freshRequest(t, master.router, token, "/api/v2/frp/client/create", &pb.CreateFRPClientRequest{
		Name: "ingress-client", AgentId: proto.String(agent.GetAgent().GetAgentId()),
		ConfigMode: pb.FRPConfigMode_FRP_CONFIG_MODE_STRUCTURED, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON,
		DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED, CommonConfigJson: []byte(`{}`),
	}, client))
	created := &pb.CreateWorkerIngressV2Response{}
	require.Equal(t, 200, freshRequest(t, master.router, token, "/api/v2/worker/ingress/create", &pb.CreateWorkerIngressV2Request{
		WorkerId: worker.GetWorkerId(), FrpClientId: client.GetClient().GetFrpClientId(), ExpectedVersion: 1,
		TypedConfigJson: []byte(`{"name":"worker-http","type":"http","customDomains":["worker.example.test"]}`),
	}, created))
	require.EqualValues(t, 2, created.GetVersion())
	listed := &pb.ListWorkerIngressesResponse{}
	require.Equal(t, 200, freshRequest(t, master.router, token, "/api/v2/worker/ingress/list", &pb.ListWorkerIngressesRequest{WorkerId: worker.GetWorkerId()}, listed))
	require.Len(t, listed.GetProxies(), 1)
	require.True(t, proto.Equal(created.GetProxy(), listed.GetProxies()[0]))
	fetched := &pb.GetFRPClientProxyResponse{}
	require.Equal(t, 200, freshRequest(t, master.router, token, "/api/v2/frp/client/proxy/get", &pb.GetFRPClientProxyRequest{
		FrpClientId: client.GetClient().GetFrpClientId(), FrpClientProxyId: created.GetProxy().GetFrpClientProxyId(),
	}, fetched))
	require.True(t, proto.Equal(created.GetProxy(), fetched.GetProxy()))
}
