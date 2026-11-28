package platform

import (
	"context"
	"net"
	"net/netip"
	"strings"
	"sync"
	"time"

	"github.com/VaalaCat/frp-panel/biz/master/agent"
	"github.com/VaalaCat/frp-panel/biz/master/frp/client"
	"github.com/VaalaCat/frp-panel/biz/master/frp/server"
	"github.com/VaalaCat/frp-panel/biz/master/wg"
	"github.com/VaalaCat/frp-panel/biz/master/worker"
	"github.com/VaalaCat/frp-panel/common"
	"github.com/VaalaCat/frp-panel/conf"
	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/VaalaCat/frp-panel/services/geoip"
	wgservice "github.com/VaalaCat/frp-panel/services/wg"
	"github.com/gin-gonic/gin"
)

// GetOverview 返回当前账户的资源配置和运行快照。
func GetOverview(application app.Application) gin.HandlerFunc {
	return func(c *gin.Context) {
		// 1. 组装账户运行快照。
		ctx := app.NewContext(c, application)
		response, err := getPlatformOverview(ctx, common.GetUserInfo(ctx), time.Now())

		// 2. 返回标准状态和快照数据。
		if err != nil {
			common.ErrResp(c, &pb.CommonResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_INVALID, Message: err.Error()}}, err.Error())
			return
		}
		response.Status = &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "ok"}
		common.OKResp(c, response)
	}
}

// getPlatformOverview 读取账户资源并补充节点位置、运行快照和在用链路。
func getPlatformOverview(ctx *app.Context, user models.UserInfo, capturedAt time.Time) (*pb.GetPlatformOverviewResponse, error) {
	// 1. 批量读取当前账户的资源配置。
	resources, err := dao.NewQuery(ctx).GetOverviewResources(user)
	if err != nil {
		return nil, err
	}

	response := resources.GetPlatformOverviewResponse

	// 2. 批量填充节点位置，用同一份节点窗口补齐最新值和时间桶。
	agent.FillAgentLocations(ctx, user, response.Agents)
	response.CapturedAtMs = capturedAt.UnixMilli()
	end := capturedAt.Truncate(overviewBucketDuration).UnixMilli()
	start := end - overviewLoadBucketCount*overviewBucketMs
	response.LoadSeries = make([]*pb.OverviewLoadBucket, overviewLoadBucketCount)
	for i := range response.LoadSeries {
		response.LoadSeries[i] = &pb.OverviewLoadBucket{BucketMs: start + int64(i)*overviewBucketMs}
	}
	visible := make(map[string]bool, len(response.Agents))
	connections := ctx.GetApp().GetControlConnections()
	metrics := ctx.GetApp().GetAgentMetricsCache()
	for _, agent := range response.Agents {
		visible[agent.GetAgentId()] = true
		if connections != nil {
			agent.Connection = connections.AgentConnection(agent.GetAgentId())
		}
		if metrics != nil {
			samples := metrics.Samples(agent.GetAgentId())
			if len(samples) > 0 {
				agent.LatestMetrics = samples[len(samples)-1]
				addOverviewNodeSamples(response.LoadSeries, samples, start, end)
			}
		}
	}

	// 3. 在内存中组装 FRP、Worker 和接口运行事实。
	for _, item := range response.Clients {
		item.Report = client.BuildRuntimeResponse(ctx, item.GetAgentId(), item.GetFrpClientId(), item.GetVersion())
		// 缓存 Get 已复制报告，裁去首页不使用的代理数组。
		if runtime := item.Report.GetRuntime(); runtime != nil {
			runtime.Proxies = nil
		}
	}
	for _, item := range response.Servers {
		item.Report = server.BuildRuntimeResponse(ctx, item.GetAgentId(), item.GetFrpServerId(), item.GetVersion())
	}
	for _, target := range resources.WorkerDeployments {
		if visible[target.AgentID] {
			response.WorkerDeployments = append(response.WorkerDeployments, &pb.OverviewWorkerDeployment{
				WorkerId: target.WorkerID,
				AgentId:  target.AgentID,
				Report:   worker.BuildRuntimeResponse(ctx, target.AgentID, target.WorkerID, target.Version),
			})
		}
	}
	for _, config := range resources.WireGuards {
		agentID := config.AgentIDOrEmpty()
		item := &pb.OverviewInterface{AgentId: agentID}
		if config.MemberKind != defs.WGMemberExternal && visible[agentID] {
			item.Summary = wg.CurrentWireGuardRuntimeSummary(ctx, uint(config.ID), agentID, capturedAt)
		}
		response.Interfaces = append(response.Interfaces, item)
	}
	// 4. 从当前路由快照汇总账户可见链路。
	response.WgLinks = wgservice.GetOverviewWGLinks(ctx.GetApp().GetRouteStateCache(), ctx.GetApp().GetNetworkTopologyCache(), resources.WireGuards, visible)
	response.MasterVersion = conf.GetVersion().GitVersion
	master := ctx.GetApp().GetConfig().Master
	response.MasterLocation = overviewMasterLocation(ctx.GetApp().GetGeoIPResolver(), master.RPCHost, master.APIHost)
	return response, nil
}

