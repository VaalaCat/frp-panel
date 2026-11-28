package server_test

import (
	"testing"
	"time"

	frpproxy "github.com/VaalaCat/frp-panel/biz/master/frp/client/proxy"
	frpserver "github.com/VaalaCat/frp-panel/biz/master/frp/server"
	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/internal/testutil/frptest"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/VaalaCat/frp-panel/services/frps"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
)

func TestFRPTrafficHistorySurvivesReportsReconnectAndRestart(t *testing.T) {
	ctx, owner := frptest.NewContext(t, &frptest.NotificationStream{Sent: make(chan *pb.MasterMessage, 10)})
	ctx.GetApp().SetFRPServerRuntimeCache(frps.NewFRPServerRuntimeCache(ctx.GetApp().GetControlConnections()))
	server := &models.FRPServer{FRPServerID: "frps", Name: "frps", AgentID: proto.String("a1"), ConfigMode: models.FRPConfigModeRaw, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_TOML, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING}
	require.NoError(t, dao.NewMutation(ctx).CreateFRPServer(owner, server))
	today := time.Now().Format(time.DateOnly)
	req := &pb.ReportFRPTrafficRequest{Base: &pb.AgentBase{AgentId: "a1", Secret: "secret"}, SessionId: "session", FrpServerId: "frps", ProcessId: uuid.NewString(), Sequence: 1, Samples: []*pb.FRPTrafficSample{{ProxyName: "account.web", ProxyType: "tcp", Day: today, TrafficIn: 100, TrafficOut: 200}}}
	report := func() { t.Helper(); _, err := frpserver.ReportFRPTraffic(ctx, req); require.NoError(t, err) }
	report()
	report()
	req.Samples[0].TrafficIn = 90
	report()
	response, err := frpserver.GetFRPTraffic(ctx, &pb.GetFRPTrafficRequest{FrpServerId: "frps"})
	require.NoError(t, err)
	require.Len(t, response.Samples, 1)
	require.EqualValues(t, 100, response.Samples[0].TrafficIn)
	connector := defs.NewConnector("a1", "replacement", &frptest.NotificationStream{Sent: make(chan *pb.MasterMessage, 10)})
	ctx.GetApp().GetControlConnections().Publish(connector)
	defer connector.Terminate(nil)
	_, err = frpserver.ReportFRPTraffic(ctx, req)
	require.Error(t, err)
	req.Sequence = 2
	req.SessionId = "replacement"
	req.Samples[0].TrafficIn = 150
	report()
	req.Sequence = 3
	req.Samples[0].TrafficIn = 20
	req.Samples[0].TrafficOut = 30
	report() // 同一进程的counter reset继续累计
	req.Sequence = 4
	req.Samples[0].TrafficIn = 0
	req.Samples[0].TrafficOut = 0
	report()
	req.Sequence = 5
	req.Samples[0].TrafficIn = 150
	req.Samples[0].TrafficOut = 200
	report() // 已观察到零值后，即使新段超过旧计数也不能漏算。
	req.ProcessId = uuid.NewString()
	req.Samples[0].TrafficIn = 20
	req.Samples[0].TrafficOut = 30
	report()
	req.Samples[0].Day = time.Now().AddDate(0, 0, -1).Format(time.DateOnly)
	req.Samples[0].TrafficIn = 10
	report()
	response, err = frpserver.GetFRPTraffic(ctx, &pb.GetFRPTrafficRequest{FrpServerId: "frps", StartDay: today})
	require.NoError(t, err)
	require.Len(t, response.Samples, 1)
	require.EqualValues(t, 340, response.Samples[0].TrafficIn)
	require.EqualValues(t, 460, response.Samples[0].TrafficOut)
	client := &models.FRPClient{FRPClientID: "client", Name: "client", ConfigMode: models.FRPConfigModeRaw,
		ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED,
		RawConfig: []byte(`{"user":"account","serverAddr":"127.0.0.1","serverPort":7000,"proxies":[{"name":"web","type":"tcp","localPort":8080,"remotePort":8081}]}`)}
	require.NoError(t, dao.NewMutation(ctx).CreateFRPClient(owner, client))
	filter := &pb.GetFRPTrafficRequest{FrpServerId: "frps", FrpClientId: "client", StartDay: today}
	response, err = frpserver.GetFRPTraffic(ctx, filter)
	require.NoError(t, err)
	require.Len(t, response.Samples, 1, "raw client filter includes FRP user prefix")
	_, err = dao.NewMutation(ctx).ConvertFRPClientConfigMode(owner, "client", 1, models.FRPConfigModeStructured)
	require.NoError(t, err)
	proxies, err := dao.NewQuery(ctx).ListFRPClientProxies(owner, "client")
	require.NoError(t, err)
	require.Len(t, proxies, 1)
	filter.FrpClientProxyId = proxies[0].FRPClientProxyID
	response, err = frpserver.GetFRPTraffic(ctx, filter)
	require.NoError(t, err)
	require.Len(t, response.Samples, 1, "typed proxy filter includes FRP user prefix")
	_, err = frpproxy.UpdateFRPClientProxy(ctx, &pb.UpdateFRPClientProxyRequest{FrpClientId: "client", FrpClientProxyId: proxies[0].FRPClientProxyID, ExpectedVersion: 2, Stopped: proto.Bool(true)})
	require.NoError(t, err)
	filter.FrpClientProxyId = ""
	response, err = frpserver.GetFRPTraffic(ctx, filter)
	require.NoError(t, err)
	require.Len(t, response.Samples, 1, "stopped proxies retain historical client traffic")
	filter.FrpClientProxyId = proxies[0].FRPClientProxyID
	filter.ProxyName = "missing"
	response, err = frpserver.GetFRPTraffic(ctx, filter)
	require.NoError(t, err)
	require.Empty(t, response.Samples)
	filter.FrpClientId = ""
	_, err = frpserver.GetFRPTraffic(ctx, filter)
	require.Error(t, err, "proxy filter requires an owned parent client")
	filter.FrpClientId = "client"
	require.NoError(t, ctx.GetApp().GetDBManager().GetDefaultDB().Model(&models.FRPClient{}).Where("frp_client_id = ?", "client").Update("owner_user_id", 99).Error)
	_, err = frpserver.GetFRPTraffic(ctx, filter)
	require.Error(t, err, "server ownership does not grant access to another user's client")
	require.NoError(t, ctx.GetApp().GetDBManager().GetDefaultDB().Model(&models.FRPServer{}).Where("frp_server_id = ?", "frps").Update("owner_user_id", 99).Error)
	_, err = frpserver.ReportFRPTraffic(ctx, req)
	require.Error(t, err)
	_, err = frpserver.GetFRPTraffic(ctx, &pb.GetFRPTrafficRequest{FrpServerId: "frps"})
	require.Error(t, err)
}

