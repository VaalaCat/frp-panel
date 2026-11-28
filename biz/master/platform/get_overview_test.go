package platform

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/netip"
	"testing"
	"time"

	frpclient "github.com/VaalaCat/frp-panel/biz/master/frp/client"
	frpserver "github.com/VaalaCat/frp-panel/biz/master/frp/server"
	"github.com/VaalaCat/frp-panel/conf"
	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/internal/testutil/frptest"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/frpc"
	"github.com/VaalaCat/frp-panel/services/frps"
	"github.com/VaalaCat/frp-panel/services/geoip"
	"github.com/VaalaCat/frp-panel/services/master"
	wgservice "github.com/VaalaCat/frp-panel/services/wg"
	"github.com/VaalaCat/frp-panel/services/workerd"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"gorm.io/gorm"
)

type agedServerRuntimeCache struct{ app.FRPServerRuntimeCache }

func (c agedServerRuntimeCache) Get(agentID, serverID string) *defs.FRPServerRuntimeRecord {
	record := c.FRPServerRuntimeCache.Get(agentID, serverID)
	record.ReceivedAt = time.Now().Add(-defs.FRPServerRuntimeStaleAfter)
	return record
}

func TestPlatformOverviewSnapshot(t *testing.T) {
	// 1. 创建在线节点、绑定资源和两份最新缓存。
	stream := &frptest.NotificationStream{}
	ctx, user := frptest.NewContext(t, stream)
	instance := ctx.GetApp()
	db := instance.GetDBManager().GetDefaultDB()
	require.NoError(t, db.AutoMigrate(&models.Network{}, &models.WireGuard{}))
	require.NoError(t, db.Create(&models.FRPClient{
		FRPClientID: "bound", Name: "bound", AgentID: proto.String("a1"), OwnerUserID: 1, TenantID: 1, Version: 2,
	}).Error)
	require.NoError(t, db.Create(&models.FRPClient{
		FRPClientID: "missing", Name: "missing", AgentID: proto.String("a1"), OwnerUserID: 1, TenantID: 1,
	}).Error)
	require.NoError(t, db.Create(&models.FRPClient{
		FRPClientID: "external", Name: "external", OwnerUserID: 1, TenantID: 1,
	}).Error)
	require.NoError(t, db.Create(&models.FRPServer{
		FRPServerID: "server", Name: "server", AgentID: proto.String("a1"), OwnerUserID: 1, TenantID: 1, Version: 3,
	}).Error)
	connections := instance.GetControlConnections()
	clientCache := frpc.NewFRPClientRuntimeCache(connections)
	serverCache := frps.NewFRPServerRuntimeCache(connections)
	instance.SetFRPClientRuntimeCache(clientCache)
	instance.SetFRPServerRuntimeCache(serverCache)
	proxies := make([]*pb.ProxyWorkingStatus, 100)
	for i := range proxies {
		proxies[i] = &pb.ProxyWorkingStatus{}
	}
	require.NoError(t, clientCache.Save("a1", "session", 1, &pb.FRPClientRuntimeInfo{
		FrpClientId: "bound", AppliedVersion: 2, Running: true, Proxies: proxies,
	}))
	require.NoError(t, serverCache.Save("a1", "session", 1, &pb.FRPServerRuntimeInfo{
		FrpServerId: "server", AppliedVersion: 3, Running: true,
	}))

	// 2. 比较概览与单资源响应，确认裁剪只影响概览。
	snapshot, err := getPlatformOverview(ctx, user, time.Now())
	require.NoError(t, err)
	require.Len(t, snapshot.Agents, 1)
	require.True(t, snapshot.Agents[0].Connection.Online)
	require.Len(t, snapshot.Clients, 3)
	clientReports := make(map[string]*pb.GetFRPClientRuntimeResponse)
	for _, item := range snapshot.Clients {
		clientReports[item.FrpClientId] = item.Report
	}
	bound := clientReports["bound"]
	require.Empty(t, bound.GetRuntime().GetProxies())
	detail, err := frpclient.GetFRPClientRuntime(ctx, &pb.GetFRPClientRuntimeRequest{FrpClientId: "bound"})
	require.NoError(t, err)
	require.Len(t, detail.GetRuntime().GetProxies(), len(proxies))
	detail.Runtime.Proxies = nil
	require.True(t, proto.Equal(detail, bound))
	require.Equal(t, pb.FRPRuntimeFreshness_FRP_RUNTIME_FRESHNESS_FRESH, bound.Freshness)
	require.True(t, clientReports["missing"].GetAgentConnection().GetOnline())
	require.Nil(t, clientReports["missing"].GetRuntime())
	require.Nil(t, clientReports["external"].GetAgentConnection())
	require.Nil(t, clientReports["external"].GetRuntime())
	serverDetail, err := frpserver.GetFRPServerRuntime(ctx, &pb.GetFRPServerRuntimeRequest{FrpServerId: "server"})
	require.NoError(t, err)
	require.Len(t, snapshot.Servers, 1)
	require.True(t, proto.Equal(serverDetail, snapshot.Servers[0].Report))

	// 3. 校验旧报告、会话切换与离线时的新鲜度。
	instance.SetFRPServerRuntimeCache(agedServerRuntimeCache{serverCache})
	snapshot, err = getPlatformOverview(ctx, user, time.Now())
	require.NoError(t, err)
	require.Equal(t, pb.FRPRuntimeFreshness_FRP_RUNTIME_FRESHNESS_STALE, snapshot.Servers[0].Report.Freshness)
	reconnected := defs.NewConnector("a1", "new-session", stream)
	t.Cleanup(func() { reconnected.Terminate(nil) })
	connections.Publish(reconnected)
	snapshot, err = getPlatformOverview(ctx, user, time.Now())
	require.NoError(t, err)
	for _, item := range snapshot.Clients {
		if item.FrpClientId == "bound" {
			require.Equal(t, "new-session", item.Report.GetAgentConnection().GetSessionId())
			require.Equal(t, pb.FRPRuntimeFreshness_FRP_RUNTIME_FRESHNESS_STALE, item.Report.GetFreshness())
		}
	}
	reconnected.Terminate(nil)
	snapshot, err = getPlatformOverview(ctx, user, time.Now())
	require.NoError(t, err)
	require.False(t, snapshot.Agents[0].Connection.Online)
	require.Equal(t, pb.FRPRuntimeFreshness_FRP_RUNTIME_FRESHNESS_STALE, snapshot.Servers[0].Report.Freshness)
}

