package wg

import (
	"math"

	"github.com/VaalaCat/frp-panel/models"
)

// pathCost 是一条路径的长度：先比 weight，weight 相同再比 tie。
//
// 选路要求任意两点之间只有一条最短路，并且从哪一端算都是同一条：AllowedIPs 同时决定出站下一跳和
// 入站源地址校验，去程和回程必须经过同一个邻居，否则同一个地址会落进两个 peer。
// 两项都用整数，相加结果与顺序无关；tie 由边的两端决定，两个方向相同。
type pathCost struct {
	weight uint64 // 边权重 ×1e6 取整后相加
	tie    uint64 // 每条边一个固定的伪随机数，相加
}

func (c pathCost) plus(o pathCost) pathCost {
	return pathCost{weight: c.weight + o.weight, tie: c.tie + o.tie}
}

func (c pathCost) less(o pathCost) bool {
	return c.weight < o.weight || (c.weight == o.weight && c.tie < o.tie)
}

// edgeCost 返回 a、b 之间这条无向边的长度，与 a、b 的先后无关。
func edgeCost(a, b uint, weight float64) pathCost {
	if a > b {
		a, b = b, a
	}
	// tie 取 40 位：一条路径上的边数到 2^24 之前，相加都不会溢出。
	return pathCost{
		weight: uint64(math.Round(weight * 1e6)),
		tie:    splitmix64(uint64(a)<<32|uint64(b)) >> 24,
	}
}

// splitmix64 把一个整数打散成伪随机数；同样的输入总是得到同样的输出。
func splitmix64(x uint64) uint64 {
	x += 0x9e3779b97f4a7c15
	x = (x ^ (x >> 30)) * 0xbf58476d1ce4e5b9
	x = (x ^ (x >> 27)) * 0x94d049bb133111eb
	return x ^ (x >> 31)
}

type undirectedNeighbor struct {
	to   uint
	cost pathCost
}

// relayFilter 返回「路径能否经过 u 中转」的判断：external 成员从不中转，上报了不可中继的节点也不中转。
// external 静态叶子不上报 relay 能力，不能依赖 RelayCapable「未上报即可中继」的默认
// （topology_cache.go GetRelayCapable），所以单独判断。
func relayFilter(idToPeer map[uint]*models.WireGuard, policy RoutingPolicy) func(u uint) bool {
	return func(u uint) bool {
		if isExternalMember(idToPeer[u]) {
			return false
		}
		return policy.RelayCapable == nil || policy.RelayCapable(u)
	}
}

// shortestPaths 在无向图 graph 上从 src 做 Dijkstra，返回每个可达节点（不含 src）在最短路上的前一跳。
// canRelay(u) 为 false 时，u 仍可作为终点到达，但路径不穿过 u。
func shortestPaths(order []uint, src uint, graph map[uint][]undirectedNeighbor, canRelay func(u uint) bool) map[uint]uint {
	cost := map[uint]pathCost{src: {}}
	prev := make(map[uint]uint, len(order))
	visited := make(map[uint]bool, len(order))
	for {
		// 1. 取未访问节点中路径最短的一个；都不可达时结束。
		u, found := uint(0), false
		for _, id := range order {
			c, reached := cost[id]
			if visited[id] || !reached {
				continue
			}
			if !found || c.less(cost[u]) {
				u, found = id, true
			}
		}
		if !found {
			return prev
		}
		visited[u] = true

		// 2. 不能中转的节点只作为终点，不从它往外走。
		if u != src && !canRelay(u) {
			continue
		}

		// 3. 经 u 到邻居更短时，更新邻居的长度和前一跳。
		for _, nb := range graph[u] {
			if visited[nb.to] {
				continue
			}
			alt := cost[u].plus(nb.cost)
			if current, reached := cost[nb.to]; !reached || alt.less(current) {
				cost[nb.to] = alt
				prev[nb.to] = u
			}
		}
	}
}