func TestTrafficWriteFailureLeavesCoreUsable(t *testing.T) {
	// 1. 准备可上报的核心库网关，再关闭统计库。
	ctx, owner := frptest.NewContext(t, &frptest.NotificationStream{Sent: make(chan *pb.MasterMessage, 10)})
	ctx.GetApp().SetFRPServerRuntimeCache(frps.NewFRPServerRuntimeCache(ctx.GetApp().GetControlConnections()))
	server := &models.FRPServer{
		FRPServerID: "frps", Name: "frps", AgentID: proto.String("a1"),
		ConfigMode: models.FRPConfigModeRaw, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_TOML,
		DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING,
	}
	require.NoError(t, dao.NewMutation(ctx).CreateFRPServer(owner, server))
	pool, err := ctx.GetApp().GetDBManager().GetLogDB().DB()
	require.NoError(t, err)
	require.NoError(t, pool.Close())

	// 2. 验证上报和历史查询的错误，以及核心网关读取。
	response, err := frpserver.ReportFRPTraffic(ctx, &pb.ReportFRPTrafficRequest{
		Base: &pb.AgentBase{AgentId: "a1", Secret: "secret"}, SessionId: "session",
		FrpServerId: server.FRPServerID, ProcessId: uuid.NewString(), Sequence: 1,
		Samples: []*pb.FRPTrafficSample{{ProxyName: "web", ProxyType: "tcp", Day: time.Now().UTC().Format(time.DateOnly), TrafficIn: 10}},
	})
	require.ErrorContains(t, err, "database is closed")
	require.Nil(t, response)
	_, err = frpserver.GetFRPTraffic(ctx, &pb.GetFRPTrafficRequest{FrpServerId: server.FRPServerID})
	require.ErrorContains(t, err, "database is closed")
	got, err := dao.NewQuery(ctx).GetFRPServer(owner, server.FRPServerID)
	require.NoError(t, err)
	require.Equal(t, server.FRPServerID, got.FRPServerID)
}