type masterHostIP struct {
	done chan struct{}
	addr netip.Addr
}

var masterHostIPs sync.Map // hostname → *masterHostIP

func overviewMasterLocation(resolver app.GeoIPResolver, rpcHost, apiHost string) *pb.GeoLocation {
	source := pb.GeoSource_GEO_SOURCE_LAN
	if resolver != nil {
		for _, configured := range []string{rpcHost, apiHost} {
			host := strings.TrimSpace(configured)
			if name, _, err := net.SplitHostPort(host); err == nil {
				host = name
			}
			host = strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
			ip := geoip.ParseRemoteIP(host)
			if !ip.IsValid() && host != "" && !strings.EqualFold(strings.TrimSuffix(host, "."), "localhost") {
				ip = resolveMasterHostIP(host, net.DefaultResolver.LookupNetIP)
			}
			if !ip.IsGlobalUnicast() {
				continue
			}
			location := resolver.Lookup(ip.String())
			switch location.GetSource() {
			case pb.GeoSource_GEO_SOURCE_GEOIP:
				return location
			case pb.GeoSource_GEO_SOURCE_UNSPECIFIED:
				source = pb.GeoSource_GEO_SOURCE_UNSPECIFIED
			}
		}
	}
	return &pb.GeoLocation{Source: source}
}

func resolveMasterHostIP(host string, lookup func(context.Context, string, string) ([]netip.Addr, error)) netip.Addr {
	entry, loaded := masterHostIPs.LoadOrStore(host, &masterHostIP{done: make(chan struct{})})
	result := entry.(*masterHostIP)
	if !loaded {
		go func() {
			defer close(result.done)
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			addresses, err := lookup(ctx, "ip", host)
			if err == nil && len(addresses) > 0 {
				result.addr = addresses[0].Unmap()
			}
		}()
		return netip.Addr{}
	}
	select {
	case <-result.done:
		return result.addr
	default:
		return netip.Addr{}
	}
}

const (
	overviewLoadBucketCount = 60
	overviewBucketDuration  = 30 * time.Second
	overviewBucketMs        = int64(overviewBucketDuration / time.Millisecond)
)

// addOverviewNodeSamples 选出指定节点在各桶最后收到的样本并累加数值。
func addOverviewNodeSamples(series []*pb.OverviewLoadBucket, samples []*pb.AgentMetricsSample, start, end int64) {
	// 1. 以 Master 接收时间定位桶，按队列接收顺序覆盖同桶的旧样本。
	var latest [overviewLoadBucketCount]*pb.AgentMetricsSample
	for _, sample := range samples {
		at := sample.GetReceivedAtMs()
		if at >= start && at < end {
			latest[(at-start)/overviewBucketMs] = sample
		}
	}

	// 2. 每个有样本的节点计数一次，各数值只累计本桶实际收到的字段。
	for i, sample := range latest {
		if sample == nil {
			continue
		}
		bucket := series[i]
		bucket.NodeCount++
		metrics := sample.GetMetrics()
		if metrics == nil {
			continue
		}
		if metrics.LogicalCpuCount != nil {
			cores := uint64(metrics.GetLogicalCpuCount())
			addOverviewValue(&bucket.CpuCoresTotal, &cores)
			if metrics.CpuPercent != nil {
				used := metrics.GetCpuPercent() * float64(cores) / 100
				addOverviewValue(&bucket.CpuCoresUsed, &used)
			}
		}
		addOverviewValue(&bucket.MemoryUsedBytes, metrics.MemoryUsedBytes)
		addOverviewValue(&bucket.MemoryTotalBytes, metrics.MemoryTotalBytes)
		addOverviewValue(&bucket.DiskUsedBytes, metrics.DiskUsedBytes)
		addOverviewValue(&bucket.DiskTotalBytes, metrics.DiskTotalBytes)
		addOverviewValue(&bucket.NetRxBytesPerSecond, metrics.NetRxBytesPerSecond)
		addOverviewValue(&bucket.NetTxBytesPerSecond, metrics.NetTxBytesPerSecond)
	}
}

// addOverviewValue 累加存在的字段，并保留实测零。
func addOverviewValue[T uint64 | float64](total **T, value *T) {
	if value == nil {
		return
	}
	sum := *value
	if *total != nil {
		sum += **total
	}
	*total = &sum
}