func TestPlatformOverviewMetrics(t *testing.T) {
	stream := &frptest.NotificationStream{}
	ctx, user := frptest.NewContext(t, stream)
	instance := ctx.GetApp()
	db := instance.GetDBManager().GetDefaultDB()
	require.NoError(t, db.AutoMigrate(&models.Network{}, &models.WireGuard{}))
	cache := master.NewAgentMetricsCache(instance.GetControlConnections())
	instance.SetAgentMetricsCache(cache)
	frptest.AddAgent(t, ctx, user, "empty", stream)
	frptest.AddAgent(t, ctx, &models.UserEntity{TenantID: 1, UserID: 2}, "other-owner", stream)
	frptest.AddAgent(t, ctx, &models.UserEntity{TenantID: 2, UserID: 1}, "other-tenant", stream)
	for id, session := range map[string]string{"a1": "session", "other-owner": "session-other-owner", "other-tenant": "session-other-tenant"} {
		for seq := uint64(1); seq <= 2; seq++ {
			require.NoError(t, cache.Save(id, session, seq, &pb.AgentMetrics{SampledAtMs: int64(seq)}))
		}
	}
	snapshot, err := getPlatformOverview(ctx, user, time.Now())
	require.NoError(t, err)
	require.Equal(t, conf.GetVersion().GitVersion, snapshot.GetMasterVersion())
	require.Len(t, snapshot.GetAgents(), 2)
	byID := map[string]*pb.AgentInfo{}
	for _, info := range snapshot.GetAgents() {
		byID[info.GetAgentId()] = info
	}
	require.EqualValues(t, 2, byID["a1"].GetLatestMetrics().GetMetrics().GetSampledAtMs())
	require.Contains(t, byID, "empty")
	require.Nil(t, byID["empty"].GetLatestMetrics())
}

// overviewTestMetrics 提供按 Master 接收顺序固定的节点样本。
type overviewTestMetrics struct {
	app.AgentMetricsCache
	samples map[string][]*pb.AgentMetricsSample
	reads   map[string]int
}

