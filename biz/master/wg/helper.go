package wg

import (
	"errors"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/wg"
	"github.com/samber/lo"
)

// validateMemberAgentID 按 MemberKind 校验归属：managed 成员必须绑定 Agent，
// external 成员使用独立 WireGuard 配置，不绑定 Agent。
// CreateWireGuard 传 cfg 自身的 MemberKind(用户提交的创建意图,权威);UpdateWireGuard 传
// DB 里 existing 的 MemberKind——不能信任请求里可能被伪造的 member_kind 字段
// (见 TestUpdateExternalDevice_WhitelistFieldsOnly 覆盖的攻击面)。
func validateMemberAgentID(memberKind, agentID string) error {
	isExternal := memberKind == defs.WGMemberExternal
	hasAgentID := agentID != ""
	if isExternal && hasAgentID {
		return errors.New("external member must not set agent_id")
	}
	if !isExternal && !hasAgentID {
		return errors.New("managed member requires agent_id")
	}
	return nil
}

// buildRoutingPolicy 统一构造 policy：ACL + relay 能力注入。
// networkPeers 为空时跳过 ACL 加载（避免越界访问 networkPeers[0]），返回一个不带 ACL 限制的 policy——
// 调用方在 peers 为空时通常也不会真正走到 plan 逻辑（PlanAllowedIPsWithState 对空 peers 直接返回空结果）。
func buildRoutingPolicy(ctx *app.Context, networkPeers []*models.WireGuard) wg.RoutingPolicy {
	topoCache := ctx.GetApp().GetNetworkTopologyCache()

	var acl *wg.ACL
	if len(networkPeers) > 0 && networkPeers[0] != nil && networkPeers[0].Network != nil {
		acl = wg.NewACL().LoadFromPB(networkPeers[0].Network.ACL.Data)
	} else {
		acl = wg.NewACL()
	}

	pol := wg.DefaultRoutingPolicy(acl, topoCache, ctx.GetApp().GetControlConnections())
	pol.RelayCapable = topoCache.GetRelayCapable

	if len(networkPeers) > 0 && networkPeers[0] != nil && networkPeers[0].Network != nil {
		wg.ApplyPolicyOverride(&pol, networkPeers[0].Network.RoutingPolicyOverride.Data())
	}

	return pol
}

func adjsToPB(resp map[uint][]wg.Edge) map[uint32]*pb.WireGuardLinks {
	adjs := make(map[uint32]*pb.WireGuardLinks)
	for id, peerConfigs := range resp {
		adjs[uint32(id)] = &pb.WireGuardLinks{
			Links: lo.Map(peerConfigs, func(e wg.Edge, _ int) *pb.WireGuardLink {
				v := e.ToPB()
				v.FromWireguardId = uint32(uint(id))
				return v
			}),
		}
	}

	for id, links := range adjs {
		for _, link := range links.GetLinks() {
			toWireguardEdges, ok := adjs[uint32(link.GetToWireguardId())]
			if ok {
				for _, edge := range toWireguardEdges.GetLinks() {
					if edge.GetToWireguardId() == uint32(uint(id)) {
						link.DownBandwidthMbps = edge.GetUpBandwidthMbps()
					}
				}
			}
		}
	}

	return adjs
}

// peerPublicKeyByWGID 从本 network 的 peers 列表推导 wgID -> wg 公钥的映射，供拓扑响应做速率标注用。
// 公钥经 WireGuardEntity.DerivePublicKey 派生（PublicKey 字段非空时直接用，否则由 PrivateKey 派生，
// 因此 external 无私钥的成员也能标注），一次请求只构建一次，避免在每条边的标注循环里重复 parse。
// 解析失败的 peer 直接跳过（拓扑图仍可展示，只是不标速率）。
func peerPublicKeyByWGID(networkPeers []*models.WireGuard) map[uint]string {
	m := make(map[uint]string, len(networkPeers))
	for _, p := range networkPeers {
		if p == nil {
			continue
		}
		key, err := p.DerivePublicKey()
		if err != nil {
			continue
		}
		m[p.ID] = key
	}
	return m
}

// peerConfigsToPBAdjs 将“真实下发给节点的路由表（PeerConfig.AllowedIps）”转换为拓扑展示所需的 Adjs。
//
// - routes: 直接使用 peerCfg.AllowedIps（这才是 WireGuard 实际使用的路由表）
// - latency/up/down: 尽量从 allEdges（buildAdjacency 的直连边指标）中补齐，仅用于展示
// - endpoint: 优先使用 peerCfg.Endpoint（与实际下发一致）
func peerConfigsToPBAdjs(peerCfgs map[uint][]*pb.WireGuardPeerConfig, allEdges map[uint][]wg.Edge) map[uint32]*pb.WireGuardLinks {
	adjs := make(map[uint32]*pb.WireGuardLinks, len(peerCfgs))

	for src, pcs := range peerCfgs {
		srcID := uint32(src)
		links := make([]*pb.WireGuardLink, 0, len(pcs))

		// 构建 toID -> edge 指标索引（仅用于展示 latency/up）
		edgePBByTo := make(map[uint32]*pb.WireGuardLink, 16)
		for _, e := range allEdges[src] {
			epb := e.ToPB()
			edgePBByTo[epb.GetToWireguardId()] = epb
		}

		for _, pc := range pcs {
			if pc == nil || pc.GetId() == 0 {
				continue
			}
			toID := pc.GetId()
			var latency uint32
			var up uint32
			if epb, ok := edgePBByTo[toID]; ok && epb != nil {
				latency = epb.GetLatencyMs()
				up = epb.GetUpBandwidthMbps()
			}

			links = append(links, &pb.WireGuardLink{
				FromWireguardId:   srcID,
				ToWireguardId:     toID,
				LatencyMs:         latency,
				UpBandwidthMbps:   up,
				DownBandwidthMbps: 0, // 下面统一填充
				Active:            true,
				ToEndpoint:        pc.GetEndpoint(),
				Routes:            pc.GetAllowedIps(),
			})
		}

		adjs[srcID] = &pb.WireGuardLinks{Links: links}
	}

	// 填充 down bandwidth（参考 adjsToPB 的做法：取反向边的 up）
	for id, links := range adjs {
		for _, link := range links.GetLinks() {
			toWireguardEdges, ok := adjs[uint32(link.GetToWireguardId())]
			if ok {
				for _, edge := range toWireguardEdges.GetLinks() {
					if edge.GetToWireguardId() == uint32(uint(id)) {
						link.DownBandwidthMbps = edge.GetUpBandwidthMbps()
					}
				}
			}
		}
	}

	return adjs
}
