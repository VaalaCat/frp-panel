package proxy_test

import (
	"encoding/json"
	"fmt"
	"testing"

	frpclient "github.com/VaalaCat/frp-panel/biz/master/frp/client"
	frpproxy "github.com/VaalaCat/frp-panel/biz/master/frp/client/proxy"
	frpserver "github.com/VaalaCat/frp-panel/biz/master/frp/server"
	"github.com/VaalaCat/frp-panel/internal/testutil/frptest"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/samber/lo"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"gorm.io/gorm"
)

func TestFRPListFiltersAndGlobalProxyPaginationThroughAPI(t *testing.T) {
	ctx, owner := frptest.NewContext(t, &frptest.NotificationStream{Sent: make(chan *pb.MasterMessage, 1)})
	db := ctx.GetApp().GetDBManager().GetDefaultDB()
	agents := []string{"agent-a", "agent-b"}
	for _, id := range agents {
		require.NoError(t, db.Create(&models.Agent{AgentID: id, Name: id, TenantID: owner.GetTenantID(), OwnerUserID: owner.GetUserID()}).Error)
	}
	clientIDs := []string{}
	for i, name := range []string{"edge_100%", "edgeX100x", "other"} {
		c, err := frpclient.CreateFRPClient(ctx, &pb.CreateFRPClientRequest{Name: name, AgentId: &agents[i%2], ConfigMode: pb.FRPConfigMode_FRP_CONFIG_MODE_STRUCTURED, CommonConfigJson: []byte(`{}`), ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED})
		require.NoError(t, err)
		clientIDs = append(clientIDs, c.Client.FrpClientId)
		_, err = frpserver.CreateFRPServer(ctx, &pb.CreateFRPServerRequest{ConnectUrls: []string{"tcp://entry.test:7000"}, Name: name, AgentId: &agents[i%2], ConfigMode: pb.FRPConfigMode_FRP_CONFIG_MODE_RAW, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED})
		require.NoError(t, err)
		cfg, _ := json.Marshal(map[string]any{"name": name, "type": "tcp", "localPort": 8080, "remotePort": 18080})
		_, err = frpproxy.CreateFRPClientProxy(ctx, &pb.CreateFRPClientProxyRequest{FrpClientId: c.Client.FrpClientId, ExpectedVersion: 1, TypedConfigJson: cfg})
		require.NoError(t, err)
	}
	clients, err := frpclient.ListFRPClients(ctx, &pb.ListFRPClientsRequest{Keyword: "_100%", AgentIds: []string{"agent-a"}})
	require.NoError(t, err)
	require.EqualValues(t, 1, clients.Total)
	require.Equal(t, "edge_100%", clients.Clients[0].Name)
	servers, err := frpserver.ListFRPServers(ctx, &pb.ListFRPServersRequest{Keyword: "_100%", AgentIds: []string{"agent-a"}})
	require.NoError(t, err)
	require.EqualValues(t, 1, servers.Total)
	proxies, err := frpproxy.ListFRPClientProxies(ctx, &pb.ListFRPClientProxiesRequest{AgentIds: []string{"agent-a"}, ProxyType: "tcp", Page: 2, PageSize: 1})
	require.NoError(t, err)
	require.EqualValues(t, 2, proxies.Total)
	require.Len(t, proxies.Proxies, 1)
	proxies, err = frpproxy.ListFRPClientProxies(ctx, &pb.ListFRPClientProxiesRequest{Keyword: "_100%"})
	require.NoError(t, err)
	require.EqualValues(t, 1, proxies.Total)
	require.Equal(t, "edge_100%", proxies.Proxies[0].Name)
	proxies, err = frpproxy.ListFRPClientProxies(ctx, &pb.ListFRPClientProxiesRequest{FrpClientId: clientIDs[0], AgentIds: []string{"agent-b"}})
	require.NoError(t, err)
	require.Zero(t, proxies.Total)
	require.Empty(t, proxies.Proxies)
	proxies, err = frpproxy.ListFRPClientProxies(ctx, &pb.ListFRPClientProxiesRequest{ProxyType: "udp"})
	require.NoError(t, err)
	require.Zero(t, proxies.Total)
	require.Empty(t, proxies.Proxies)
	_, err = frpproxy.ListFRPClientProxies(ctx, &pb.ListFRPClientProxiesRequest{PageSize: 101})
	require.Error(t, err)
	// Reassign two rows to another owner and tenant; global joins must enforce both.
	require.NoError(t, db.Model(&models.FRPClient{}).Where("frp_client_id = ?", clientIDs[1]).Update("owner_user_id", owner.GetUserID()+1).Error)
	require.NoError(t, db.Model(&models.FRPClient{}).Where("frp_client_id = ?", clientIDs[2]).Update("tenant_id", owner.GetTenantID()+1).Error)
	proxies, err = frpproxy.ListFRPClientProxies(ctx, &pb.ListFRPClientProxiesRequest{})
	require.NoError(t, err)
	require.EqualValues(t, 1, proxies.Total)
	_, err = frpproxy.ListFRPClientProxies(ctx, &pb.ListFRPClientProxiesRequest{FrpClientId: clientIDs[1]})
	require.Error(t, err)
	for i := range 21 {
		cfg, err := json.Marshal(map[string]any{"name": fmt.Sprintf("extra-%02d", i), "type": "tcp", "localPort": 8080, "remotePort": 18080})
		require.NoError(t, err)
		_, err = frpproxy.CreateFRPClientProxy(ctx, &pb.CreateFRPClientProxyRequest{FrpClientId: clientIDs[0], ExpectedVersion: int64(2 + i), TypedConfigJson: cfg})
		require.NoError(t, err)
	}
	proxies, err = frpproxy.ListFRPClientProxies(ctx, &pb.ListFRPClientProxiesRequest{FrpClientId: clientIDs[0]})
	require.NoError(t, err)
	require.EqualValues(t, 22, proxies.Total)
	require.Len(t, proxies.Proxies, 22, "existing per-client callers keep the complete list")
	proxies, err = frpproxy.ListFRPClientProxies(ctx, &pb.ListFRPClientProxiesRequest{})
	require.NoError(t, err)
	require.EqualValues(t, 22, proxies.Total)
	require.Len(t, proxies.Proxies, 20, "global requests default to bounded pagination")
}

