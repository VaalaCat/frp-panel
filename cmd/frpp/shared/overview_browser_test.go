package shared

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
)

// TestOverviewBrowserDataset 准备双库浏览器样本，并通过首页接口核对历史流量和可见资源。
func TestOverviewBrowserDataset(t *testing.T) {
	// 1. 在空目录初始化独立 Master，通过注册和登录取得验收账户。
	dir := os.Getenv("FRPP_OVERVIEW_FIXTURE_DIR")
	if dir == "" {
		dir = t.TempDir()
	} else {
		entries, err := os.ReadDir(dir)
		require.NoError(t, err)
		require.Empty(t, entries, "fixture directory must be empty")
	}
	master := newFreshInstallMaster(t, filepath.Join(dir, "master.db")+"?_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)")
	const username, password = "overview", "overview-fixture-24"
	require.Equal(t, 200, freshRequest(t, master.router, "", "/api/v2/auth/register", &pb.RegisterRequest{
		Username: proto.String(username), Password: proto.String(password), Email: proto.String("overview@example.test"),
	}, &pb.RegisterResponse{}))
	token := freshLogin(t, master, username, password)
	post := func(path string, request, response proto.Message) {
		t.Helper()
		require.Equal(t, 200, freshRequest(t, master.router, token, "/api/v2/"+path, request, response), path)
	}

	// 2. 建立有网关、连接器、Worker 和组网接口的节点。
	var agentIDs []string
	for _, name := range []string{"edge-gateway", "office-node"} {
		agent := &pb.CreateAgentResponse{}
		post("agent/create", &pb.CreateAgentRequest{Name: name}, agent)
		agentIDs = append(agentIDs, agent.GetAgent().GetAgentId())
	}
	server := &pb.CreateFRPServerResponse{}
	post("frp/server/create", &pb.CreateFRPServerRequest{
		Name: "edge", AgentId: &agentIDs[0], ConnectUrls: []string{"tcp://edge.example.test:7000"},
		ConfigMode: pb.FRPConfigMode_FRP_CONFIG_MODE_STRUCTURED, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON,
		DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING, ServerConfigJson: []byte(`{"bindPort":7000}`),
	}, server)
	client := &pb.CreateFRPClientResponse{}
	post("frp/client/create", &pb.CreateFRPClientRequest{
		Name: "office", AgentId: &agentIDs[1],
		ConfigMode: pb.FRPConfigMode_FRP_CONFIG_MODE_STRUCTURED, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON,
		DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING, CommonConfigJson: []byte(`{"serverAddr":"edge.example.test","serverPort":7000}`),
	}, client)
	post("worker/create", &pb.CreateWorkerRequest{AgentIds: agentIDs, Worker: &pb.Worker{Name: proto.String("webhooks")}}, &pb.CreateWorkerResponse{})
	post("wg/network/create", &pb.CreateNetworkRequest{Network: &pb.Network{Name: "office-mesh", Cidr: "10.240.0.0/24"}}, &pb.CreateNetworkResponse{})
	networks := &pb.ListNetworksResponse{}
	post("wg/network/list", &pb.ListNetworksRequest{Page: proto.Int32(1), PageSize: proto.Int32(10)}, networks)
	require.Len(t, networks.Networks, 1)
	for _, id := range agentIDs {
		post("wg/create", &pb.CreateWireGuardRequest{WireguardConfig: &pb.WireGuardConfig{
			AgentId: id, InterfaceName: "wg0", NetworkId: networks.Networks[0].Id, UseGvisorNet: true,
		}}, &pb.CreateWireGuardResponse{})
	}

	// 3. 创建六个服务，删除其中一个配置，保留其历史流量。
	services := []struct {
		name, protocol, config string
		inMiB, outMiB          int64
	}{
		{"office.files", "https", `"customDomains":["files.example.test"]`, 94, 322},
		{"build-cache", "tcp", `"remotePort":7201`, 152, 98},
		{"docs.portal", "http", `"customDomains":["docs.example.test"]`, 21, 113},
		{"archive-sync", "tcp", `"remotePort":7202`, 38, 50},
		{"office.dns", "udp", `"remotePort":7253`, 22, 16},
		{"status", "https", `"customDomains":["status.example.test"]`, 2, 12},
	}
	proxyIDs := make(map[string]string)
	clientID, version := client.GetClient().GetFrpClientId(), client.GetClient().GetVersion()
	for _, service := range services {
		proxy := &pb.CreateFRPClientProxyResponse{}
		post("frp/client/proxy/create", &pb.CreateFRPClientProxyRequest{
			FrpClientId: clientID, ExpectedVersion: version,
			TypedConfigJson: []byte(fmt.Sprintf(`{"name":%q,"type":%q,"localIP":"127.0.0.1","localPort":8080,%s}`, service.name, service.protocol, service.config)),
		}, proxy)
		proxyIDs[service.name] = proxy.GetProxy().GetFrpClientProxyId()
		version = proxy.GetVersion()
	}
	post("frp/client/proxy/delete", &pb.DeleteFRPClientProxyRequest{FrpClientId: clientID, FrpClientProxyId: proxyIDs["archive-sync"], ExpectedVersion: version}, &pb.DeleteFRPClientProxyResponse{})

	// 4. 上报七天流量，并在前一天写入实测零；更早的日期保持无上报。
	today := time.Now()
	start := today.AddDate(0, 0, -6)
	ctx := app.NewContext(context.Background(), master.instance)
	query := dao.NewQuery(ctx)
	owner, err := query.GetUserByUserName(username)
	require.NoError(t, err)
	gateway, err := query.GetFRPServer(owner, server.GetServer().GetFrpServerId())
	require.NoError(t, err)
	report := &pb.ReportFRPTrafficRequest{ProcessId: uuid.NewString(), Sequence: 1, Samples: []*pb.FRPTrafficSample{{
		Day: start.AddDate(0, 0, -1).Format(time.DateOnly), ProxyName: username + "." + services[0].name, ProxyType: services[0].protocol,
	}}}
	expectedTotals := make(map[string]int64)
	for offset, load := range []int64{8, 12, 9, 16, 13, 21, 6} {
		for _, service := range services {
			inBytes := (load + int64(offset%3)) * service.inMiB << 20
			outBytes := load * service.outMiB << 20
			report.Samples = append(report.Samples, &pb.FRPTrafficSample{
				Day: start.AddDate(0, 0, offset).Format(time.DateOnly), ProxyName: username + "." + service.name,
				ProxyType: service.protocol, TrafficIn: inBytes, TrafficOut: outBytes,
			})
			expectedTotals[service.protocol] += inBytes + outBytes
		}
	}
	require.NoError(t, dao.NewMutation(ctx).SaveFRPTraffic(gateway, report))

	// 5. 经鉴权 HTTP 核对协议流量、Top 5 次序、可选链接，以及快照的实际资源数。
	path := "/api/v2/platform/overview/traffic?startDay=" + start.Format(time.DateOnly) + "&endDay=" + today.Format(time.DateOnly)
	out := overviewGET(master.router, token, path)
	require.Equal(t, http.StatusOK, out.Code)
	var traffic pb.GetOverviewTrafficResponse
	require.NoError(t, proto.Unmarshal(out.Body.Bytes(), &traffic))
	require.Equal(t, pb.RespCode_RESP_CODE_SUCCESS, traffic.GetStatus().GetCode())
	totals := make(map[string]int64)
	for _, bucket := range traffic.Buckets {
		totals[bucket.ProxyType] += bucket.TrafficIn + bucket.TrafficOut
	}
	require.Equal(t, expectedTotals, totals)
	require.Len(t, traffic.TopServices, 5)
	for i, service := range traffic.TopServices {
		name := services[i].name
		require.Equal(t, username+"."+name, service.ProxyName)
		require.Equal(t, services[i].protocol, service.ProxyType)
		if name == "archive-sync" {
			require.Nil(t, service.FrpClientProxyId)
		} else {
			require.Equal(t, proxyIDs[name], service.GetFrpClientProxyId())
		}
	}
	out = overviewGET(master.router, token, "/api/v2/platform/overview")
	require.Equal(t, http.StatusOK, out.Code)
	var snapshot pb.GetPlatformOverviewResponse
	require.NoError(t, proto.Unmarshal(out.Body.Bytes(), &snapshot))
	require.Len(t, snapshot.Agents, 2)
	require.Len(t, snapshot.Servers, 1)
	require.Len(t, snapshot.Clients, 1)
	require.EqualValues(t, 5, snapshot.ServiceCount)
	require.EqualValues(t, 1, snapshot.WorkerCount)
	require.EqualValues(t, 1, snapshot.NetworkCount)
	require.EqualValues(t, 2, snapshot.InterfaceCount)
	require.NoError(t, master.Close())
}
