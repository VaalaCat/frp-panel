package wg

import (
	"math"
	"sort"

	"github.com/sirupsen/logrus"

	"github.com/VaalaCat/frp-panel/models"
)

// ExpectedPath 在给定邻接(通常为 RouteState.FinalEdges)上求 src→dst 的最短路径，返回节点序列(含两端)，
// 不可达返回 nil。诊断编排用它给出"预期路径"与实测逐跳对比(spec §8)。
//
// 预期路径必须与 computeAllowedIPs 实际下发的路径一致，所以两者共用 shortestPaths、edgeCost 和
// relayFilter：边长取两个方向权重的较大值(见 symmetricEdgeWeight)，等长时按 edgeCost 的 tie 选，
// external 和不可中继的节点不作中间跳。
func ExpectedPath(edges map[uint][]Edge, idToPeer map[uint]*models.WireGuard, policy RoutingPolicy, src, dst uint) []uint {
	if src == dst {
		return []uint{src}
	}
	order := make([]uint, 0, len(idToPeer))
	for id := range idToPeer {
		order = append(order, id)
	}
	sort.Slice(order, func(i, j int) bool { return order[i] < order[j] })

	graph := make(map[uint][]undirectedNeighbor, len(order))
	for _, u := range order {
		for _, e := range edges[u] {
			graph[u] = append(graph[u], undirectedNeighbor{
				to:   e.to,
				cost: edgeCost(u, e.to, symmetricEdgeWeight(edges, policy, idToPeer, u, e)),
			})
		}
	}
	prev := shortestPaths(order, src, graph, relayFilter(idToPeer, policy))
	if _, reached := prev[dst]; !reached {
		return nil
	}
	path := []uint{dst}
	for cur := dst; cur != src; cur = prev[cur] {
		path = append([]uint{prev[cur]}, path...)
	}
	return path
}

// symmetricEdgeWeight 计算 u→e.to 这条边在"预期路径"口径下的权重,与 computeAllowedIPs 构建
// 无向图时的对称化规则(routing_planner.go:549-552)保持一致：取
// max(EdgeWeight(u→v), EdgeWeight(v→u))。v→u 的反向边从 edges[v] 里按 to==u 查找——
// FinalEdges 是 computeAllowedIPs 的对称化产物(只保留双向都存在的 pair),理论上总能找到；
// 找不到(上游数据非对称/不完整)时退化为有向权重,打一条 debug log 留痕,不阻断诊断编排。
func symmetricEdgeWeight(edges map[uint][]Edge, policy RoutingPolicy, idToPeer map[uint]*models.WireGuard, u uint, e Edge) float64 {
	wuv := policy.EdgeWeight(u, e, idToPeer)
	for _, back := range edges[e.to] {
		if back.to == u {
			wvu := policy.EdgeWeight(e.to, back, idToPeer)
			return math.Max(wuv, wvu)
		}
	}
	logrus.WithFields(logrus.Fields{"from": u, "to": e.to}).
		Debug("ExpectedPath: reverse edge not found in adjacency, falling back to directed weight")
	return wuv
}