func (c overviewTestMetrics) Samples(agentID string) []*pb.AgentMetricsSample {
	c.reads[agentID]++
	return c.samples[agentID]
}

func TestOverviewLoadSeries(t *testing.T) {
	ctx, user := frptest.NewContext(t, &frptest.NotificationStream{})
	instance := ctx.GetApp()
	db := instance.GetDBManager().GetDefaultDB()
	require.NoError(t, db.AutoMigrate(&models.Network{}, &models.WireGuard{}))
	frptest.AddAgent(t, ctx, user, "second", &frptest.NotificationStream{})
	instance.GetControlConnections().Get("second").Terminate(nil)
	frptest.AddAgent(t, ctx, &models.UserEntity{TenantID: 1, UserID: 2}, "other", &frptest.NotificationStream{})
	require.NoError(t, db.Omit("LastSeenAt").Create(&models.Agent{
		AgentID: "hidden", OwnerUserID: 1, TenantID: 1, Ephemeral: true, CreatedAt: time.Now().Add(-time.Hour),
	}).Error)

	end := (time.Now().UnixMilli() / 30_000) * 30_000
	start := end - 60*30_000
	sample := func(at int64, metrics *pb.AgentMetrics) *pb.AgentMetricsSample {
		metrics.SampledAtMs = end + 30_000
		return &pb.AgentMetricsSample{ReceivedAtMs: at, Metrics: metrics, SessionId: "old-session"}
	}
	first := &pb.AgentMetrics{
		CpuPercent: proto.Float64(100), LogicalCpuCount: proto.Uint32(2),
		MemoryUsedBytes: proto.Uint64(1), MemoryTotalBytes: proto.Uint64(4),
		DiskUsedBytes: proto.Uint64(3), DiskTotalBytes: proto.Uint64(5),
		NetRxBytesPerSecond: proto.Float64(0), NetTxBytesPerSecond: proto.Float64(2),
	}
	second := &pb.AgentMetrics{
		CpuPercent: proto.Float64(0), LogicalCpuCount: proto.Uint32(6),
		MemoryUsedBytes: proto.Uint64(0), MemoryTotalBytes: proto.Uint64(6),
		DiskTotalBytes: proto.Uint64(5), NetTxBytesPerSecond: proto.Float64(3),
	}
	cache := overviewTestMetrics{
		reads: map[string]int{},
		samples: map[string][]*pb.AgentMetricsSample{
			"a1": {
				sample(start-1, &pb.AgentMetrics{LogicalCpuCount: proto.Uint32(999)}),
				sample(start, first),
				sample(start+30_000, &pb.AgentMetrics{NetRxBytesPerSecond: proto.Float64(99)}),
				sample(start+59_999, &pb.AgentMetrics{LogicalCpuCount: proto.Uint32(2), NetTxBytesPerSecond: proto.Float64(0)}),
				sample(start+60_000, &pb.AgentMetrics{}),
				sample(end-1, &pb.AgentMetrics{CpuPercent: proto.Float64(0), LogicalCpuCount: proto.Uint32(2)}),
				sample(end, &pb.AgentMetrics{LogicalCpuCount: proto.Uint32(999)}),
			},
			"second": {sample(start, second)},
			"hidden": {sample(start, second)},
			"other":  {sample(start, second)},
		},
	}
	instance.SetAgentMetricsCache(cache)
	response, err := getPlatformOverview(ctx, user, time.UnixMilli(end+17))
	require.NoError(t, err)
	require.Equal(t, end+17, response.GetCapturedAtMs())
	require.Equal(t, map[string]int{"a1": 1, "second": 1}, cache.reads)
	require.Len(t, response.LoadSeries, 60)
	for i, bucket := range response.LoadSeries {
		require.Equal(t, start+int64(i)*30_000, bucket.GetBucketMs())
	}
	bucket := response.LoadSeries[0]
	require.EqualValues(t, 2, bucket.GetNodeCount())
	require.Equal(t, proto.Float64(2), bucket.CpuCoresUsed)
	require.Equal(t, proto.Uint64(8), bucket.CpuCoresTotal)
	require.Equal(t, proto.Uint64(1), bucket.MemoryUsedBytes)
	require.Equal(t, proto.Uint64(10), bucket.MemoryTotalBytes)
	require.Equal(t, proto.Uint64(3), bucket.DiskUsedBytes)
	require.Equal(t, proto.Uint64(10), bucket.DiskTotalBytes)
	require.Equal(t, proto.Float64(0), bucket.NetRxBytesPerSecond)
	require.Equal(t, proto.Float64(5), bucket.NetTxBytesPerSecond)
	want := []*pb.OverviewLoadBucket{
		{BucketMs: start + 30_000, NodeCount: 1, CpuCoresTotal: proto.Uint64(2), NetTxBytesPerSecond: proto.Float64(0)},
		{BucketMs: start + 60_000, NodeCount: 1},
		{BucketMs: start + 90_000},
	}
	for i, expected := range want {
		require.True(t, proto.Equal(expected, response.LoadSeries[i+1]), "%v", response.LoadSeries[i+1])
	}
	require.Equal(t, proto.Float64(0), response.LoadSeries[59].CpuCoresUsed)
	require.Equal(t, proto.Uint64(2), response.LoadSeries[59].CpuCoresTotal)
}