// 三个服务的名称、节点、网关顺序两两不同，任何一个字段映射到别的表达式都会被发现：
//
//	名称升序 s1 s2 s3；节点升序 s2 s3 s1；网关升序 s3 s1 s2。
func TestServiceListSortsByNodeAndGateway(t *testing.T) {
	ctx, user := frptest.NewContext(t, &frptest.NotificationStream{Sent: make(chan *pb.MasterMessage, 8)})
	for id, name := range map[string]string{"n1": "node-c", "n2": "node-a", "n3": "node-b"} {
		require.NoError(t, dao.NewMutation(ctx).CreateAgent(user, &models.Agent{AgentID: id, Name: name, Secret: id}))
	}
	for id, name := range map[string]string{"g1": "gw-b", "g2": "gw-c", "g3": "gw-a"} {
		require.NoError(t, dao.NewMutation(ctx).CreateFRPServer(user, &models.FRPServer{FRPServerID: id, Name: name, ConfigMode: models.FRPConfigModeStructured, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING}))
	}
	for _, row := range []struct{ client, agent, gateway, service string }{
		{"c1", "n1", "g1", "s1"},
		{"c2", "n2", "g2", "s2"},
		{"c3", "n3", "g3", "s3"},
	} {
		require.NoError(t, dao.NewMutation(ctx).CreateFRPClient(user, &models.FRPClient{FRPClientID: row.client, Name: row.client, AgentID: lo.ToPtr(row.agent), FRPServerID: lo.ToPtr(row.gateway), ConfigMode: models.FRPConfigModeStructured, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING}))
		require.NoError(t, ctx.GetApp().GetDBManager().GetDefaultDB().Create(&models.FRPClientProxy{FRPClientProxyID: row.service, FRPClientID: row.client, TenantID: user.TenantID, Name: row.service, ProxyType: "tcp"}).Error)
	}
	names := func(sort *pb.ListSort) []string {
		resp, err := frpproxy.ListFRPClientProxies(ctx, &pb.ListFRPClientProxiesRequest{ServiceOnly: true, Sort: sort})
		require.NoError(t, err)
		out := make([]string, 0, len(resp.Proxies))
		for _, proxy := range resp.Proxies {
			out = append(out, proxy.Name)
		}
		return out
	}
	require.Equal(t, []string{"s1", "s2", "s3"}, names(nil))
	require.Equal(t, []string{"s2", "s3", "s1"}, names(&pb.ListSort{Field: "node"}))
	require.Equal(t, []string{"s1", "s3", "s2"}, names(&pb.ListSort{Field: "node", Desc: true}))
	require.Equal(t, []string{"s3", "s1", "s2"}, names(&pb.ListSort{Field: "gateway"}))
	require.Equal(t, []string{"s2", "s1", "s3"}, names(&pb.ListSort{Field: "gateway", Desc: true}))
}

