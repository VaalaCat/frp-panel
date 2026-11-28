package wg

import (
	"testing"

	"github.com/VaalaCat/frp-panel/models"
)

// 在 FinalEdges 邻接上用与 planner 相同权重求 src→dst 节点序列(spec §8:预期路径)
func TestExpectedPath(t *testing.T) {
	a := managedNode(1, "10.0.0.1/24", udpEP("a"))
	b := managedNode(2, "10.0.0.2/24", udpEP("b"))
	c := managedNode(3, "10.0.0.3/24", udpEP("c"))
	idToPeer := map[uint]*models.WireGuard{1: a, 2: b, 3: c}
	policy := DefaultRoutingPolicy(NewACL(), nil, nil)

	t.Run("direct edge", func(t *testing.T) {
		edges := map[uint][]Edge{
			1: {{to: 2, latency: 10, upMbps: 100}},
			2: {{to: 1, latency: 10, upMbps: 100}},
		}
		got := ExpectedPath(edges, idToPeer, policy, 1, 2)
		if len(got) != 2 || got[0] != 1 || got[1] != 2 {
			t.Fatalf("want [1 2], got %v", got)
		}
	})
	t.Run("relay path", func(t *testing.T) {
		edges := map[uint][]Edge{
			1: {{to: 2, latency: 10, upMbps: 100}},
			2: {{to: 1, latency: 10, upMbps: 100}, {to: 3, latency: 10, upMbps: 100}},
			3: {{to: 2, latency: 10, upMbps: 100}},
		}
		got := ExpectedPath(edges, idToPeer, policy, 1, 3)
		if len(got) != 3 || got[1] != 2 {
			t.Fatalf("want [1 2 3], got %v", got)
		}
	})
	t.Run("unreachable returns nil", func(t *testing.T) {
		edges := map[uint][]Edge{1: {}, 3: {}}
		if got := ExpectedPath(edges, idToPeer, policy, 1, 3); got != nil {
			t.Fatalf("want nil, got %v", got)
		}
	})
	t.Run("external cannot transit", func(t *testing.T) {
		ext := extNode(2, 1)
		idp := map[uint]*models.WireGuard{1: a, 2: ext, 3: c}
		edges := map[uint][]Edge{
			1: {{to: 2, latency: 1, upMbps: 100}},
			2: {{to: 1, latency: 1, upMbps: 100}, {to: 3, latency: 1, upMbps: 100}},
			3: {{to: 2, latency: 1, upMbps: 100}},
		}
		if got := ExpectedPath(edges, idp, policy, 1, 3); got != nil {
			t.Fatalf("path through external must not exist, got %v", got)
		}
	})
}

// TestExpectedPath_SymmetricWeight 覆盖 F2：ExpectedPath 必须与 computeAllowedIPs 的无向 SPF
// (routing_planner.go:549-552，取 max(EdgeWeight(u→v), EdgeWeight(v→u)) 做对称化)同一口径，
// 而不是直接用有向 EdgeWeight(routing_planner.go:50 旧实现)。
//
// 构造一个非对称带宽的三角形 A/B/C：
//   - A-B、A-C(直连) 两条边双向对称（cheap/moderate）。
//   - B→C 方向带宽很大（很便宜），C→B 方向带宽很小（很贵）——这条边本身不对称。
//
// 用只保留带宽项的 policy（InverseBandwidthWeight=1，其余项清零）使权重 = 1/upMbps，数值可手算：
//   - A→B = B→A = 1/1000 = 0.001
//   - B→C(forward) = 1/1000 = 0.001；C→B(backward) = 1/1 = 1.0
//   - A→C = C→A = 1/2 = 0.5（直连）
//
// 有向权重（旧实现）下：relay A→B→C = 0.001+0.001 = 0.002 < 0.5(直连) → 选 relay，经 B。
// 对称权重（与 computeAllowedIPs 的部署口径一致）下：B-C 对称权重 = max(0.001,1.0) = 1.0，
// relay 总权重 = 0.001+1.0 = 1.001 > 0.5(直连) → 选直连，不经 B。
// 旧实现会返回 [1 2 3]（relay），与实际部署的 [1 3]（直连）不一致——这就是 F2 描述的“预期路径与
// 实际 plan 不一致”。此用例在修复前应失败（红），修复后应通过（绿）。
func TestExpectedPath_SymmetricWeight(t *testing.T) {
	a := managedNode(1, "10.0.0.1/24", udpEP("a"))
	b := managedNode(2, "10.0.0.2/24", udpEP("b"))
	c := managedNode(3, "10.0.0.3/24", udpEP("c"))
	idToPeer := map[uint]*models.WireGuard{1: a, 2: b, 3: c}

	bwOnlyPolicy := RoutingPolicy{
		InverseBandwidthWeight: 1,
		MinUpMbps:              1,
		MinLatencyMs:           1,
		MaxLatencyMs:           1500,
	}

	edges := map[uint][]Edge{
		1: {
			{to: 2, latency: 1, upMbps: 1000}, // A->B cheap
			{to: 3, latency: 1, upMbps: 2},    // A->C direct, moderate
		},
		2: {
			{to: 1, latency: 1, upMbps: 1000}, // B->A cheap
			{to: 3, latency: 1, upMbps: 1000}, // B->C forward: cheap
		},
		3: {
			{to: 1, latency: 1, upMbps: 2}, // C->A direct, moderate
			{to: 2, latency: 1, upMbps: 1}, // C->B backward: expensive
		},
	}

	got := ExpectedPath(edges, idToPeer, bwOnlyPolicy, 1, 3)
	want := []uint{1, 3}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("want direct path %v (symmetric weight picks the cheaper deployed route), got %v", want, got)
	}
}