func TestOverviewLoadSeriesSize(t *testing.T) {
	stream := &frptest.NotificationStream{}
	ctx, user := frptest.NewContext(t, stream)
	instance := ctx.GetApp()
	require.NoError(t, instance.GetDBManager().GetDefaultDB().AutoMigrate(&models.Network{}, &models.WireGuard{}))
	end := (time.Now().UnixMilli() / 30_000) * 30_000
	cache := overviewTestMetrics{reads: map[string]int{}, samples: map[string][]*pb.AgentMetricsSample{}}
	metrics := &pb.AgentMetrics{
		CpuPercent: proto.Float64(50), LogicalCpuCount: proto.Uint32(8),
		MemoryUsedBytes: proto.Uint64(8 << 30), MemoryTotalBytes: proto.Uint64(16 << 30),
		DiskUsedBytes: proto.Uint64(100 << 30), DiskTotalBytes: proto.Uint64(200 << 30),
		NetRxBytesPerSecond: proto.Float64(200), NetTxBytesPerSecond: proto.Float64(300),
	}
	for i := range 50 {
		id := "a1"
		if i > 0 {
			id = fmt.Sprintf("node-%02d", i)
			frptest.AddAgent(t, ctx, user, id, stream)
		}
		for bucket := range 60 {
			cache.samples[id] = append(cache.samples[id], &pb.AgentMetricsSample{
				ReceivedAtMs: end - int64(60-bucket)*30_000, Metrics: metrics,
			})
		}
	}
	instance.SetAgentMetricsCache(cache)
	response, err := getPlatformOverview(ctx, user, time.UnixMilli(end))
	require.NoError(t, err)
	require.Len(t, response.GetAgents(), 50)
	for _, node := range response.GetAgents() {
		require.NotEmpty(t, node.GetName())
		require.Equal(t, end-30_000, node.GetLatestMetrics().GetReceivedAtMs())
		require.Equal(t, 1, cache.reads[node.GetAgentId()])
	}
	require.Len(t, response.GetLoadSeries(), 60)
	require.EqualValues(t, 50, response.GetLoadSeries()[59].GetNodeCount())
	fullSize := proto.Size(response)
	response.LoadSeries = nil
	delta := fullSize - proto.Size(response)
	t.Logf("50×60 样本，60 桶合计 protobuf 增量 %d B，快照 %d B", delta, fullSize)
	require.Greater(t, delta, 3*1024)
	require.Less(t, delta, 5*1024)
}