// Worker 过滤在分页之前：total 是这个 Worker 的服务数，排序和翻页都只在它的服务里进行。
func TestServiceListFiltersByWorkerWithSortAndPages(t *testing.T) {
	stream := &frptest.NotificationStream{Sent: make(chan *pb.MasterMessage, 32)}
	ctx, owner := frptest.NewContext(t, stream)
	frptest.AddAgent(t, ctx, owner, "a2", stream)
	mutation := dao.NewMutation(ctx)
	require.NoError(t, mutation.CreateFRPServer(owner, &models.FRPServer{
		FRPServerID: "entry", Name: "entry", ConnectURLs: []string{"tcp://127.0.0.1:7000"},
		ConfigMode: models.FRPConfigModeStructured, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON,
		DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING,
	}))
	for id, agents := range map[string][]string{"w1": {"a1", "a2"}, "w2": {"a1"}} {
		worker := &models.Worker{
			WorkerEntity: &models.WorkerEntity{ID: id, Name: id, Socket: models.JSON[*pb.Socket]{Data: &pb.Socket{Address: proto.String("unix-abstract:" + id)}}},
			Agents:       lo.Map(agents, func(agent string, _ int) models.Agent { return models.Agent{AgentID: agent} }),
		}
		require.NoError(t, mutation.CreateWorkerForAgents(owner, worker))
	}
	for _, service := range []struct {
		name, agent, worker string
		port                int
	}{
		{"ordinary", "a1", "", 18080},
		{"w1-a", "a1", "w1", 18081},
		{"w1-b", "a2", "w1", 18082},
		{"w2-a", "a1", "w2", 18083},
	} {
		request := &pb.CreateFRPClientProxyRequest{
			AgentId: service.agent, FrpServerId: "entry",
			RawConfig:    []byte(fmt.Sprintf(`{"proxies":[{"name":%q,"type":"tcp","localPort":8080,"remotePort":%d}]}`, service.name, service.port)),
			ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON,
		}
		if service.worker != "" {
			request.WorkerId = proto.String(service.worker)
		}
		_, err := frpproxy.CreateFRPClientProxy(ctx, request)
		require.NoError(t, err)
	}
	list := func(request *pb.ListFRPClientProxiesRequest) ([]string, int64) {
		request.ServiceOnly = true
		resp, err := frpproxy.ListFRPClientProxies(ctx, request)
		require.NoError(t, err)
		return lo.Map(resp.Proxies, func(proxy *pb.FRPClientProxyInfo, _ int) string { return proxy.Name }), resp.Total
	}

	names, total := list(&pb.ListFRPClientProxiesRequest{WorkerId: proto.String("w1")})
	require.EqualValues(t, 2, total)
	require.Equal(t, []string{"w1-a", "w1-b"}, names)

	sort := &pb.ListSort{Field: "name", Desc: true}
	names, total = list(&pb.ListFRPClientProxiesRequest{WorkerId: proto.String("w1"), PageSize: 1, Page: 1, Sort: sort})
	require.EqualValues(t, 2, total)
	require.Equal(t, []string{"w1-b"}, names)
	names, total = list(&pb.ListFRPClientProxiesRequest{WorkerId: proto.String("w1"), PageSize: 1, Page: 2, Sort: sort})
	require.EqualValues(t, 2, total)
	require.Equal(t, []string{"w1-a"}, names)

	_, total = list(&pb.ListFRPClientProxiesRequest{})
	require.EqualValues(t, 4, total)

	_, err := frpproxy.ListFRPClientProxies(ctx, &pb.ListFRPClientProxiesRequest{ServiceOnly: true, WorkerId: proto.String("missing")})
	require.ErrorIs(t, err, gorm.ErrRecordNotFound)
}

// 别人的 Worker 和不存在的 Worker 一样返回「不存在」，而不是一张空列表。
func TestServiceListRejectsAnotherUsersWorker(t *testing.T) {
	stream := &frptest.NotificationStream{Sent: make(chan *pb.MasterMessage, 8)}
	ctx, owner := frptest.NewContext(t, stream)
	require.NoError(t, dao.NewMutation(ctx).CreateFRPServer(owner, &models.FRPServer{
		FRPServerID: "entry", Name: "entry", ConnectURLs: []string{"tcp://127.0.0.1:7000"},
		ConfigMode: models.FRPConfigModeStructured, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON,
		DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING,
	}))
	worker := &models.Worker{
		WorkerEntity: &models.WorkerEntity{ID: "foreign", Name: "foreign", Socket: models.JSON[*pb.Socket]{Data: &pb.Socket{Address: proto.String("unix-abstract:foreign")}}},
		Agents:       []models.Agent{{AgentID: "a1"}},
	}
	require.NoError(t, dao.NewMutation(ctx).CreateWorkerForAgents(owner, worker))
	_, err := frpproxy.CreateFRPClientProxy(ctx, &pb.CreateFRPClientProxyRequest{
		AgentId: "a1", FrpServerId: "entry", WorkerId: proto.String(worker.ID),
		RawConfig:    []byte(`{"proxies":[{"name":"w-a","type":"tcp","localPort":8080,"remotePort":18080}]}`),
		ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON,
	})
	require.NoError(t, err)
	resp, err := frpproxy.ListFRPClientProxies(ctx, &pb.ListFRPClientProxiesRequest{ServiceOnly: true, WorkerId: proto.String(worker.ID)})
	require.NoError(t, err)
	require.EqualValues(t, 1, resp.Total)

	require.NoError(t, ctx.GetApp().GetDBManager().GetDefaultDB().Model(worker).Update("user_id", owner.UserID+1).Error)
	for _, serviceOnly := range []bool{true, false} {
		resp, err = frpproxy.ListFRPClientProxies(ctx, &pb.ListFRPClientProxiesRequest{ServiceOnly: serviceOnly, WorkerId: proto.String(worker.ID)})
		require.ErrorIs(t, err, gorm.ErrRecordNotFound)
		require.Nil(t, resp)
	}
}
