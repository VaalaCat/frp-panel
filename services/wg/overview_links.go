package wg

import (
	"cmp"
	"slices"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
)

type overviewWGLinkKey struct {
	networkID uint
	fromAgent string
	toAgent   string
}

// GetOverviewWGLinks 从路由快照筛选可见的在用边，去重排序后附上 RTT。
func GetOverviewWGLinks(routes app.RouteStateCache, topology app.NetworkTopologyCache, interfaces []models.WireGuard, visibleAgents map[string]bool) []*pb.OverviewWGLink {
	// 1. 按网络建立接口到可见托管节点的索引。
	if routes == nil {
		return nil
	}
	byNetwork := make(map[uint]map[uint]string)
	for _, device := range interfaces {
		if byNetwork[device.NetworkID] == nil {
			byNetwork[device.NetworkID] = make(map[uint]string)
		}
		id := device.AgentIDOrEmpty()
		if device.MemberKind != defs.WGMemberExternal && visibleAgents[id] {
			byNetwork[device.NetworkID][device.ID] = id
		}
	}

	// 2. 每网读取一次快照，同一无向节点对保留接口 ID 最小的一条边。
	selected := make(map[overviewWGLinkKey]EdgeKey)
	for networkID, agents := range byNetwork {
		snapshot, ok := routes.GetNetworkSnapshot(networkID)
		if !ok {
			continue
		}
		state := snapshot.(*RouteState)
		for edge := range state.UsedEdges {
			from, to := agents[edge.From], agents[edge.To]
			if from == "" || to == "" || from == to {
				continue
			}
			key := overviewWGLinkKey{
				networkID: networkID,
				fromAgent: min(from, to),
				toAgent:   max(from, to),
			}
			if previous, exists := selected[key]; !exists || edge.From < previous.From || (edge.From == previous.From && edge.To < previous.To) {
				selected[key] = edge
			}
		}
	}

	// 3. 按无向键输出逐跳边，每条边只查一次 RTT。
	keys := make([]overviewWGLinkKey, 0, len(selected))
	for key := range selected {
		keys = append(keys, key)
	}
	slices.SortFunc(keys, func(a, b overviewWGLinkKey) int {
		return cmp.Or(
			cmp.Compare(a.networkID, b.networkID),
			cmp.Compare(a.fromAgent, b.fromAgent),
			cmp.Compare(a.toAgent, b.toAgent),
		)
	})
	links := make([]*pb.OverviewWGLink, 0, len(keys))
	for _, key := range keys {
		link := &pb.OverviewWGLink{
			NetworkId:   uint32(key.networkID),
			FromAgentId: key.fromAgent,
			ToAgentId:   key.toAgent,
			Direct:      true,
		}
		if topology != nil {
			edge := selected[key]
			if ms, ok := topology.GetLatencyMs(edge.From, edge.To); ok {
				if isUnreachableLatency(ms) {
					link.Unreachable = true
				} else {
					link.LatencyMs = ms
				}
			}
		}
		links = append(links, link)
	}
	return links
}