func TestPlatformOverviewComponentFacts(t *testing.T) {
	// 1. 准备有部署、未部署和草稿 Worker，以及当前、旧会话和外部接口。
	stream := &frptest.NotificationStream{}
	ctx, user := frptest.NewContext(t, stream)
	instance := ctx.GetApp()
	db := instance.GetDBManager().GetDefaultDB()
	require.NoError(t, db.AutoMigrate(&models.Network{}, &models.WireGuard{}))
	frptest.AddAgent(t, ctx, user, "second", stream)
	require.NoError(t, db.Omit("LastSeenAt").Create(&models.Agent{
		AgentID: "hidden", OwnerUserID: 1, TenantID: 1, Ephemeral: true, CreatedAt: time.Now().Add(-time.Hour),
	}).Error)

	workers := []models.Worker{
		{WorkerEntity: &models.WorkerEntity{ID: "deployed", UserId: 1, TenantId: 1, Code: "worker source"}, Version: 2},
		{WorkerEntity: &models.WorkerEntity{ID: "undeployed", UserId: 1, TenantId: 1}, Version: 1},
		{WorkerEntity: &models.WorkerEntity{ID: "draft", UserId: 1, TenantId: 1}},
		{WorkerEntity: &models.WorkerEntity{ID: "other", UserId: 2, TenantId: 1}, Version: 1},
	}
	require.NoError(t, db.Create(&workers).Error)
	for _, i := range []int{0, 2, 3} {
		require.NoError(t, db.Model(&workers[i]).Association("Agents").Append(
			&models.Agent{AgentID: "a1"}, &models.Agent{AgentID: "second"}, &models.Agent{AgentID: "hidden"},
		))
	}
	workerCache := workerd.NewWorkerRuntimeCache(instance.GetControlConnections())
	instance.SetWorkerRuntimeCache(workerCache)
	require.NoError(t, workerCache.Save("a1", "session", 1, &pb.WorkerRuntimeInfo{
		WorkerId: "deployed", AttemptedVersion: 2, AppliedVersion: 2, Running: true,
	}))

	network := &models.Network{NetworkEntity: &models.NetworkEntity{UserId: 1, TenantId: 1}}
	require.NoError(t, db.Create(network).Error)
	topology := wgservice.NewNetworkTopologyCache()
	instance.SetNetworkTopologyCache(topology)
	connectedAt, connected := instance.GetControlConnections().ConnectTime("a1")
	require.True(t, connected)
	for i, config := range []struct {
		kind    string
		agentID *string
		at      time.Time
	}{
		{defs.WGMemberManaged, proto.String("a1"), connectedAt.Add(time.Second)},
		{defs.WGMemberManaged, proto.String("a1"), connectedAt.Add(-time.Second)},
		{defs.WGMemberExternal, nil, connectedAt.Add(time.Second)},
		{defs.WGMemberManaged, proto.String("hidden"), connectedAt.Add(time.Second)},
	} {
		name := fmt.Sprintf("wg%d", i)
		device := &models.WireGuard{WireGuardEntity: &models.WireGuardEntity{
			UUID: name, Name: name, DisplayName: name, LocalAddress: fmt.Sprintf("10.0.0.%d/24", i+1),
			NetworkID: network.ID, UserId: 1, TenantId: 1, AgentID: config.agentID,
			MemberKind: config.kind, ListenPort: uint32(3000 + i), WsListenPort: uint32(4000 + i),
		}}
		require.NoError(t, db.Create(device).Error)
		topology.SetRuntimeInfoAt(uint(device.ID), &pb.WGDeviceRuntimeInfo{}, config.at)
	}

	// 2. 核对配置分母、可见部署及当前会话摘要。
	response, err := getPlatformOverview(ctx, user, connectedAt.Add(2*time.Second))
	require.NoError(t, err)
	require.EqualValues(t, 2, response.GetWorkerCount())
	require.Len(t, response.GetWorkerDeployments(), 2)
	for _, item := range response.GetWorkerDeployments() {
		require.Equal(t, "deployed", item.GetWorkerId())
		require.EqualValues(t, 2, item.GetReport().GetTargetVersion())
		if item.GetAgentId() == "a1" {
			require.Equal(t, pb.WorkerRuntimeFreshness_WORKER_RUNTIME_FRESHNESS_FRESH, item.GetReport().GetFreshness())
			require.True(t, item.GetReport().GetRuntime().GetRunning())
		} else {
			require.Equal(t, "second", item.GetAgentId())
			require.Nil(t, item.GetReport().GetRuntime())
		}
	}
	require.EqualValues(t, 4, response.GetInterfaceCount())
	require.Len(t, response.GetInterfaces(), 4)
	var running int
	for _, item := range response.GetInterfaces() {
		if item.GetSummary().GetRunning() {
			require.Equal(t, "a1", item.GetAgentId())
			running++
		}
	}
	require.Equal(t, 1, running)
}

