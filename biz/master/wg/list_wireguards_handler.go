package wg

import (
	"errors"
	"time"

	"github.com/VaalaCat/frp-panel/common"
	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/VaalaCat/frp-panel/services/geoip"
	"github.com/samber/lo"
)

// ListWireGuards 分页读取获准访问的接口并补充运行摘要和 External 位置。
func ListWireGuards(ctx *app.Context, req *pb.ListWireGuardsRequest) (*pb.ListWireGuardsResponse, error) {
	// 1. 按账户和筛选条件读取接口及总数。
	userInfo := common.GetUserInfo(ctx)
	if !userInfo.Valid() {
		return nil, errors.New("invalid user")
	}
	page, pageSize := int(req.GetPage()), int(req.GetPageSize())
	keyword := req.GetKeyword()
	filter := &models.WireGuardEntity{}
	if cid := req.GetAgentId(); len(cid) > 0 {
		filter.AgentID = &cid
	}
	// proto 的 network_id 是 string，但模型为 uint；此处仅在非空时参与过滤，解析失败则忽略
	if nid := req.GetNetworkId(); nid > 0 {
		filter.NetworkID = uint(nid)
	}
	list, err := dao.NewQuery(ctx).ListWireGuardsWithFilters(userInfo, page, pageSize, filter, keyword)
	if err != nil {
		return nil, err
	}
	total, err := dao.NewQuery(ctx).CountWireGuardsWithFilters(userInfo, filter, keyword)
	if err != nil {
		return nil, err
	}
	// 2. 按网络分组，供 External 配置过期提示使用。跨网络列表中每个 external 行的
	// conf_stale 只看当前结果集里同网络成员的 UpdatedAt——受分页裁剪影响时是保守近似
	// (漏报最坏情况仍可由 GenExternalDeviceConf 的权威计算兜底,误报也只是提醒用户重导一次)。
	byNetwork := make(map[uint][]*models.WireGuard, len(list))
	for _, item := range list {
		byNetwork[item.NetworkID] = append(byNetwork[item.NetworkID], item)
	}
	// 3. 托管接口读取运行摘要，External 从接入点观测到的地址定位。
	resolver := ctx.GetApp().GetGeoIPResolver()
	topology := ctx.GetApp().GetNetworkTopologyCache()
	resp := lo.Map(list, func(item *models.WireGuard, _ int) *pb.WireGuardConfig {
		cfg := item.ToPB()
		if item.MemberKind == defs.WGMemberExternal {
			cfg.ConfStale = externalConfStale(item, byNetwork[item.NetworkID])
			if resolver != nil {
				peer := externalRuntimePeer(topology, item)
				if ip := geoip.ParseRemoteIP(peer.GetEndpoint()); ip.IsValid() {
					cfg.Location = resolver.Lookup(ip.String())
				}
			}
		} else {
			cfg.RuntimeSummary = CurrentWireGuardRuntimeSummary(ctx, uint(item.ID), item.AgentIDOrEmpty(), time.Now())
		}
		return cfg
	})
	return &pb.ListWireGuardsResponse{
		Status: &pb.Status{
			Code:    pb.RespCode_RESP_CODE_SUCCESS,
			Message: "success",
		},
		WireguardConfigs: resp,
		Total:            lo.ToPtr(int32(total)),
	}, nil
}

// CurrentWireGuardRuntimeSummary 读取已授权接口在当前控制会话中的近期运行摘要。
func CurrentWireGuardRuntimeSummary(ctx *app.Context, interfaceID uint, agentID string, now time.Time) *pb.WireGuardRuntimeSummary {
	// 1. 读取节点连接和接口摘要。
	connections := ctx.GetApp().GetControlConnections()
	cache := ctx.GetApp().GetNetworkTopologyCache()
	if connections == nil || cache == nil || connections.Get(agentID) == nil {
		return nil
	}
	summary := cache.GetRuntimeSummary(interfaceID)
	if summary == nil {
		return nil
	}
	reportedAt := time.UnixMilli(summary.GetReportedAtMs())
	connectedAt, ok := connections.ConnectTime(agentID)
	// 2. 检查摘要的接收时间和当前会话的起始时间。
	if !ok || reportedAt.Before(connectedAt) || now.Sub(reportedAt) > 2*defs.ReportWireGuardRuntimeInfoDuration {
		return nil
	}
	return summary
}