// TestExpectedPath_TieBreakDeterministic 覆盖 F2 的第二部分：等权双路径必须复现 planner 的
// 确定性 tie-break（routing_planner.go:606-610，相同距离时选更小的 predecessor），且与访问顺序
// 无关、多次调用结果恒定。
//
// 菱形 A(1)-B(2)-D(4) 与 A(1)-C(3)-D(4)：A→C 更便宜（先被 Dijkstra 访问/finalize），A→B 更贵
// （后被访问），但两条路径到 D 的总权重相等（tie）。旧实现没有 tie-break：C 先把 prev[D] 设成
// 3，B 后到达时 alt==dist[D]（不满足严格 `<`），prev[D] 就永远停留在 3，得到 [1 3 4]——
// 这与 planner 的规则（更小 predecessor 优先）矛盾。修复后应显式改写为更小的 predecessor
// B(2)，得到 [1 2 4]，且多次调用结果一致。
func TestExpectedPath_TieBreakDeterministic(t *testing.T) {
	a := managedNode(1, "10.0.0.1/24", udpEP("a"))
	b := managedNode(2, "10.0.0.2/24", udpEP("b"))
	c := managedNode(3, "10.0.0.3/24", udpEP("c"))
	d := managedNode(4, "10.0.0.4/24", udpEP("d"))
	idToPeer := map[uint]*models.WireGuard{1: a, 2: b, 3: c, 4: d}

	// 只保留 latency 项、系数=1、无分桶/log 变换，权重直接等于 latency 数值，便于手算。
	latencyOnlyPolicy := RoutingPolicy{
		LatencyWeight: 1,
		MinLatencyMs:  1,
		MaxLatencyMs:  1500,
		MinUpMbps:     1,
	}

	edges := map[uint][]Edge{
		1: {
			{to: 2, latency: 8, upMbps: 100}, // A->B: 更贵，B 被后访问
			{to: 3, latency: 5, upMbps: 100}, // A->C: 更便宜，C 被先访问
		},
		2: {
			{to: 1, latency: 8, upMbps: 100},
			{to: 4, latency: 2, upMbps: 100}, // B->D: 8+2=10
		},
		3: {
			{to: 1, latency: 5, upMbps: 100},
			{to: 4, latency: 5, upMbps: 100}, // C->D: 5+5=10 (与 via B 打平)
		},
		4: {
			{to: 2, latency: 2, upMbps: 100},
			{to: 3, latency: 5, upMbps: 100},
		},
	}

	want := []uint{1, 2, 4}
	for i := 0; i < 5; i++ {
		got := ExpectedPath(edges, idToPeer, latencyOnlyPolicy, 1, 4)
		if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] || got[2] != want[2] {
			t.Fatalf("iteration %d: want deterministic smaller-predecessor path %v, got %v", i, want, got)
		}
	}
}