type overviewGeoIP struct{}

func (overviewGeoIP) Lookup(ip string) *pb.GeoLocation {
	return &pb.GeoLocation{
		Source: pb.GeoSource_GEO_SOURCE_GEOIP,
		City:   ip,
	}
}

func TestPlatformOverviewAgentLocation(t *testing.T) {
	ctx, user := frptest.NewContext(t, &frptest.NotificationStream{})
	instance := ctx.GetApp()
	instance.SetGeoIPResolver(overviewGeoIP{})
	db := instance.GetDBManager().GetDefaultDB()
	require.NoError(t, db.AutoMigrate(&models.Network{}, &models.WireGuard{}, &models.Endpoint{}))
	controlIP := "10.0.0.1"
	require.NoError(t, db.Model(&models.Agent{}).Where("agent_id = ?", "a1").UpdateColumn("last_remote_ip", controlIP).Error)
	network := &models.Network{NetworkEntity: &models.NetworkEntity{
		TenantId: 1,
		UserId:   1,
	}}
	require.NoError(t, db.Create(network).Error)
	device := &models.WireGuard{WireGuardEntity: &models.WireGuardEntity{
		TenantId:  1,
		UserId:    1,
		AgentID:   proto.String("a1"),
		NetworkID: network.ID,
	}}
	require.NoError(t, db.Create(device).Error)
	addEndpoint := func(host string, tenant, owner int) *models.Endpoint {
		t.Helper()
		endpoint := &models.Endpoint{EndpointEntity: &models.EndpointEntity{
			UUID:        host,
			Host:        host,
			TenantID:    tenant,
			UserID:      owner,
			AgentID:     "a1",
			WireGuardID: &device.ID,
		}}
		require.NoError(t, db.Create(endpoint).Error)
		return endpoint
	}
	addEndpoint("1.1.1.1", 2, 1)
	addEndpoint("8.8.8.8", 1, 2)
	require.NoError(t, db.Delete(addEndpoint("8.8.4.4", 1, 1)).Error)

	queries := 0
	failEndpoints := false
	require.NoError(t, db.Callback().Query().Before("gorm:query").Register("test:overview_endpoints", func(tx *gorm.DB) {
		if tx.Statement.Table == "endpoints" {
			queries++
			if failEndpoints {
				_ = tx.AddError(errors.New("endpoints unavailable"))
			}
		}
	}))
	check := func(source pb.GeoSource, city string) {
		t.Helper()
		queries = 0
		resp, err := getPlatformOverview(ctx, user, time.Now())
		require.NoError(t, err)
		require.Equal(t, 1, queries)
		require.Len(t, resp.GetAgents(), 1)
		require.True(t, resp.GetAgents()[0].GetConnection().GetOnline())
		require.Equal(t, controlIP, resp.GetAgents()[0].GetRemoteIp())
		require.Equal(t, source, resp.GetAgents()[0].GetLocation().GetSource())
		require.Equal(t, city, resp.GetAgents()[0].GetLocation().GetCity())
		require.EqualValues(t, 1, resp.GetNetworkCount())
		require.EqualValues(t, 1, resp.GetInterfaceCount())
		require.Len(t, resp.GetInterfaces(), 1)
		require.Equal(t, "a1", resp.GetInterfaces()[0].GetAgentId())
	}

	check(pb.GeoSource_GEO_SOURCE_LAN, "")
	addEndpoint("9.9.9.9", 1, 1)
	addEndpoint("1.0.0.1", 1, 1)
	check(pb.GeoSource_GEO_SOURCE_GEOIP, "9.9.9.9")
	failEndpoints = true
	check(pb.GeoSource_GEO_SOURCE_LAN, "")
}

type overviewRouteReads struct {
	app.RouteStateCache
	snapshotReads map[uint]int
	lockCalls     int
}

func (c *overviewRouteReads) GetNetworkSnapshot(networkID uint) (any, bool) {
	c.snapshotReads[networkID]++
	return c.RouteStateCache.GetNetworkSnapshot(networkID)
}

func (c *overviewRouteReads) WithLock(networkID uint, fn func(any) (any, error)) (any, error) {
	c.lockCalls++
	return c.RouteStateCache.WithLock(networkID, fn)
}

