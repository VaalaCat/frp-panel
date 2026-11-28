package agent

import (
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/VaalaCat/frp-panel/services/geoip"
)

// FillAgentLocations 为已授权节点补充位置，内网节点可使用获准读取的通告端点。
func FillAgentLocations(ctx *app.Context, user models.UserInfo, agents []*pb.AgentInfo) {
	// 1. 批量读取内网节点的通告端点，失败时继续使用控制 IP。
	var agentIDs []string
	for _, info := range agents {
		if geoip.NeedsAdvertisedEndpoint(info.GetRemoteIp()) {
			agentIDs = append(agentIDs, info.GetAgentId())
		}
	}
	endpoints, err := dao.NewQuery(ctx).GetAgentAdvertisedEndpoints(user, agentIDs)
	if err != nil {
		ctx.Logger().WithError(err).Warn("cannot load agent advertised endpoints for GeoIP")
	}

	// 2. 填充位置，保留客户端可见的原始控制 IP。
	resolver := ctx.GetApp().GetGeoIPResolver()
	for _, info := range agents {
		info.Location = geoip.ResolveAgentLocation(resolver, info.GetRemoteIp(), endpoints[info.GetAgentId()])
	}
}