type overviewLatencyReads struct {
	app.NetworkTopologyCache
	values map[wgservice.EdgeKey]uint32
	reads  []wgservice.EdgeKey
}

func (c *overviewLatencyReads) GetLatencyMs(from, to uint) (uint32, bool) {
	edge := wgservice.EdgeKey{
		From: from,
		To:   to,
	}
	c.reads = append(c.reads, edge)
	ms, ok := c.values[edge]
	return ms, ok
}

func TestPlatformOverviewWGLinks(t *testing.T) {
	stream := &frptest.NotificationStream{}
	ctx, user := frptest.NewContext(t, stream)
	instance := ctx.GetApp()
	db := instance.GetDBManager().GetDefaultDB()
	require.NoError(t, db.AutoMigrate(&models.Network{}, &models.WireGuard{}))
	frptest.AddAgent(t, ctx, user, "second", stream)
	frptest.AddAgent(t, ctx, user, "third", stream)
	frptest.AddAgent(t, ctx, user, "fourth", stream)

	// 1. 准备两个网络，覆盖重复接口、自环和不可见接口。
	for i, name := range []string{"first", "second"} {
		require.NoError(t, db.Create(&models.Network{
			Model: gorm.Model{ID: uint(i + 1)},
			NetworkEntity: &models.NetworkEntity{
				Name:     name,
				UserId:   1,
				TenantId: 1,
			},
		}).Error)
	}
	for _, fixture := range []struct {
		id      uint
		network uint
		agent   string
		kind    string
	}{
		{
			id:      1,
			network: 1,
			agent:   "second",
		},
		{
			id:      2,
			network: 1,
			agent:   "a1",
		},
		{
			id:      3,
			network: 1,
			agent:   "a1",
		},
		{
			id:      4,
			network: 1,
			agent:   "third",
		},
		{
			id:      5,
			network: 1,
			agent:   "fourth",
			kind:    defs.WGMemberExternal,
		},
		{
			id:      6,
			network: 1,
			agent:   "hidden",
		},
		{
			id:      7,
			network: 2,
			agent:   "a1",
		},
		{
			id:      8,
			network: 2,
			agent:   "second",
		},
	} {
		name := fmt.Sprintf("wg%d", fixture.id)
		require.NoError(t, db.Create(&models.WireGuard{
			Model: gorm.Model{ID: fixture.id},
			WireGuardEntity: &models.WireGuardEntity{
				UUID:         name,
				Name:         name,
				DisplayName:  name,
				LocalAddress: fmt.Sprintf("10.0.0.%d/32", fixture.id),
				AgentID:      proto.String(fixture.agent),
				NetworkID:    fixture.network,
				MemberKind:   fixture.kind,
				ListenPort:   uint32(51000 + fixture.id),
				WsListenPort: uint32(52000 + fixture.id),
				UserId:       1,
				TenantId:     1,
			},
		}).Error)
	}

	// 2. 发布路由快照并记录首页对缓存的调用。
	edge := wgservice.NormalizeEdgeKey
	cache := wgservice.NewRouteStateCache()
	for network, edges := range map[uint]map[wgservice.EdgeKey]struct{}{
		1: {
			edge(1, 2):  {},
			edge(1, 3):  {},
			edge(2, 4):  {},
			edge(1, 4):  {},
			edge(2, 3):  {},
			edge(4, 5):  {},
			edge(1, 6):  {},
			edge(2, 99): {},
		},
		2: {edge(7, 8): {}},
	} {
		_, err := cache.WithLock(network, func(any) (any, error) { return &wgservice.RouteState{UsedEdges: edges}, nil })
		require.NoError(t, err)
	}
	routes := &overviewRouteReads{
		RouteStateCache: cache,
		snapshotReads:   map[uint]int{},
	}
	var events int
	routes.OnChange(func(any) { events++ })
	instance.SetRouteStateCache(routes)
	topology := &overviewLatencyReads{
		NetworkTopologyCache: wgservice.NewNetworkTopologyCache(),
		values: map[wgservice.EdgeKey]uint32{
			edge(1, 2): 19,
			edge(1, 3): 71,
			edge(2, 4): math.MaxUint32,
			edge(7, 8): 35,
		},
	}
	instance.SetNetworkTopologyCache(topology)

	// 3. 验证边排序、RTT 状态和纯读路径。
	resp, err := getPlatformOverview(ctx, user, time.Now())
	require.NoError(t, err)
	want := []*pb.OverviewWGLink{
		{
			NetworkId:   1,
			FromAgentId: "a1",
			ToAgentId:   "second",
			LatencyMs:   19,
			Direct:      true,
		},
		{
			NetworkId:   1,
			FromAgentId: "a1",
			ToAgentId:   "third",
			Unreachable: true,
			Direct:      true,
		},
		{
			NetworkId:   1,
			FromAgentId: "second",
			ToAgentId:   "third",
			Direct:      true,
		},
		{
			NetworkId:   2,
			FromAgentId: "a1",
			ToAgentId:   "second",
			LatencyMs:   35,
			Direct:      true,
		},
	}
	require.Len(t, resp.GetWgLinks(), len(want))
	for i, link := range resp.GetWgLinks() {
		require.True(t, proto.Equal(want[i], link), "want %v, got %v", want[i], link)
	}
	require.Equal(t, map[uint]int{1: 1, 2: 1}, routes.snapshotReads)
	require.ElementsMatch(t, []wgservice.EdgeKey{edge(1, 2), edge(2, 4), edge(1, 4), edge(7, 8)}, topology.reads)
	require.Zero(t, routes.lockCalls)
	require.Zero(t, events)
}

type overviewGeoLookup func(string) *pb.GeoLocation

func (lookup overviewGeoLookup) Lookup(ip string) *pb.GeoLocation { return lookup(ip) }

func TestOverviewMasterLocation(t *testing.T) {
	db := geoip.NewResolver("", "", "")
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	resolver := overviewGeoLookup(func(ip string) *pb.GeoLocation {
		if ip == "9.9.9.9" {
			return &pb.GeoLocation{}
		}
		return db.Lookup(ip)
	})
	for _, test := range []struct {
		name, rpc, api string
		want           pb.GeoSource
	}{
		{"RPC public IP", "8.8.8.8:443", "1.1.1.1", pb.GeoSource_GEO_SOURCE_GEOIP},
		{"API public IPv6 fallback", "127.0.0.1", "[2001:4860:4860::8888]:443", pb.GeoSource_GEO_SOURCE_GEOIP},
		{"private and loopback", "192.168.1.1", "[::1]", pb.GeoSource_GEO_SOURCE_LAN},
		{"empty and local hostname", "", "localhost", pb.GeoSource_GEO_SOURCE_LAN},
		{"unconfigured", "", "", pb.GeoSource_GEO_SOURCE_LAN},
		{"wildcard listener", "0.0.0.0", "[::]:443", pb.GeoSource_GEO_SOURCE_LAN},
		{"public lookup misses", "9.9.9.9", "127.0.0.1", pb.GeoSource_GEO_SOURCE_UNSPECIFIED},
		{"public miss uses API location", "9.9.9.9", "8.8.8.8", pb.GeoSource_GEO_SOURCE_GEOIP},
	} {
		t.Run(test.name, func(t *testing.T) {
			location := overviewMasterLocation(resolver, test.rpc, test.api)
			require.Equal(t, test.want, location.GetSource())
			if test.want == pb.GeoSource_GEO_SOURCE_GEOIP {
				require.NotEmpty(t, location.GetCountry())
			}
		})
	}
}

func TestResolveMasterHostIPCachesInBackground(t *testing.T) {
	host := "overview-test.example"
	t.Cleanup(func() { masterHostIPs.Delete(host) })
	addrs := []netip.Addr{netip.MustParseAddr("8.8.8.8"), netip.MustParseAddr("1.1.1.1")}
	started := make(chan struct{}, 2)
	release := make(chan struct{})
	lookup := func(ctx context.Context, _, _ string) ([]netip.Addr, error) {
		started <- struct{}{}
		select {
		case <-release:
			return addrs, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}

	require.False(t, resolveMasterHostIP(host, lookup).IsValid())
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("background lookup did not start")
	}
	require.False(t, resolveMasterHostIP(host, lookup).IsValid())
	close(release)
	require.Eventually(t, func() bool {
		return resolveMasterHostIP(host, lookup) == addrs[0]
	}, time.Second, time.Millisecond)
	require.Empty(t, started)
}
