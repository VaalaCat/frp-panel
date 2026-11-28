package wg

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/samber/lo"
	"github.com/stretchr/testify/require"
	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"
	"gorm.io/gorm"
)

type fakeTopologyCache struct {
	lat map[[2]uint]uint32
	rt  map[uint]*pb.WGDeviceRuntimeInfo
}

func (c *fakeTopologyCache) GetRuntimeInfo(id uint) (*pb.WGDeviceRuntimeInfo, bool) {
	if c == nil || c.rt == nil {
		return nil, false
	}
	v, ok := c.rt[id]
	return v, ok
}
func (c *fakeTopologyCache) SetRuntimeInfo(_ uint, _ *pb.WGDeviceRuntimeInfo)     {}
func (c *fakeTopologyCache) GetRuntimeSummary(_ uint) *pb.WireGuardRuntimeSummary { return nil }
func (c *fakeTopologyCache) DeleteRuntimeInfo(_ uint)                             {}
func (c *fakeTopologyCache) GetLatencyMs(fromWGID, toWGID uint) (uint32, bool) {
	if c == nil || c.lat == nil {
		return 0, false
	}
	v, ok := c.lat[[2]uint{fromWGID, toWGID}]
	return v, ok
}
func (c *fakeTopologyCache) GetRelayCapable(id uint) bool {
	info, ok := c.GetRuntimeInfo(id)
	if !ok || info == nil || info.RelayCapable == nil {
		return true
	}
	return info.GetRelayCapable()
}
func (c *fakeTopologyCache) GetPeerRates(_ uint) map[string]app.RateInfo {
	return map[string]app.RateInfo{}
}

func TestFilterAdjacencyForSPF(t *testing.T) {
	cache := &fakeTopologyCache{
		lat: map[[2]uint]uint32{
			{1, 2}: 10,
			{2, 1}: 10,
			{1, 4}: ^uint32(0), // MaxUint32: 明确不可达，应被剔除
		},
	}

	policy := RoutingPolicy{NetworkTopologyCache: cache}

	adj := map[uint][]Edge{
		1: {
			{to: 2, latency: 30, explicit: false},              // implicit + 有探测 => 保留，且 latency 覆盖为 10
			{to: 3, latency: 30, explicit: false},              // implicit + 无探测 => 剔除
			{to: 4, latency: 30, explicit: false},              // implicit + 不可达哨兵 => 剔除
			{to: 5, latency: 1, upMbps: 1, explicit: true},     // explicit => 保留
			{to: 6, latency: 999, upMbps: 1, explicit: true},   // explicit => 保留
			{to: 7, latency: 30, upMbps: 50, explicit: false},  // implicit + 无探测 => 剔除
			{to: 8, latency: 30, upMbps: 50, explicit: false},  // implicit + 无探测 => 剔除
			{to: 9, latency: 30, upMbps: 50, explicit: false},  // implicit + 无探测 => 剔除
			{to: 10, latency: 30, upMbps: 50, explicit: false}, // implicit + 无探测 => 剔除
		},
	}

	ret := filterAdjacencyForSPF([]uint{1, 2}, adj, nil, policy)

	edges1 := ret[1]
	if len(edges1) != 3 {
		t.Fatalf("want 3 edges for node 1, got %d: %#v", len(edges1), edges1)
	}

	// 校验 implicit edge(1->2) 的 latency 被覆盖为真实探测值 10
	found12 := false
	for _, e := range edges1 {
		if e.to == 2 {
			found12 = true
			if e.latency != 10 {
				t.Fatalf("want latency=10 for edge 1->2, got %d", e.latency)
			}
		}
		if e.to == 4 {
			t.Fatalf("edge 1->4 should be filtered out (MaxUint32)")
		}
		if e.to == 3 {
			t.Fatalf("edge 1->3 should be filtered out (no probe data)")
		}
	}
	if !found12 {
		t.Fatalf("edge 1->2 should exist")
	}

	// order 中的节点必须存在 key（即便没有边）
	if _, ok := ret[2]; !ok {
		t.Fatalf("node 2 should exist in return map")
	}
}

func TestPlanAllowedIPs_PreferFreshHandshake(t *testing.T) {
	// 1 <-> 2：低延迟但握手过旧（应被惩罚）
	// 1 <-> 3 <-> 2：略高延迟但握手新（应被选为 1->2 的 nextHop=3）
	now := time.Now().Unix()

	priv1, _ := wgtypes.GeneratePrivateKey()
	priv2, _ := wgtypes.GeneratePrivateKey()
	priv3, _ := wgtypes.GeneratePrivateKey()

	p1 := &models.WireGuard{WireGuardEntity: &models.WireGuardEntity{AgentID: lo.ToPtr("c1"), PrivateKey: priv1.String(), LocalAddress: "10.0.0.1/32"}}
	p1.ID = 1
	p2 := &models.WireGuard{WireGuardEntity: &models.WireGuardEntity{AgentID: lo.ToPtr("c2"), PrivateKey: priv2.String(), LocalAddress: "10.0.0.2/32"}}
	p2.ID = 2
	p3 := &models.WireGuard{WireGuardEntity: &models.WireGuardEntity{AgentID: lo.ToPtr("c3"), PrivateKey: priv3.String(), LocalAddress: "10.0.0.3/32"}}
	p3.ID = 3

	// 显式链路也要求至少一侧存在 endpoint（符合真实运行时：需要可连接入口）
	p1.AdvertisedEndpoints = []*models.Endpoint{{EndpointEntity: &models.EndpointEntity{Host: "redacted.example", Port: 61820, Type: "ws", WireGuardID: lo.ToPtr(uint(1)), AgentID: "c1"}}}
	p2.AdvertisedEndpoints = []*models.Endpoint{{EndpointEntity: &models.EndpointEntity{Host: "redacted.example", Port: 61820, Type: "ws", WireGuardID: lo.ToPtr(uint(2)), AgentID: "c2"}}}
	p3.AdvertisedEndpoints = []*models.Endpoint{{EndpointEntity: &models.EndpointEntity{Host: "redacted.example", Port: 61820, Type: "ws", WireGuardID: lo.ToPtr(uint(3)), AgentID: "c3"}}}

	peers := []*models.WireGuard{p1, p2, p3}
	link := func(from, to uint, latency uint32) *models.WireGuardLink {
		return &models.WireGuardLink{WireGuardLinkEntity: &models.WireGuardLinkEntity{
			FromWireGuardID: from,
			ToWireGuardID:   to,
			UpBandwidthMbps: 50,
			LatencyMs:       latency,
			Active:          true,
		}}
	}
	links := []*models.WireGuardLink{
		link(1, 2, 5), link(2, 1, 5),
		link(1, 3, 8), link(3, 1, 8),
		link(3, 2, 8), link(2, 3, 8),
	}

	cache := &fakeTopologyCache{
		rt: map[uint]*pb.WGDeviceRuntimeInfo{
			1: {Peers: []*pb.WGPeerRuntimeInfo{
				{AgentId: "c2", PublicKey: priv2.PublicKey().String(), LastHandshakeTimeSec: uint64(now - 3600)}, // stale
				{AgentId: "c3", PublicKey: priv3.PublicKey().String(), LastHandshakeTimeSec: uint64(now)},        // fresh
			}},
			2: {Peers: []*pb.WGPeerRuntimeInfo{
				{AgentId: "c1", PublicKey: priv1.PublicKey().String(), LastHandshakeTimeSec: uint64(now - 3600)}, // stale (对称)
				{AgentId: "c3", PublicKey: priv3.PublicKey().String(), LastHandshakeTimeSec: uint64(now)},        // fresh
			}},
			3: {Peers: []*pb.WGPeerRuntimeInfo{
				{AgentId: "c1", PublicKey: priv1.PublicKey().String(), LastHandshakeTimeSec: uint64(now)},
				{AgentId: "c2", PublicKey: priv2.PublicKey().String(), LastHandshakeTimeSec: uint64(now)},
			}},
		},
	}

	policy := DefaultRoutingPolicy(NewACL(), cache, nil)
	policy.HandshakeStaleThreshold = 1 * time.Second
	policy.HandshakeStalePenalty = 1000
	policy.InverseBandwidthWeight = 0
	policy.HopWeight = 0
	policy.LatencyLogScale = 0

	peerCfgs, _, err := PlanAllowedIPs(peers, links, policy)
	if err != nil {
		t.Fatalf("PlanAllowedIPs err: %v", err)
	}

	// 对 node1：10.0.0.2/32 应走 peer(3) 而不是 peer(2)
	wantDst := "10.0.0.2/32"
	var gotPeer uint32
	for _, pc := range peerCfgs[1] {
		if pc == nil {
			continue
		}
		if lo.Contains(pc.GetAllowedIps(), wantDst) {
			gotPeer = pc.GetId()
		}
	}
	if gotPeer != 3 {
		t.Fatalf("want node1 route %s via peer 3, got peer %d", wantDst, gotPeer)
	}
}

func TestSymmetrizeAdjacencyForPeers_FillReverseEdge(t *testing.T) {
	t.Skip("symmetrizeAdjacencyForPeers 已移除：路由承载的边必须双向存在，不应自动补齐单向边")
}

func TestFilterAdjacencyForSymmetricLinks_DropOneWay(t *testing.T) {
	order := []uint{1, 2}
	adj := map[uint][]Edge{
		1: {{to: 2, latency: 10, upMbps: 50, explicit: true}}, // 单向
		2: {},
	}
	ret := filterAdjacencyForSymmetricLinks(order, adj)
	if len(ret[1]) != 0 {
		t.Fatalf("want 0 edges for node 1 after symmetric filter, got %d: %#v", len(ret[1]), ret[1])
	}
	if _, ok := ret[2]; !ok {
		t.Fatalf("node 2 should exist in return map")
	}
}

func TestEnsureRoutingPeerSymmetry_AddReversePeer(t *testing.T) {
	t.Skip("routing planner rewritten: inbound-source-set generation replaces old symmetry patching")
}

func TestPlanAllowedIPs_Regression_NoDuplicateAllowedIPs_And_TransitSourceValidation(t *testing.T) {
	// 复现 & 防回归：
	// 1) 同一节点的 AllowedIPs 不允许在多个 peer 间重复（例如 10.10.0.4/32 只能分配给一个 nextHop）
	// 2) 多跳转发时，入站 source validation 需要允许“原始源地址”：
	//    构造 21(10.10.0.8) -> 16(10.10.0.2) 走 24 中转，
	//    期望 16 的 peer(24) AllowedIPs 包含 10.10.0.8/32（否则 16 会丢弃来自 24 的转发包）。

	type node struct {
		id    uint
		cid   string
		addr  string
		tags  []string
		hasEP bool
	}

	nodes := []node{
		{id: 4, cid: "c4", addr: "10.10.0.4/24", tags: []string{"cn", "bj"}, hasEP: true},
		{id: 11, cid: "c11", addr: "10.10.0.1/24", tags: []string{"cn", "wh"}, hasEP: false},
		{id: 16, cid: "c16", addr: "10.10.0.2/24", tags: []string{"cn", "bj", "ali"}, hasEP: true},
		{id: 17, cid: "c17", addr: "10.10.0.3/24", tags: []string{"cn", "wh"}, hasEP: false},
		{id: 18, cid: "c18", addr: "10.10.0.6/24", tags: []string{"us"}, hasEP: true},
		{id: 20, cid: "c20", addr: "10.10.0.7/24", tags: []string{"us"}, hasEP: false},
		{id: 21, cid: "c21", addr: "10.10.0.8/24", tags: []string{"cn", "nc"}, hasEP: false},
		{id: 22, cid: "c22", addr: "10.10.0.9/24", tags: []string{"cn", "nc"}, hasEP: false},
		{id: 24, cid: "c24", addr: "10.10.0.5/24", tags: []string{"cn", "nc"}, hasEP: true},
	}

	makePeer := func(n node) *models.WireGuard {
		priv, _ := wgtypes.GeneratePrivateKey()
		wg := &models.WireGuard{WireGuardEntity: &models.WireGuardEntity{
			AgentID:      &n.cid,
			PrivateKey:   priv.String(),
			LocalAddress: n.addr,
			Tags:         n.tags,
		}}
		wg.ID = n.id
		if n.hasEP {
			wg.AdvertisedEndpoints = []*models.Endpoint{
				{EndpointEntity: &models.EndpointEntity{
					Host:        "redacted.example",
					Port:        61820,
					Type:        "ws",
					WireGuardID: lo.ToPtr(n.id),
					AgentID:     n.cid,
				}},
			}
		}
		return wg
	}

	peers := lo.Map(nodes, func(n node, _ int) *models.WireGuard { return makePeer(n) })

	// 构造 ACL（与用户提供一致：只验证 tag 匹配逻辑正确，不涉及公网信息）
	acl := NewACL().LoadFromPB(&pb.AclConfig{Acls: []*pb.AclRuleConfig{
		{Action: "allow", Src: []string{"bj", "wh"}, Dst: []string{"bj", "wh"}},
		{Action: "allow", Src: []string{"nc", "wh"}, Dst: []string{"nc", "wh"}},
		{Action: "allow", Src: []string{"nc", "ali"}, Dst: []string{"nc", "ali"}},
		{Action: "allow", Src: []string{"wh", "ali"}, Dst: []string{"wh", "ali"}},
		{Action: "allow", Src: []string{"us"}, Dst: []string{"us"}},
	}})

	// 只需要 latency cache 为推断边提供“探测存在性”，这里直接手动构造显式 links，更可控
	// 关键：让 21->16 走 24 中转（21-24-16 低延迟，21-16 高延迟）
	link := func(from, to uint, latency uint32) *models.WireGuardLink {
		return &models.WireGuardLink{WireGuardLinkEntity: &models.WireGuardLinkEntity{
			FromWireGuardID: from,
			ToWireGuardID:   to,
			UpBandwidthMbps: 50,
			LatencyMs:       latency,
			Active:          true,
		}}
	}
	links := []*models.WireGuardLink{
		link(21, 24, 10), link(24, 21, 10),
		link(24, 16, 10), link(16, 24, 10),
		link(21, 16, 200), link(16, 21, 200),

		// 再补一些连通边，确保能算出包含 4 的路由
		link(11, 16, 30), link(16, 11, 30),
		link(16, 4, 5), link(4, 16, 5),
		link(11, 4, 50), link(4, 11, 50),
	}

	policy := DefaultRoutingPolicy(acl, &fakeTopologyCache{lat: map[[2]uint]uint32{}}, nil)
	policy.HandshakeStalePenalty = 0
	policy.HandshakeStaleThreshold = 0
	policy.InverseBandwidthWeight = 0
	policy.HopWeight = 0
	policy.LatencyLogScale = 0

	peerCfgs, _, err := PlanAllowedIPs(peers, links, policy)
	if err != nil {
		t.Fatalf("PlanAllowedIPs err: %v", err)
	}

	// 1) 断言：每个节点的 AllowedIPs 在不同 peer 间不重复
	for owner, pcs := range peerCfgs {
		seen := map[string]uint32{}
		for _, pc := range pcs {
			if pc == nil {
				continue
			}
			for _, cidr := range pc.GetAllowedIps() {
				if prev, ok := seen[cidr]; ok && prev != pc.GetId() {
					t.Fatalf("node %d has duplicate cidr %s on peer %d and peer %d", owner, cidr, prev, pc.GetId())
				}
				seen[cidr] = pc.GetId()
			}
		}
	}

	// 2) 断言：16 的 peer(24) 必须包含 10.10.0.8/32（21 的 /32），用于入站 source validation
	wantSrc := "10.10.0.8/32"
	found := false
	for _, pc := range peerCfgs[16] {
		if pc == nil || pc.GetId() != 24 {
			continue
		}
		if lo.Contains(pc.GetAllowedIps(), wantSrc) {
			found = true
		}
	}
	if !found {
		t.Fatalf("node 16 peer(24) should contain %s for transit source validation", wantSrc)
	}

	// 3) 断言：11 节点的 10.10.0.4/32 不能同时出现在多个 peer
	wantC4 := "10.10.0.4/32"
	var peersWithC4 []uint32
	for _, pc := range peerCfgs[11] {
		if pc == nil {
			continue
		}
		if lo.Contains(pc.GetAllowedIps(), wantC4) {
			peersWithC4 = append(peersWithC4, pc.GetId())
		}
	}
	if len(peersWithC4) != 1 {
		t.Fatalf("node 11 should have exactly one peer carrying %s, got peers=%v", wantC4, peersWithC4)
	}
}

func TestBuildAdjacency_InferredEdgesAreBidirectionalWhenACLAllows(t *testing.T) {
	// 回归：推断边必须支持 to(with endpoint) -> from(no endpoint) 的反向补齐，
	// 否则 filterAdjacencyForSymmetricLinks 会把所有 “no-endpoint 节点” 剔除，导致 SPF 结果为空。

	privA, _ := wgtypes.GeneratePrivateKey()
	privB, _ := wgtypes.GeneratePrivateKey()

	a := &models.WireGuard{WireGuardEntity: &models.WireGuardEntity{
		AgentID:      lo.ToPtr("ca"),
		PrivateKey:   privA.String(),
		LocalAddress: "10.0.0.1/24",
		Tags:         []string{"t1"},
	}}
	a.ID = 1 // no endpoint

	b := &models.WireGuard{WireGuardEntity: &models.WireGuardEntity{
		AgentID:      lo.ToPtr("cb"),
		PrivateKey:   privB.String(),
		LocalAddress: "10.0.0.2/24",
		Tags:         []string{"t1"},
	}}
	b.ID = 2
	b.AdvertisedEndpoints = []*models.Endpoint{{EndpointEntity: &models.EndpointEntity{
		Host:        "redacted.example",
		Port:        61820,
		Type:        "ws",
		WireGuardID: lo.ToPtr(uint(2)),
		AgentID:     "cb",
	}}}

	idToPeer, order := buildNodeIndexSorted([]*models.WireGuard{a, b})
	acl := NewACL().LoadFromPB(&pb.AclConfig{Acls: []*pb.AclRuleConfig{
		{Action: "allow", Src: []string{"t1"}, Dst: []string{"t1"}},
	}})
	policy := DefaultRoutingPolicy(acl, &fakeTopologyCache{lat: map[[2]uint]uint32{
		{1, 2}: 10,
		{2, 1}: 10,
	}}, nil)

	adj := buildAdjacency(order, idToPeer, nil, policy)
	// 期望：1->2 与 2->1 都存在（推断边双向）
	has12 := false
	for _, e := range adj[1] {
		if e.to == 2 {
			has12 = true
		}
	}
	has21 := false
	for _, e := range adj[2] {
		if e.to == 1 {
			has21 = true
		}
	}
	if !has12 || !has21 {
		t.Fatalf("want inferred edges 1->2 and 2->1, got has12=%v has21=%v adj=%#v", has12, has21, adj)
	}
}

// noEpNode 构造一个“无 endpoint 的 NAT 节点”:只能出站直连别人的 endpoint,自身不可被拨入。
// 与 hsNode 的唯一区别是没有 AdvertisedEndpoints——正是线上掉网的那批节点的形态。
func noEpNode(t *testing.T, id uint, addr, agentID, backend string) *models.WireGuard {
	t.Helper()
	priv, err := wgtypes.GeneratePrivateKey()
	if err != nil {
		t.Fatal(err)
	}
	w := &models.WireGuard{WireGuardEntity: &models.WireGuardEntity{
		AgentID: lo.ToPtr(agentID), PrivateKey: priv.String(), PublicKey: priv.PublicKey().String(), LocalAddress: addr, BackendType: backend,
	}}
	w.ID = id
	return w
}

// filterAdjacencyForSPF 必须保留“握手新鲜但没有延迟采样”的推断边。
//
// 复现线上根因:NAT 节点经 preconnect 与 relay 握手成功(隧道已建),但两路探测都拿不到采样
//   - virt-ping 走隧道到对端 virt 地址,需要 AllowedIPs 才能路由 → 没路由就没采样
//   - endpoint-ping 常年拿不到采样(UDP 被封/老 client 未探测)
//
// GetLatencyMs 因此 ok=false。旧逻辑一律剔除该边 → 空 plan → 空 AllowedIPs → 永远握手却拿不到路由。
// 握手是隧道可用的权威证据(planner 已用它判死),必须同样用它保活。
func TestFilterAdjacencyForSPF_KeepsFreshHandshakeInferredEdgeWithoutLatency(t *testing.T) {
	a := hsNode(t, 1, "10.0.0.1/24", "h1", "c1", defs.WGBackendEmbedded)
	b := hsNode(t, 2, "10.0.0.2/24", "h2", "c2", defs.WGBackendEmbedded)
	idToPeer := map[uint]*models.WireGuard{1: a, 2: b}

	c := NewNetworkTopologyCache()
	setHandshake(c, 1, b.PublicKey, 30) // 握手 30s 前(隧道活着),但 SetRuntimeInfo 未带任何 ping map

	// 前置条件:该边确实没有延迟采样(否则测的就不是这个 bug)
	if _, ok := c.GetLatencyMs(1, 2); ok {
		t.Fatal("前置条件不成立:该边不应有延迟采样")
	}

	pol := deadThresholdPolicy(c)
	adj := map[uint][]Edge{1: {{to: 2, latency: 30, explicit: false}}}
	ret := filterAdjacencyForSPF([]uint{1, 2}, adj, idToPeer, pol)
	if len(ret[1]) != 1 {
		t.Fatalf("握手新鲜的推断边即使无延迟采样也应保留(隧道已建,握手是最强证据),got %d 条", len(ret[1]))
	}
}

// 反向保护:既无握手证据、又无延迟采样的推断边是“纯猜测”,不得进入选路(否则会对着一条从未
// 建立过的隧道下发路由)。修复前后都应剔除。
func TestFilterAdjacencyForSPF_DropsInferredEdgeWithoutHandshakeOrLatency(t *testing.T) {
	a := hsNode(t, 1, "10.0.0.1/24", "h1", "c1", defs.WGBackendEmbedded)
	b := hsNode(t, 2, "10.0.0.2/24", "h2", "c2", defs.WGBackendEmbedded)
	idToPeer := map[uint]*models.WireGuard{1: a, 2: b}

	c := NewNetworkTopologyCache() // 无握手、无延迟
	pol := deadThresholdPolicy(c)
	adj := map[uint][]Edge{1: {{to: 2, latency: 30, explicit: false}}}
	ret := filterAdjacencyForSPF([]uint{1, 2}, adj, idToPeer, pol)
	if len(ret[1]) != 0 {
		t.Fatalf("既无握手又无延迟的推断边应剔除, got %d 条", len(ret[1]))
	}
}

// 握手已过判死阈值时,即便调用方误把它当“活边”,filterAdjacencyForSPF 仍应先判死剔除。
func TestFilterAdjacencyForSPF_StaleHandshakeNoLatencyStillDropped(t *testing.T) {
	a := hsNode(t, 1, "10.0.0.1/24", "h1", "c1", defs.WGBackendEmbedded)
	b := hsNode(t, 2, "10.0.0.2/24", "h2", "c2", defs.WGBackendEmbedded)
	idToPeer := map[uint]*models.WireGuard{1: a, 2: b}

	c := NewNetworkTopologyCache()
	setHandshake(c, 1, b.PublicKey, 300) // 300s > 180s 阈值 → 判死
	pol := deadThresholdPolicy(c)
	adj := map[uint][]Edge{1: {{to: 2, latency: 30, explicit: false}}}
	ret := filterAdjacencyForSPF([]uint{1, 2}, adj, idToPeer, pol)
	if len(ret[1]) != 0 {
		t.Fatalf("握手过旧判死的边必须剔除, got %d 条", len(ret[1]))
	}
}

// 端到端:relay(有 endpoint) + NAT(无 endpoint),两者握手新鲜但没有任何延迟采样。
// NAT 节点不得被孤立——应拿到经 relay 的路由(线上 29/37 emag/cloud-cluster 的确切场景)。
func TestPlan_FreshHandshakeNoLatency_NATNodeNotIsolated(t *testing.T) {
	relay := hsNode(t, 1, "10.20.0.1/24", "relay.example", "cr", defs.WGBackendEmbedded)
	nat := noEpNode(t, 2, "10.20.0.2/24", "cn", defs.WGBackendEmbedded)
	peers := []*models.WireGuard{relay, nat}

	c := NewNetworkTopologyCache()
	// preconnect 已让两端握上手(relay 端能看到 NAT 的握手,反之亦然),但没有延迟采样。
	setHandshake(c, 1, nat.PublicKey, 30)
	setHandshake(c, 2, relay.PublicKey, 30)

	pol := deadThresholdPolicy(c)
	st, _, err := PlanAllowedIPsWithState(NewRouteStateCache(), 1, peers, nil, pol, time.Now())
	if err != nil {
		t.Fatal(err)
	}

	natCfgs := st.PeerConfigs[2]
	if len(natCfgs) == 0 {
		t.Fatal("NAT 节点与 relay 握手新鲜却拿到空 plan → 被孤立(正是线上 bug)")
	}
	gotRelayRoute := false
	for _, pc := range natCfgs {
		if pc.GetId() == 1 && lo.Contains(pc.GetAllowedIps(), "10.20.0.1/32") {
			gotRelayRoute = true
		}
	}
	if !gotRelayRoute {
		t.Errorf("NAT 节点应拿到 relay(10.20.0.1/32)的路由, got %+v", natCfgs)
	}
}

func hsNode(t *testing.T, id uint, addr, host, agentID, backend string) *models.WireGuard {
	t.Helper()
	priv, err := wgtypes.GeneratePrivateKey()
	if err != nil {
		t.Fatal(err)
	}
	w := &models.WireGuard{WireGuardEntity: &models.WireGuardEntity{
		AgentID: lo.ToPtr(agentID), PrivateKey: priv.String(), PublicKey: priv.PublicKey().String(), LocalAddress: addr, BackendType: backend,
	}}
	w.ID = id
	w.AdvertisedEndpoints = []*models.Endpoint{{EndpointEntity: &models.EndpointEntity{
		Host: host, Port: 51820, Type: "udp", WireGuardID: lo.ToPtr(id), AgentID: agentID,
	}}}
	return w
}

// setHandshake 让 fromWGID 的 runtime 记录“它与 目标公钥的最近一次握手在 ageSec 秒前”。
func setHandshake(c *networkTopologyCache, fromWGID uint, toPublicKey string, ageSec int64) {
	hs := time.Now().Unix() - ageSec
	c.SetRuntimeInfo(fromWGID, &pb.WGDeviceRuntimeInfo{
		Peers: []*pb.WGPeerRuntimeInfo{{
			PublicKey:            toPublicKey,
			LastHandshakeTimeSec: uint64(hs),
		}},
	})
}

func deadThresholdPolicy(c *networkTopologyCache) RoutingPolicy {
	pol := DefaultRoutingPolicy(nil, c, nil)
	pol.HandshakeDeadThreshold = 180 * time.Second
	return pol
}

func TestDefaultRoutingPolicy_PreservesIdleHandshakeDuringReportDelay(t *testing.T) {
	a := hsNode(t, 1, "10.0.0.1/24", "h1", "c1", defs.WGBackendKernel)
	b := hsNode(t, 2, "10.0.0.2/24", "h2", "c2", defs.WGBackendEmbedded)
	idToPeer := map[uint]*models.WireGuard{1: a, 2: b}
	c := NewNetworkTopologyCache()
	policy := DefaultRoutingPolicy(nil, c, nil)
	adj := map[uint][]Edge{1: {{to: 2, latency: 1, explicit: true}}}

	// 空闲重握手最多约180秒，再加60秒上报延迟，旧快照仍应保留链路。
	setHandshake(c, 1, b.PublicKey, 240)
	if got := filterAdjacencyForSPF([]uint{1, 2}, adj, idToPeer, policy); len(got[1]) != 1 {
		t.Fatal("healthy idle link was removed while waiting for the refreshed handshake report")
	}
	setHandshake(c, 1, b.PublicKey, 360)
	if got := filterAdjacencyForSPF([]uint{1, 2}, adj, idToPeer, policy); len(got[1]) != 0 {
		t.Fatal("link without a fresh handshake for six minutes must be removed")
	}
}

// edgeHandshakeDead:握手过旧超阈值→死;够新→活;无握手数据→不判死(不误伤)。
func TestEdgeHandshakeDead(t *testing.T) {
	a := hsNode(t, 1, "10.0.0.1/24", "h1", "c1", defs.WGBackendEmbedded)
	b := hsNode(t, 2, "10.0.0.2/24", "h2", "c2", defs.WGBackendKernel) // kernel:证明与传输无关
	idToPeer := map[uint]*models.WireGuard{1: a, 2: b}

	t.Run("stale handshake -> dead", func(t *testing.T) {
		c := NewNetworkTopologyCache()
		setHandshake(c, 1, b.PublicKey, 300) // 300s > 180s
		if !edgeHandshakeDead(1, 2, idToPeer, deadThresholdPolicy(c)) {
			t.Fatal("握手 300s 前(超 180s 阈值)必须判死")
		}
	})

	t.Run("fresh handshake -> alive", func(t *testing.T) {
		c := NewNetworkTopologyCache()
		setHandshake(c, 1, b.PublicKey, 30) // 30s < 180s
		if edgeHandshakeDead(1, 2, idToPeer, deadThresholdPolicy(c)) {
			t.Fatal("握手 30s 前(在阈值内)不应判死")
		}
	})

	t.Run("no handshake data -> not dead", func(t *testing.T) {
		c := NewNetworkTopologyCache()
		if edgeHandshakeDead(1, 2, idToPeer, deadThresholdPolicy(c)) {
			t.Fatal("无握手数据不得误判死(新建/未探测的边)")
		}
	})

	t.Run("threshold disabled -> never dead", func(t *testing.T) {
		c := NewNetworkTopologyCache()
		setHandshake(c, 1, b.PublicKey, 100000)
		pol := DefaultRoutingPolicy(nil, c, nil)
		pol.HandshakeDeadThreshold = 0
		if edgeHandshakeDead(1, 2, idToPeer, pol) {
			t.Fatal("阈值=0(关闭)时不判死")
		}
	})
}

// filterAdjacencyForSPF 必须剔除握手判死的边——即使它有健康的探测延迟(UDP 被封时 endpoint
// ICMP 仍通,latency 看着很好),握手过旧才是隧道真死的权威证据。
func TestFilterAdjacencyForSPF_RemovesHandshakeDeadEdge(t *testing.T) {
	a := hsNode(t, 1, "10.0.0.1/24", "h1", "c1", defs.WGBackendEmbedded)
	b := hsNode(t, 2, "10.0.0.2/24", "h2", "c2", defs.WGBackendKernel)
	idToPeer := map[uint]*models.WireGuard{1: a, 2: b}

	c := NewNetworkTopologyCache()
	// 探测显示这条边延迟很低(健康假象)
	c.SetRuntimeInfo(1, makeRuntimeInfo(map[uint32]uint32{2: 1}, map[uint32]uint32{2: 1}))
	// 但握手已 300s 未刷新 -> 隧道实际已死
	setHandshake(c, 1, b.PublicKey, 300)

	pol := deadThresholdPolicy(c)
	adj := map[uint][]Edge{1: {{to: 2, latency: 1, explicit: false}}}
	ret := filterAdjacencyForSPF([]uint{1, 2}, adj, idToPeer, pol)
	if len(ret[1]) != 0 {
		t.Fatalf("握手判死的边必须被剔除(即便探测延迟健康),got %d 条", len(ret[1]))
	}
}

// 显式 link 同样受握手判死约束(死了就不能再作为转发路径)。
func TestFilterAdjacencyForSPF_RemovesHandshakeDeadExplicitEdge(t *testing.T) {
	a := hsNode(t, 1, "10.0.0.1/24", "h1", "c1", defs.WGBackendEmbedded)
	b := hsNode(t, 2, "10.0.0.2/24", "h2", "c2", defs.WGBackendEmbedded)
	idToPeer := map[uint]*models.WireGuard{1: a, 2: b}

	c := NewNetworkTopologyCache()
	setHandshake(c, 1, b.PublicKey, 300)
	pol := deadThresholdPolicy(c)

	adj := map[uint][]Edge{1: {{to: 2, latency: 5, explicit: true}}}
	ret := filterAdjacencyForSPF([]uint{1, 2}, adj, idToPeer, pol)
	if len(ret[1]) != 0 {
		t.Fatalf("握手判死的显式边也必须被剔除, got %d 条", len(ret[1]))
	}
}

// usedEdgesAlive:在用边握手过旧 -> 判死 -> 打破冷却重算。
func TestUsedEdgesAlive_HandshakeDeadBreaksCooldown(t *testing.T) {
	a := hsNode(t, 2, "10.0.0.2/24", "h2", "c2", defs.WGBackendKernel)
	b := hsNode(t, 3, "10.0.0.3/24", "h3", "c3", defs.WGBackendEmbedded)
	idToPeer := map[uint]*models.WireGuard{2: a, 3: b}

	c := NewNetworkTopologyCache()
	setHandshake(c, 2, b.PublicKey, 300)
	pol := deadThresholdPolicy(c)

	used := map[EdgeKey]struct{}{NormalizeEdgeKey(2, 3): {}}
	if usedEdgesAlive(used, idToPeer, pol) {
		t.Fatal("在用边握手过旧却判定存活 -> 冷却复用 -> 永不重算")
	}

	// 握手够新则仍存活
	c2 := NewNetworkTopologyCache()
	setHandshake(c2, 2, b.PublicKey, 20)
	if !usedEdgesAlive(used, idToPeer, deadThresholdPolicy(c2)) {
		t.Fatal("握手够新的在用边应判存活")
	}
}

// 端到端:kernel(wgb) 到 wgc 的隧道握手判死后,计划器把 wgc 的路由改经 wga 中继,
// 且 kernel 节点绝不因“无法被 virt TCP 探测”而被孤立(wgb->wga 靠握手新鲜保持存活)。
func TestHandshakeDead_KernelRelayReroute(t *testing.T) {
	wga := hsNode(t, 1, "10.99.0.1/24", "172.17.0.6", "cga", defs.WGBackendEmbedded)
	wgb := hsNode(t, 2, "10.99.0.2/24", "172.17.0.7", "cgb", defs.WGBackendKernel)
	wgc := hsNode(t, 3, "10.99.0.3/24", "172.17.0.8", "cgc", defs.WGBackendEmbedded)
	peers := []*models.WireGuard{wga, wgb, wgc}

	c := NewNetworkTopologyCache()
	// 所有边都有健康的探测延迟(endpoint 物理可达),握手另设。
	base := func(id uint, ep, virt map[uint32]uint32) *pb.WGDeviceRuntimeInfo {
		return makeRuntimeInfo(ep, virt)
	}
	_ = base
	// endpoint/virt 探测:全部“看着健康”——正是要证明握手才是判死依据。
	// wga: 与 wgb、wgc 均近期握手
	c.SetRuntimeInfo(1, withHandshakes(makeRuntimeInfo(map[uint32]uint32{2: 1, 3: 1}, map[uint32]uint32{2: 1, 3: 1}),
		map[string]int64{wgb.PublicKey: 20, wgc.PublicKey: 20}))
	// wgb(kernel): 与 wga 近期握手,但与 wgc 握手已 300s(隧道死)
	c.SetRuntimeInfo(2, withHandshakes(makeRuntimeInfo(map[uint32]uint32{1: 1, 3: 1}, map[uint32]uint32{1: 1, 3: 1}),
		map[string]int64{wga.PublicKey: 20, wgc.PublicKey: 300}))
	// wgc: 与 wga 近期握手,与 wgb 握手已 300s
	c.SetRuntimeInfo(3, withHandshakes(makeRuntimeInfo(map[uint32]uint32{1: 1, 2: 1}, map[uint32]uint32{1: 1, 2: 1}),
		map[string]int64{wga.PublicKey: 20, wgb.PublicKey: 300}))

	pol := deadThresholdPolicy(c)
	st, _, err := PlanAllowedIPsWithState(NewRouteStateCache(), 1, peers, nil, pol, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	cfgs := st.PeerConfigs[2] // wgb
	if len(cfgs) == 0 {
		t.Fatal("kernel 节点 wgb 不得被孤立(它到 wga 的握手是新鲜的)")
	}
	viaWGA := false
	for _, pc := range cfgs {
		if pc.GetId() == 1 && lo.Contains(pc.GetAllowedIps(), "10.99.0.3/32") {
			viaWGA = true
		}
		if pc.GetId() == 3 {
			t.Errorf("wgb 到 wgc 的直连边握手已死,不应再直连 wgc, allowed=%v", pc.GetAllowedIps())
		}
	}
	if !viaWGA {
		t.Errorf("wgb 到 wgc(10.99.0.3/32)应改经 wga 中继(挂在 wga peer 上)")
	}
}

// withHandshakes 在既有 runtime 上补一组 peer 握手时间(公钥 -> ageSec 前)。
func withHandshakes(ri *pb.WGDeviceRuntimeInfo, ages map[string]int64) *pb.WGDeviceRuntimeInfo {
	now := time.Now().Unix()
	for cid, age := range ages {
		ri.Peers = append(ri.Peers, &pb.WGPeerRuntimeInfo{
			PublicKey:            cid,
			LastHandshakeTimeSec: uint64(now - age),
		})
	}
	return ri
}

func zeroHandshakeRuntime(toPublicKey string, toWGID uint32) *pb.WGDeviceRuntimeInfo {
	return &pb.WGDeviceRuntimeInfo{
		Peers:   []*pb.WGPeerRuntimeInfo{{PublicKey: toPublicKey}},
		PingMap: map[uint32]uint32{toWGID: 5},
	}
}

func handshakeTestNodes(t *testing.T) (*models.WireGuard, *models.WireGuard, map[uint]*models.WireGuard) {
	t.Helper()
	a := hsNode(t, 1, "10.0.0.1/24", "h1", "c1", defs.WGBackendEmbedded)
	b := hsNode(t, 2, "10.0.0.2/24", "h2", "c2", defs.WGBackendEmbedded)
	return a, b, map[uint]*models.WireGuard{1: a, 2: b}
}

func bidirectionalHandshakeTestLinks() []*models.WireGuardLink {
	link := func(from, to uint) *models.WireGuardLink {
		return &models.WireGuardLink{WireGuardLinkEntity: &models.WireGuardLinkEntity{
			FromWireGuardID: from,
			ToWireGuardID:   to,
			Active:          true,
			LatencyMs:       5,
			UpBandwidthMbps: 100,
		}}
	}
	return []*models.WireGuardLink{link(1, 2), link(2, 1)}
}

func runtimeWithPeerHandshakes(toPublicKey string, handshakes ...[2]uint64) *pb.WGDeviceRuntimeInfo {
	peers := make([]*pb.WGPeerRuntimeInfo, 0, len(handshakes))
	for _, handshake := range handshakes {
		peers = append(peers, &pb.WGPeerRuntimeInfo{
			PublicKey:             toPublicKey,
			LastHandshakeTimeSec:  handshake[0],
			LastHandshakeTimeNsec: handshake[1],
		})
	}
	return &pb.WGDeviceRuntimeInfo{
		Peers:   peers,
		PingMap: map[uint32]uint32{2: 5},
	}
}

func TestFilterAdjacencyForSPF_ObservedZeroHandshakeDropsEdge(t *testing.T) {
	_, b, idToPeer := handshakeTestNodes(t)

	for _, explicit := range []bool{true, false} {
		t.Run(map[bool]string{true: "explicit", false: "inferred"}[explicit], func(t *testing.T) {
			cache := NewNetworkTopologyCache()
			cache.SetRuntimeInfo(1, zeroHandshakeRuntime(b.PublicKey, 2))
			policy := deadThresholdPolicy(cache)
			adj := map[uint][]Edge{1: {{to: 2, latency: 5, explicit: explicit}}}

			filtered := filterAdjacencyForSPF([]uint{1, 2}, adj, idToPeer, policy)

			if len(filtered[1]) != 0 {
				t.Fatalf("observed peer with zero handshake entered SPF: %+v", filtered[1])
			}
		})
	}
}

func TestUsedEdgesAlive_ObservedZeroHandshakeBreaksCooldown(t *testing.T) {
	a, b, idToPeer := handshakeTestNodes(t)
	peers := []*models.WireGuard{a, b}
	links := bidirectionalHandshakeTestLinks()
	topology := NewNetworkTopologyCache()
	policy := deadThresholdPolicy(topology)
	cache := NewRouteStateCache()
	t0 := time.Unix(1_000, 0)

	first, _, err := PlanAllowedIPsWithState(cache, 1, peers, links, policy, t0)
	if err != nil {
		t.Fatal(err)
	}
	if len(first.UsedEdges) == 0 {
		t.Fatal("precondition failed: initial compatible plan has no used edge")
	}

	topology.SetRuntimeInfo(1, zeroHandshakeRuntime(b.PublicKey, 2))
	if usedEdgesAlive(first.UsedEdges, idToPeer, policy) {
		t.Fatal("observed zero-handshake used edge was considered alive")
	}

	second, _, err := PlanAllowedIPsWithState(cache, 1, peers, links, policy, t0.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if second == first {
		t.Fatal("observed zero-handshake used edge did not break cooldown reuse")
	}
}

func TestPlanWithState_ObservedZeroHandshakeOnlyLeavesPreconnectAdjacency(t *testing.T) {
	a, b, _ := handshakeTestNodes(t)
	peers := []*models.WireGuard{a, b}

	for _, explicit := range []bool{true, false} {
		t.Run(map[bool]string{true: "explicit", false: "inferred"}[explicit], func(t *testing.T) {
			topology := NewNetworkTopologyCache()
			topology.SetRuntimeInfo(1, zeroHandshakeRuntime(b.PublicKey, 2))
			topology.SetRuntimeInfo(2, zeroHandshakeRuntime(a.PublicKey, 1))
			var links []*models.WireGuardLink
			if explicit {
				links = bidirectionalHandshakeTestLinks()
			}

			state, _, err := PlanAllowedIPsWithState(
				NewRouteStateCache(), 1, peers, links, deadThresholdPolicy(topology), time.Now(),
			)
			if err != nil {
				t.Fatal(err)
			}
			if len(state.UsedEdges) != 0 {
				t.Fatalf("observed zero-handshake edge entered UsedEdges: %v", state.UsedEdges)
			}
			for _, owner := range []uint{1, 2} {
				if len(state.PeerConfigs[owner]) != 0 {
					t.Fatalf("node %d received business route for zero-handshake edge: %+v", owner, state.PeerConfigs[owner])
				}
				edges := state.Adjs[owner]
				if len(edges) != 1 || edges[0].to != 3-owner {
					t.Fatalf("node %d lost full preconnect adjacency, got %+v", owner, edges)
				}
			}
		})
	}
}

func TestObservedPeerHandshakeAggregation_IsOrderIndependent(t *testing.T) {
	_, b, idToPeer := handshakeTestNodes(t)
	now := uint64(time.Now().Unix())
	zero := [2]uint64{0, 0}
	nsecOnly := [2]uint64{0, 1}
	stale := [2]uint64{now - 300, 0}
	fresh := [2]uint64{now - 30, 0}

	tests := []struct {
		name       string
		handshakes [][2]uint64
		wantUsable bool
	}{
		{name: "nsec without sec is unverified", handshakes: [][2]uint64{nsecOnly}, wantUsable: false},
		{name: "zero then stale uses stale", handshakes: [][2]uint64{zero, stale}, wantUsable: false},
		{name: "stale then zero uses stale", handshakes: [][2]uint64{stale, zero}, wantUsable: false},
		{name: "zero then fresh uses fresh", handshakes: [][2]uint64{zero, fresh}, wantUsable: true},
		{name: "fresh then zero uses fresh", handshakes: [][2]uint64{fresh, zero}, wantUsable: true},
		{name: "stale then fresh uses latest", handshakes: [][2]uint64{stale, fresh}, wantUsable: true},
		{name: "fresh then stale uses latest", handshakes: [][2]uint64{fresh, stale}, wantUsable: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			topology := NewNetworkTopologyCache()
			topology.SetRuntimeInfo(1, runtimeWithPeerHandshakes(b.PublicKey, tt.handshakes...))
			policy := deadThresholdPolicy(topology)
			adj := map[uint][]Edge{1: {{to: 2, latency: 5, explicit: true}}}

			filtered := filterAdjacencyForSPF([]uint{1, 2}, adj, idToPeer, policy)
			if gotUsable := len(filtered[1]) == 1; gotUsable != tt.wantUsable {
				t.Errorf("SPF usability = %v, want %v; filtered=%+v", gotUsable, tt.wantUsable, filtered[1])
			}

			used := map[EdgeKey]struct{}{NormalizeEdgeKey(1, 2): {}}
			if gotAlive := usedEdgesAlive(used, idToPeer, policy); gotAlive != tt.wantUsable {
				t.Errorf("cooldown liveness = %v, want %v", gotAlive, tt.wantUsable)
			}
		})
	}
}

func TestFilterAdjacencyForSPF_AnyFreshHandshakeKeepsEdge(t *testing.T) {
	a, b, idToPeer := handshakeTestNodes(t)

	for _, explicit := range []bool{true, false} {
		t.Run(map[bool]string{true: "explicit", false: "inferred"}[explicit], func(t *testing.T) {
			cache := NewNetworkTopologyCache()
			cache.SetRuntimeInfo(1, zeroHandshakeRuntime(b.PublicKey, 2))
			setHandshake(cache, 2, a.PublicKey, 30)
			policy := deadThresholdPolicy(cache)
			adj := map[uint][]Edge{1: {{to: 2, latency: 5, explicit: explicit}}}

			filtered := filterAdjacencyForSPF([]uint{1, 2}, adj, idToPeer, policy)

			if len(filtered[1]) != 1 {
				t.Fatalf("fresh handshake on one side should keep edge, got %+v", filtered[1])
			}
		})
	}
}

func TestObservedPeerHandshake_MissingRuntimeRemainsCompatible(t *testing.T) {
	_, _, idToPeer := handshakeTestNodes(t)

	setups := map[string]func(*networkTopologyCache){
		"runtime absent": func(*networkTopologyCache) {},
		"peer absent": func(cache *networkTopologyCache) {
			cache.SetRuntimeInfo(1, &pb.WGDeviceRuntimeInfo{})
			cache.SetRuntimeInfo(2, &pb.WGDeviceRuntimeInfo{})
		},
	}
	for name, setup := range setups {
		t.Run(name, func(t *testing.T) {
			cache := NewNetworkTopologyCache()
			setup(cache)
			policy := deadThresholdPolicy(cache)
			adj := map[uint][]Edge{1: {{to: 2, latency: 5, explicit: true}}}

			filtered := filterAdjacencyForSPF([]uint{1, 2}, adj, idToPeer, policy)
			if len(filtered[1]) != 1 {
				t.Fatalf("missing runtime/peer record must preserve compatibility, got %+v", filtered[1])
			}
			used := map[EdgeKey]struct{}{NormalizeEdgeKey(1, 2): {}}
			if !usedEdgesAlive(used, idToPeer, policy) {
				t.Fatal("missing runtime/peer record incorrectly broke cooldown compatibility")
			}
		})
	}
}

func TestObservedPeerHandshake_AgentInterfacesRemainSeparate(t *testing.T) {
	first := hsNode(t, 2, "10.244.0.2/24", "host", "same-agent", defs.WGBackendEmbedded)
	second := hsNode(t, 3, "10.244.0.3/24", "host", "same-agent", defs.WGBackendEmbedded)
	firstKey, err := first.DerivePublicKey()
	require.NoError(t, err)
	secondKey, err := second.DerivePublicKey()
	require.NoError(t, err)
	cache := NewNetworkTopologyCache()
	cache.SetRuntimeInfo(1, &pb.WGDeviceRuntimeInfo{Peers: []*pb.WGPeerRuntimeInfo{
		{AgentId: "same-agent", PublicKey: (&defs.WireGuardPeerConfig{WireGuardPeerConfig: &pb.WireGuardPeerConfig{PublicKey: firstKey}}).HexPublicKey(), LastHandshakeTimeSec: uint64(time.Now().Unix())},
		{AgentId: "same-agent", PublicKey: secondKey},
	}})
	peers := map[uint]*models.WireGuard{2: first, 3: second}
	policy := DefaultRoutingPolicy(nil, cache, nil)
	require.False(t, getOneWayPeerHandshakeObservation(1, 2, peers, policy).latestSuccessfulAt.IsZero())
	secondObservation := getOneWayPeerHandshakeObservation(1, 3, peers, policy)
	require.True(t, secondObservation.peerObserved)
	require.True(t, secondObservation.latestSuccessfulAt.IsZero(), "sibling interface must not borrow another interface's handshake")
	// external 没有 Agent，仍使用自身公钥匹配运行记录。
	second.AgentID = nil
	require.True(t, getOneWayPeerHandshakeObservation(1, 3, peers, policy).peerObserved)
}

// streamConnections 是 app.ControlConnections 的测试替身:分别控制“控制流是否在线(Get)”与
// “最近一次主配置拉取时间(GetLastSeenAt)”,用于复现两套信号背离的场景。
type streamConnections struct {
	app.ControlConnections
	streamUp map[string]bool
	lastSeen map[string]time.Time
}

func (f *streamConnections) Get(agentID string) *defs.Connector {
	if f.streamUp[agentID] {
		return &defs.Connector{AgentID: agentID}
	}
	return nil
}
func (f *streamConnections) GetLastSeenAt(agentID string) (time.Time, bool) {
	seen, ok := f.lastSeen[agentID]
	return seen, ok
}

// 复现线上 26(vanith-cluster)根因:节点控制流在线(status=ONLINE、答 EVENT_PING、还在 30s 拉 WG
// 配置),但 GetLastSeenAt 只被主配置拉取 RPCPullConfig 刷新——超过 OfflineThreshold(2min)没发生主拉取,
// buildAdjacency 的 online() 就判它离线、剔掉全部边,使它从每个 relay 的 peer/preconnect 配置中消失,
// 永远无法握手。控制流在线才是“master 能否把配置推给它”的权威信号,应据此判活。
func TestBuildAdjacency_StreamOnlineStaleLastSeen_NotExcluded(t *testing.T) {
	relay := hsNode(t, 1, "10.0.0.1/24", "relay.host", "cr", defs.WGBackendEmbedded) // 有 endpoint(relay)
	nat := noEpNode(t, 2, "10.0.0.2/24", "cn", defs.WGBackendEmbedded)               // 无 endpoint(NAT client)
	idToPeer := map[uint]*models.WireGuard{1: relay, 2: nat}
	order := []uint{1, 2}

	cli := &streamConnections{
		streamUp: map[string]bool{"cr": true, "cn": true}, // 两者控制流都在
		lastSeen: map[string]time.Time{
			"cr": time.Now(),
			"cn": time.Now().Add(-10 * time.Minute), // NAT 的主拉取陈旧(>2min)
		},
	}
	pol := DefaultRoutingPolicy(nil, NewNetworkTopologyCache(), cli) // OfflineThreshold 默认 2min

	adj := buildAdjacency(order, idToPeer, nil, pol)

	if len(adj[2]) == 0 {
		t.Fatalf("控制流在线、仅 lastSeen 陈旧的节点被误判离线、从候选图剔除(2→relay 边缺失)")
	}
	hasReverse := false
	for _, e := range adj[1] {
		if e.to == 2 {
			hasReverse = true
		}
	}
	if !hasReverse {
		t.Fatalf("relay 缺到该节点的反向边 → relay 永不把它配成 peer → 永远握不上手")
	}
}

// 反向保护:控制流已断 且 lastSeen 陈旧 → 确实离线,不建边(否则会对着真离线的节点下发无效 peer)。
func TestBuildAdjacency_NoStreamStaleLastSeen_Excluded(t *testing.T) {
	relay := hsNode(t, 1, "10.0.0.1/24", "relay.host", "cr", defs.WGBackendEmbedded)
	nat := noEpNode(t, 2, "10.0.0.2/24", "cn", defs.WGBackendEmbedded)
	idToPeer := map[uint]*models.WireGuard{1: relay, 2: nat}
	order := []uint{1, 2}

	cli := &streamConnections{
		streamUp: map[string]bool{"cr": true, "cn": false}, // NAT 控制流断
		lastSeen: map[string]time.Time{
			"cr": time.Now(),
			"cn": time.Now().Add(-10 * time.Minute), // 且 lastSeen 陈旧
		},
	}
	pol := DefaultRoutingPolicy(nil, NewNetworkTopologyCache(), cli)
	adj := buildAdjacency(order, idToPeer, nil, pol)
	for _, e := range adj[1] {
		if e.to == 2 {
			t.Fatalf("控制流断且 lastSeen 陈旧应判离线、不建边")
		}
	}
}

// 反向保护:控制流断但 lastSeen 新鲜 → 回退到 lastSeen 仍判在线(不破坏原有兜底信号)。
func TestBuildAdjacency_NoStreamFreshLastSeen_FallbackOnline(t *testing.T) {
	relay := hsNode(t, 1, "10.0.0.1/24", "relay.host", "cr", defs.WGBackendEmbedded)
	nat := noEpNode(t, 2, "10.0.0.2/24", "cn", defs.WGBackendEmbedded)
	idToPeer := map[uint]*models.WireGuard{1: relay, 2: nat}
	order := []uint{1, 2}

	cli := &streamConnections{
		streamUp: map[string]bool{"cr": true, "cn": false}, // 控制流断
		lastSeen: map[string]time.Time{
			"cr": time.Now(),
			"cn": time.Now().Add(-30 * time.Second), // 但 lastSeen 新鲜(<2min)
		},
	}
	pol := DefaultRoutingPolicy(nil, NewNetworkTopologyCache(), cli)
	adj := buildAdjacency(order, idToPeer, nil, pol)
	if len(adj[2]) == 0 {
		t.Fatalf("控制流虽断但 lastSeen 新鲜,回退兜底应判在线并保留边")
	}
}

func dialPlannerPeer(t *testing.T, id uint, endpoints ...*models.Endpoint) *models.WireGuard {
	t.Helper()
	privateKey, err := wgtypes.GeneratePrivateKey()
	if err != nil {
		t.Fatalf("generate private key: %v", err)
	}
	return &models.WireGuard{
		Model: gormModel(id),
		WireGuardEntity: &models.WireGuardEntity{
			AgentID:      lo.ToPtr(fmt.Sprintf("dial-client-%d", id)),
			PrivateKey:   privateKey.String(),
			LocalAddress: fmt.Sprintf("10.40.0.%d/32", id),
			NetworkID:    1,
		},
		AdvertisedEndpoints: endpoints,
	}
}

func gormModel(id uint) gorm.Model {
	return gorm.Model{ID: id}
}

func dialPlannerEndpoint(id uint, host string) *models.Endpoint {
	return &models.Endpoint{
		Model: gorm.Model{ID: id},
		EndpointEntity: &models.EndpointEntity{
			Host: host,
			Port: 51820,
			Type: "udp",
		},
	}
}

func dialPlannerLink(from, to uint, mode pb.WireGuardLinkDialMode) *models.WireGuardLink {
	return &models.WireGuardLink{WireGuardLinkEntity: &models.WireGuardLinkEntity{
		NetworkID:         1,
		FromWireGuardID:   from,
		ToWireGuardID:     to,
		UpBandwidthMbps:   100,
		DownBandwidthMbps: 100,
		LatencyMs:         10,
		Active:            true,
		DialMode:          mode,
	}}
}

func peerConfigByID(configs []*pb.WireGuardPeerConfig, id uint32) *pb.WireGuardPeerConfig {
	for _, config := range configs {
		if config != nil && config.GetId() == id {
			return config
		}
	}
	return nil
}

func adjacencyDialMode(adjs map[uint][]Edge, from, to uint) (pb.WireGuardLinkDialMode, bool) {
	for _, edge := range adjs[from] {
		if edge.to == to && edge.explicit {
			return edge.dialMode, true
		}
	}
	return 0, false
}

func TestPlanAllowedIPs_PassiveKeepsPeerWithoutEndpointFallback(t *testing.T) {
	peer1 := dialPlannerPeer(t, 1, dialPlannerEndpoint(101, "one.example"))
	peer2 := dialPlannerPeer(t, 2, dialPlannerEndpoint(102, "two.example"))
	links := []*models.WireGuardLink{
		dialPlannerLink(1, 2, pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_PASSIVE),
		dialPlannerLink(2, 1, pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_ACTIVE),
	}

	configs, adjs, err := PlanAllowedIPs([]*models.WireGuard{peer1, peer2}, links, DefaultRoutingPolicy(NewACL(), nil, nil))
	if err != nil {
		t.Fatalf("plan allowed IPs: %v", err)
	}
	passivePeer := peerConfigByID(configs[1], 2)
	if passivePeer == nil {
		t.Fatal("PASSIVE direction must remain an SPF peer")
	}
	if passivePeer.GetEndpoint() != nil {
		t.Fatalf("PASSIVE peer must not use advertised-endpoint fallback, got %+v", passivePeer.GetEndpoint())
	}
	activePeer := peerConfigByID(configs[2], 1)
	if activePeer == nil || activePeer.GetEndpoint() == nil {
		t.Fatalf("ACTIVE reverse direction must dial peer 1, got %+v", activePeer)
	}
	if mode, ok := adjacencyDialMode(adjs, 1, 2); !ok || mode != pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_PASSIVE {
		t.Fatalf("adjacency must expose PASSIVE direction, got mode=%s found=%v", mode, ok)
	}
	if mode, ok := adjacencyDialMode(adjs, 2, 1); !ok || mode != pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_ACTIVE {
		t.Fatalf("adjacency must expose ACTIVE direction, got mode=%s found=%v", mode, ok)
	}
}

func TestPlanAllowedIPs_AutoDirectionStableAcrossInputOrder(t *testing.T) {
	peer10 := dialPlannerPeer(t, 10, dialPlannerEndpoint(110, "ten.example"))
	peer20 := dialPlannerPeer(t, 20, dialPlannerEndpoint(120, "twenty.example"))
	lowToHigh := dialPlannerLink(10, 20, pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_AUTO)
	highToLow := dialPlannerLink(20, 10, pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_UNSPECIFIED)
	legacyEndpointID := uint(999)
	lowToHigh.ToEndpointID = &legacyEndpointID
	lowToHigh.ToEndpoint = dialPlannerEndpoint(legacyEndpointID, "legacy.example")
	policy := DefaultRoutingPolicy(NewACL(), nil, nil)

	for name, links := range map[string][]*models.WireGuardLink{
		"forward input": {lowToHigh, highToLow},
		"reverse input": {highToLow, lowToHigh},
	} {
		t.Run(name, func(t *testing.T) {
			configs, adjs, err := PlanAllowedIPs([]*models.WireGuard{peer20, peer10}, links, policy)
			if err != nil {
				t.Fatalf("plan allowed IPs: %v", err)
			}
			if mode, _ := adjacencyDialMode(adjs, 10, 20); mode != pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_ACTIVE {
				t.Fatalf("lower WG ID side must resolve ACTIVE, got %s", mode)
			}
			if mode, _ := adjacencyDialMode(adjs, 20, 10); mode != pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_PASSIVE {
				t.Fatalf("higher WG ID side must resolve PASSIVE, got %s", mode)
			}
			activeEndpoint := peerConfigByID(configs[10], 20).GetEndpoint()
			if activeEndpoint == nil || activeEndpoint.GetId() != 120 {
				t.Fatalf("resolved ACTIVE side must ignore legacy AUTO endpoint and pick target endpoint, got %+v", activeEndpoint)
			}
			if peerConfigByID(configs[20], 10).GetEndpoint() != nil {
				t.Fatal("resolved PASSIVE side must receive no endpoint")
			}
			for _, edge := range adjs[10] {
				if edge.to == 20 && edge.toEndpoint != nil {
					t.Fatalf("resolved AUTO adjacency must clear legacy endpoint, got %+v", edge.toEndpoint)
				}
			}
		})
	}
}

func TestPlanAllowedIPs_AutoFallsBackToReverseDirection(t *testing.T) {
	peer1 := dialPlannerPeer(t, 1, dialPlannerEndpoint(101, "one.example"))
	peer2 := dialPlannerPeer(t, 2)
	links := []*models.WireGuardLink{
		dialPlannerLink(1, 2, pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_AUTO),
		dialPlannerLink(2, 1, pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_AUTO),
	}

	configs, adjs, err := PlanAllowedIPs([]*models.WireGuard{peer1, peer2}, links, DefaultRoutingPolicy(NewACL(), nil, nil))
	if err != nil {
		t.Fatalf("plan allowed IPs: %v", err)
	}
	if mode, _ := adjacencyDialMode(adjs, 1, 2); mode != pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_PASSIVE {
		t.Fatalf("lower side cannot dial endpoint-less peer and must become PASSIVE, got %s", mode)
	}
	if mode, _ := adjacencyDialMode(adjs, 2, 1); mode != pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_ACTIVE {
		t.Fatalf("reverse side can dial peer 1 and must become ACTIVE, got %s", mode)
	}
	if peerConfigByID(configs[1], 2).GetEndpoint() != nil || peerConfigByID(configs[2], 1).GetEndpoint() == nil {
		t.Fatalf("fallback direction endpoints incorrect: node1=%+v node2=%+v", configs[1], configs[2])
	}
}

func TestPlanAllowedIPs_RejectsInvalidExplicitDialPairs(t *testing.T) {
	peers := []*models.WireGuard{
		dialPlannerPeer(t, 1, dialPlannerEndpoint(101, "one.example")),
		dialPlannerPeer(t, 2, dialPlannerEndpoint(102, "two.example")),
	}
	for name, mode := range map[string]pb.WireGuardLinkDialMode{
		"double active":  pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_ACTIVE,
		"double passive": pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_PASSIVE,
	} {
		t.Run(name, func(t *testing.T) {
			_, _, err := PlanAllowedIPs(peers, []*models.WireGuardLink{
				dialPlannerLink(1, 2, mode),
				dialPlannerLink(2, 1, mode),
			}, DefaultRoutingPolicy(NewACL(), nil, nil))
			if err == nil || !strings.Contains(err.Error(), "dial mode") {
				t.Fatalf("expected invalid dial-mode pair error, got %v", err)
			}
		})
	}
}

func TestPlanAllowedIPs_RejectsUnpairedLinkRecord(t *testing.T) {
	peers := []*models.WireGuard{
		dialPlannerPeer(t, 1, dialPlannerEndpoint(101, "one.example")),
		dialPlannerPeer(t, 2, dialPlannerEndpoint(102, "two.example")),
	}
	_, _, err := PlanAllowedIPs(peers, []*models.WireGuardLink{
		dialPlannerLink(1, 2, pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_ACTIVE),
	}, DefaultRoutingPolicy(NewACL(), nil, nil))
	if err == nil || !strings.Contains(err.Error(), "missing reverse") {
		t.Fatalf("expected missing reverse link error, got %v", err)
	}
}

func TestPlanAllowedIPs_DoesNotFilterUnpairedLinkWithUnknownMember(t *testing.T) {
	peers := []*models.WireGuard{
		dialPlannerPeer(t, 1, dialPlannerEndpoint(101, "one.example")),
		dialPlannerPeer(t, 2, dialPlannerEndpoint(102, "two.example")),
	}
	_, _, err := PlanAllowedIPs(peers, []*models.WireGuardLink{
		dialPlannerLink(1, 99, pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_ACTIVE),
	}, DefaultRoutingPolicy(NewACL(), nil, nil))
	if err == nil || !strings.Contains(err.Error(), "missing reverse") {
		t.Fatalf("unknown member must remain subject to strict pair validation, got %v", err)
	}
}

func TestPlanAllowedIPs_AutoRejectsPairWithoutCompatibleEndpoint(t *testing.T) {
	peers := []*models.WireGuard{dialPlannerPeer(t, 1), dialPlannerPeer(t, 2)}
	_, _, err := PlanAllowedIPs(peers, []*models.WireGuardLink{
		dialPlannerLink(1, 2, pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_AUTO),
		dialPlannerLink(2, 1, pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_AUTO),
	}, DefaultRoutingPolicy(NewACL(), nil, nil))
	if err == nil || !strings.Contains(err.Error(), "compatible endpoint") {
		t.Fatalf("expected compatible-endpoint configuration error, got %v", err)
	}
}

// buildLineTopology3 构造 3 节点线型拓扑：1-2、2-3 显式双向 link，无 1-3。
// 三个节点都带 endpoint，保证显式 link 可以建立（buildAdjacency 要求至少一侧有 endpoint）；
// 由于测试统一使用 nil NetworkTopologyCache，推断边会被 filterAdjacencyForSPF 整体剔除，
// 因此不会意外出现 1-3 直连边。
func buildLineTopology3(t *testing.T) ([]*models.WireGuard, []*models.WireGuardLink) {
	t.Helper()

	makeNode := func(id uint, addr string) *models.WireGuard {
		priv, err := wgtypes.GeneratePrivateKey()
		if err != nil {
			t.Fatalf("GeneratePrivateKey: %v", err)
		}
		wg := &models.WireGuard{WireGuardEntity: &models.WireGuardEntity{
			AgentID:      lo.ToPtr("c"),
			PrivateKey:   priv.String(),
			LocalAddress: addr,
		}}
		wg.ID = id
		wg.AdvertisedEndpoints = []*models.Endpoint{
			{EndpointEntity: &models.EndpointEntity{
				Host:        "redacted.example",
				Port:        61820,
				Type:        "ws",
				WireGuardID: lo.ToPtr(id),
				AgentID:     "c",
			}},
		}
		return wg
	}

	peers := []*models.WireGuard{
		makeNode(1, "10.0.0.1/24"),
		makeNode(2, "10.0.0.2/24"),
		makeNode(3, "10.0.0.3/24"),
	}

	link := func(from, to uint) *models.WireGuardLink {
		return &models.WireGuardLink{WireGuardLinkEntity: &models.WireGuardLinkEntity{
			FromWireGuardID: from,
			ToWireGuardID:   to,
			UpBandwidthMbps: 100,
			LatencyMs:       10,
			Active:          true,
		}}
	}
	links := []*models.WireGuardLink{
		link(1, 2), link(2, 1),
		link(2, 3), link(3, 2),
	}

	return peers, links
}

// nodeHasAllowedCIDR 检查 owner 节点的某个 peer AllowedIPs 集合中是否包含 cidr。
func nodeHasAllowedCIDR(cfgs []*pb.WireGuardPeerConfig, cidr string) bool {
	for _, pc := range cfgs {
		if pc == nil {
			continue
		}
		if lo.Contains(pc.GetAllowedIps(), cidr) {
			return true
		}
	}
	return false
}

func TestEdgeWeight_PinnedDiscount(t *testing.T) {
	p := DefaultRoutingPolicy(nil, nil, nil)
	p.PinnedEdgeDiscount = 0.8
	p.PinnedEdges = map[EdgeKey]struct{}{NormalizeEdgeKey(1, 2): {}}

	e := Edge{to: 2, latency: 100, upMbps: 100}
	base := p.EdgeWeight(1, Edge{to: 3, latency: 100, upMbps: 100}, nil) // 未钉边
	pinned := p.EdgeWeight(1, e, nil)                                    // 钉边 1-2

	if pinned >= base {
		t.Fatalf("pinned edge must be cheaper: pinned=%v base=%v", pinned, base)
	}
	if got, want := pinned/base, 0.8; got < want-0.01 || got > want+0.01 {
		t.Fatalf("discount ratio=%v want 0.8", got)
	}
}

func TestEdgeWeight_PinnedDirectionInsensitive(t *testing.T) {
	p := DefaultRoutingPolicy(nil, nil, nil)
	p.PinnedEdgeDiscount = 0.8
	p.PinnedEdges = map[EdgeKey]struct{}{NormalizeEdgeKey(2, 1): {}} // 反向登记

	w12 := p.EdgeWeight(1, Edge{to: 2, latency: 100, upMbps: 100}, nil)
	w21 := p.EdgeWeight(2, Edge{to: 1, latency: 100, upMbps: 100}, nil)
	if w12 != w21 {
		t.Fatalf("pinning must be undirected: %v vs %v", w12, w21)
	}
}

func TestEdgeWeight_ZeroDiscountDisabled(t *testing.T) {
	// 边界：PinnedEdgeDiscount=0（未配置）不得把权重清零
	p := DefaultRoutingPolicy(nil, nil, nil)
	p.PinnedEdgeDiscount = 0
	p.PinnedEdges = map[EdgeKey]struct{}{NormalizeEdgeKey(1, 2): {}}
	if w := p.EdgeWeight(1, Edge{to: 2, latency: 100, upMbps: 100}, nil); w <= 0 {
		t.Fatalf("zero discount must be treated as no-discount, got %v", w)
	}
}

func TestComputeAllowedIPs_ExcludesNonRelayIntermediate(t *testing.T) {
	// 线型拓扑 1-2、2-3 显式 link，无 1-3。
	peers, links := buildLineTopology3(t)

	// 情况 A：全部可中继 → 1 能经 2 到 3
	policyA := DefaultRoutingPolicy(nil, nil, nil)
	policyA.RelayCapable = func(id uint) bool { return true }
	cfgsA, _, err := PlanAllowedIPs(peers, links, policyA)
	if err != nil {
		t.Fatal(err)
	}
	if !nodeHasAllowedCIDR(cfgsA[1], "10.0.0.3/32") {
		t.Fatalf("baseline: node1 must reach node3 via relay 2")
	}

	// 情况 B：节点 2 不可中继 → 1 到 3 无路
	policyB := DefaultRoutingPolicy(nil, nil, nil)
	policyB.RelayCapable = func(id uint) bool { return id != 2 }
	cfgsB, _, err := PlanAllowedIPs(peers, links, policyB)
	if err != nil {
		t.Fatal(err)
	}
	if nodeHasAllowedCIDR(cfgsB[1], "10.0.0.3/32") {
		t.Fatalf("node1 must NOT reach node3 through non-relay node2")
	}
	// 但 1-2、2-3 直连仍在
	if !nodeHasAllowedCIDR(cfgsB[1], "10.0.0.2/32") {
		t.Fatalf("direct edge 1-2 must survive")
	}
	// u != src 豁免：不可中继节点自己的 Dijkstra 不受排除影响，仍能路由自身直连流量
	if !nodeHasAllowedCIDR(cfgsB[2], "10.0.0.1/32") || !nodeHasAllowedCIDR(cfgsB[2], "10.0.0.3/32") {
		t.Fatalf("non-relay node must still route its own direct traffic to both neighbors")
	}

	// 情况 C：只有节点 2 可中继（端点 1、3 都不可中继）→ 1↔3 仍必须经 2 可达。
	// 该断言直接依赖 u != src 豁免：src=1 自身不可中继，但其 Dijkstra 必须仍从源点向外扩展；
	// 若豁免被移除（guard 里去掉 u != src），src=1/src=3 的计算会在起点即中止，1→3 路由丢失。
	// （情况 B 对 cfgsB[2] 的断言无法单独覆盖此点：邻居 run 的入站源集合会回填 node2 的 peer 配置。）
	policyC := DefaultRoutingPolicy(nil, nil, nil)
	policyC.RelayCapable = func(id uint) bool { return id == 2 }
	cfgsC, _, err := PlanAllowedIPs(peers, links, policyC)
	if err != nil {
		t.Fatal(err)
	}
	if !nodeHasAllowedCIDR(cfgsC[1], "10.0.0.3/32") {
		t.Fatalf("non-relay source node1 must still originate multi-hop traffic to node3 via relay 2 (u != src exemption)")
	}
	if !nodeHasAllowedCIDR(cfgsC[3], "10.0.0.1/32") {
		t.Fatalf("non-relay source node3 must still originate multi-hop traffic to node1 via relay 2 (u != src exemption)")
	}
}

// 传输能力过滤(spec §4.3):ws-only 节点与 kernel 节点之间不得成边;udp 边不受影响。
func TestBuildAdjacencyTransportFilter(t *testing.T) {
	kern := wgNode(1, defs.WGBackendKernel, defs.WGMemberManaged)
	wsOnly := wgNode(2, "", defs.WGMemberManaged, wsEP("b"))
	udpNode := wgNode(3, "", defs.WGMemberManaged, udpEP("c"))

	idToPeer := map[uint]*models.WireGuard{1: kern, 2: wsOnly, 3: udpNode}
	order := []uint{1, 2, 3}
	policy := DefaultRoutingPolicy(NewACL(), nil, nil)

	adj := buildAdjacency(order, idToPeer, nil, policy)

	for _, e := range adj[1] {
		if e.to == 2 {
			t.Fatal("kernel->ws-only edge must be filtered out")
		}
	}
	for _, e := range adj[2] {
		if e.to == 1 {
			t.Fatal("ws-only->kernel edge must be filtered out")
		}
	}
	foundKernToUDP := false
	for _, e := range adj[1] {
		if e.to == 3 {
			foundKernToUDP = true
		}
	}
	if !foundKernToUDP {
		t.Fatal("kernel->udp edge must survive")
	}
}

// 显式链路指定 ws endpoint 且一端为 kernel:链路整体不可用。
func TestBuildAdjacencyExplicitWsLinkWithKernelPeer(t *testing.T) {
	kern := wgNode(1, defs.WGBackendKernel, defs.WGMemberManaged)
	emb := wgNode(2, "", defs.WGMemberManaged, wsEP("b"))
	idToPeer := map[uint]*models.WireGuard{1: kern, 2: emb}
	links := []*models.WireGuardLink{{
		WireGuardLinkEntity: &models.WireGuardLinkEntity{
			FromWireGuardID: 1, ToWireGuardID: 2, Active: true,
		},
		ToEndpoint: emb.AdvertisedEndpoints[0],
	}}
	policy := DefaultRoutingPolicy(NewACL(), nil, nil)

	adj := buildAdjacency([]uint{1, 2}, idToPeer, links, policy)
	for _, e := range adj[1] {
		if e.to == 2 && e.explicit {
			t.Fatal("explicit ws link touching kernel peer must be dropped")
		}
	}
}

// TestPlanAllowedIPs_ClearsPeerEndpointWhenCapabilityDisjoint 锁定 computeAllowedIPs 里的防御行
// (routing_planner.go: `if picked == nil { base.Endpoint = nil }`)：去掉它，AsBasePeerConfig 内部
// "AdvertisedEndpoints[0] fallback" 会把 kernel 节点的 peer endpoint 错误下发成对端的 ws
// endpoint，绕过传输能力过滤(spec §4.3)。
//
// 拓扑刻意只用"推断边"（不传 links）触发 buildAdjacency 的方向不对称：kernel 节点自己广播了一个
// udp endpoint，使得 buildAdjacency 内 to=kernel 这一轮的 usableEndpoints(wsOnly, kernel) 判定
// 通过（wsOnly 能用 udp 连 kernel），于是把 "kernel->wsOnly" 这条从 kernel 视角实际不可用的边
// 也建了起来（该方向只检查了 usableEndpoints(from, to) 单向，未检查反向）。这条边活到
// computeAllowedIPs 阶段，pickPeerEndpoint(kernel, wsOnly, nil) 才会在这里合法地返回 nil。
func TestPlanAllowedIPs_ClearsPeerEndpointWhenCapabilityDisjoint(t *testing.T) {
	priv1, err := wgtypes.GeneratePrivateKey()
	if err != nil {
		t.Fatalf("generate private key: %v", err)
	}
	priv2, err := wgtypes.GeneratePrivateKey()
	if err != nil {
		t.Fatalf("generate private key: %v", err)
	}

	kern := wgNode(1, defs.WGBackendKernel, defs.WGMemberManaged, udpEP("k"))
	kern.AgentID = lo.ToPtr("c1")
	kern.PrivateKey = priv1.String()
	kern.LocalAddress = "10.0.0.1/32"

	wsOnly := wgNode(2, "", defs.WGMemberManaged, wsEP("w"))
	wsOnly.AgentID = lo.ToPtr("c2")
	wsOnly.PrivateKey = priv2.String()
	wsOnly.LocalAddress = "10.0.0.2/32"

	peers := []*models.WireGuard{kern, wsOnly}

	// 双向都要有探测延迟数据，否则 filterAdjacencyForSPF 会把推断边整体剔除。
	cache := &fakeTopologyCache{
		lat: map[[2]uint]uint32{
			{1, 2}: 10,
			{2, 1}: 10,
		},
	}
	policy := DefaultRoutingPolicy(NewACL(), cache, nil)

	peerCfgs, _, err := PlanAllowedIPs(peers, nil, policy)
	if err != nil {
		t.Fatalf("PlanAllowedIPs err: %v", err)
	}

	found := false
	for _, pc := range peerCfgs[1] {
		if pc == nil || pc.GetId() != 2 {
			continue
		}
		found = true
		if pc.GetEndpoint() != nil {
			t.Fatalf("kernel node1's peer config for ws-only node2 must have nil endpoint (capability disjoint), got %+v", pc.GetEndpoint())
		}
	}
	if !found {
		t.Fatal("expected node1(kernel) to have a direct peer config entry for node2(ws-only); topology construction assumption broke, test no longer exercises the target code path")
	}
}

func extNode(id, apID uint) *models.WireGuard {
	priv, _ := wgtypes.GeneratePrivateKey()
	return &models.WireGuard{
		Model: gorm.Model{ID: id},
		WireGuardEntity: &models.WireGuardEntity{
			Name:            "ext",
			MemberKind:      defs.WGMemberExternal,
			AccessPointWGID: &apID,
			PublicKey:       priv.PublicKey().String(),
			LocalAddress:    "10.0.0.100/24",
		},
	}
}

func managedNode(id uint, addr string, eps ...*models.Endpoint) *models.WireGuard {
	priv, _ := wgtypes.GeneratePrivateKey()
	return &models.WireGuard{
		Model: gorm.Model{ID: id},
		WireGuardEntity: &models.WireGuardEntity{
			Name:         "m",
			PrivateKey:   priv.String(),
			LocalAddress: addr,
		},
		AdvertisedEndpoints: eps,
	}
}

// external 唯一的边指向接入点,且为双向静态边(无需探测数据)
func TestExternalLeafHasOnlyAccessPointEdge(t *testing.T) {
	ap := managedNode(1, "10.0.0.1/24", udpEP("ap"))
	other := managedNode(2, "10.0.0.2/24", udpEP("other"))
	ext := extNode(3, 1)

	idToPeer := map[uint]*models.WireGuard{1: ap, 2: other, 3: ext}
	policy := DefaultRoutingPolicy(NewACL(), nil, nil)
	adj := buildAdjacency([]uint{1, 2, 3}, idToPeer, nil, policy)

	if len(adj[3]) != 1 || adj[3][0].to != 1 {
		t.Fatalf("external must have exactly one edge to its access point, got %+v", adj[3])
	}
	if adj[3][0].dialMode != pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_ACTIVE {
		t.Fatalf("external must actively dial its access point, got %s", adj[3][0].dialMode)
	}
	foundAPToExt := false
	for _, e := range adj[1] {
		if e.to == 3 {
			foundAPToExt = true
			if e.dialMode != pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_PASSIVE {
				t.Fatalf("access point must passively accept external, got %s", e.dialMode)
			}
		}
	}
	if !foundAPToExt {
		t.Fatal("access point must have reverse static edge to external")
	}
	for _, e := range adj[2] {
		if e.to == 3 {
			t.Fatal("non-access-point node must not have direct edge to external")
		}
	}
}

// external 不得作为中间跳:A-ext-B 拓扑下 A 与 B 不能经 ext 互达
func TestExternalNeverRelays(t *testing.T) {
	a := managedNode(1, "10.0.0.1/24", udpEP("a"))
	b := managedNode(2, "10.0.0.2/24") // b 无 endpoint,只能被中继到达
	ext := extNode(3, 1)

	peers := []*models.WireGuard{a, b, ext}
	policy := DefaultRoutingPolicy(NewACL(), nil, nil)
	result, _, err := PlanAllowedIPs(peers, nil, policy)
	if err != nil {
		t.Fatal(err)
	}
	// b 的路由表中,ext 的 /32 只能经 a(中继)出现,不能把 ext 当 next hop
	for _, pc := range result[2] {
		if pc.GetId() == 3 {
			for _, cidr := range pc.GetAllowedIps() {
				if cidr != "10.0.0.100/32" {
					t.Fatalf("external peer on b must never carry foreign routes, got %s", cidr)
				}
			}
			t.Fatal("b must not have ext as a direct peer (b cannot reach ext directly)")
		}
	}
}

// 全网到 external 的路由经接入点转发:B 的 AllowedIPs 里 ext /32 归到 peer A 名下
func TestExternalReachableViaAccessPoint(t *testing.T) {
	a := managedNode(1, "10.0.0.1/24", udpEP("a"))
	b := managedNode(2, "10.0.0.2/24", udpEP("b"))
	ext := extNode(3, 1)

	peers := []*models.WireGuard{a, b, ext}
	policy := DefaultRoutingPolicy(NewACL(), nil, nil)
	result, _, err := PlanAllowedIPs(peers, nil, policy)
	if err != nil {
		t.Fatal(err)
	}
	// a(接入点)必须有 ext 作为 direct peer,且其 endpoint 为空(设备主动连入)
	var apExtPeer bool
	for _, pc := range result[1] {
		if pc.GetId() == 3 {
			apExtPeer = true
			if pc.GetEndpoint() != nil {
				t.Fatal("external peer config on access point must not carry an endpoint")
			}
			if !containsStr(pc.GetAllowedIps(), "10.0.0.100/32") {
				t.Fatalf("access point must route ext /32 directly, got %v", pc.GetAllowedIps())
			}
		}
	}
	if !apExtPeer {
		t.Fatal("access point must have external as direct peer")
	}
	externalAPPeer := peerConfigByID(result[3], 1)
	if externalAPPeer == nil || externalAPPeer.GetEndpoint() == nil {
		t.Fatalf("external must receive the access point endpoint to initiate the tunnel, got %+v", externalAPPeer)
	}
	// b 到 ext:/32 归到 peer a(经中继)
	for _, pc := range result[2] {
		if pc.GetId() == 1 && !containsStr(pc.GetAllowedIps(), "10.0.0.100/32") {
			t.Fatalf("b must reach ext via access point a, allowed=%v", pc.GetAllowedIps())
		}
	}
}

func TestPlannerPublicEntrypointsSkipExternalManualLinkBeforePairValidation(t *testing.T) {
	ap := managedNode(1, "10.0.0.1/24", udpEP("ap"))
	other := managedNode(2, "10.0.0.2/24", udpEP("other"))
	ext := extNode(3, 1)
	peers := []*models.WireGuard{ap, other, ext}
	links := []*models.WireGuardLink{
		dialPlannerLink(1, 2, pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_ACTIVE),
		dialPlannerLink(2, 1, pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_PASSIVE),
		dialPlannerLink(3, 1, pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_ACTIVE),
	}
	links[2].UpBandwidthMbps = 999
	policy := DefaultRoutingPolicy(NewACL(), nil, nil)
	planner := NewDijkstraAllowedIPsPlanner(policy)

	entrypoints := map[string]func() (map[uint][]Edge, error){
		"Compute": func() (map[uint][]Edge, error) {
			_, adj, err := planner.Compute(peers, links)
			return adj, err
		},
		"BuildGraph": func() (map[uint][]Edge, error) {
			return planner.BuildGraph(peers, links)
		},
		"BuildFinalGraph": func() (map[uint][]Edge, error) {
			return planner.BuildFinalGraph(peers, links)
		},
	}
	for name, run := range entrypoints {
		t.Run(name, func(t *testing.T) {
			adj, err := run()
			if err != nil {
				t.Fatalf("plan with external manual link: %v", err)
			}
			if mode, ok := adjacencyDialMode(adj, 1, 2); !ok || mode != pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_ACTIVE {
				t.Fatalf("managed link pair must remain in adjacency, got mode=%s found=%v", mode, ok)
			}
			if len(adj[3]) != 1 || adj[3][0].to != 1 || adj[3][0].upMbps != policy.DefaultEndpointUpMbps {
				t.Fatalf("external manual link must not replace its static access-point edge, got %+v", adj[3])
			}
		})
	}
}

func TestPlannerPublicEntrypointsSkipStaleExternalManualLinks(t *testing.T) {
	ap := managedNode(1, "10.0.0.1/24", udpEP("ap"))
	other := managedNode(2, "10.0.0.2/24", udpEP("other"))
	ext := extNode(3, 1)
	peers := []*models.WireGuard{ap, other, ext}
	policy := DefaultRoutingPolicy(NewACL(), nil, nil)

	for name, staleLink := range map[string]*models.WireGuardLink{
		"external to unknown": dialPlannerLink(3, 99, pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_ACTIVE),
		"unknown to external": dialPlannerLink(99, 3, pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_ACTIVE),
	} {
		t.Run(name, func(t *testing.T) {
			links := []*models.WireGuardLink{
				dialPlannerLink(1, 2, pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_ACTIVE),
				dialPlannerLink(2, 1, pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_PASSIVE),
				staleLink,
			}
			planner := NewDijkstraAllowedIPsPlanner(policy)
			entrypoints := map[string]func() (map[uint][]Edge, error){
				"Compute": func() (map[uint][]Edge, error) {
					_, adj, err := planner.Compute(peers, links)
					return adj, err
				},
				"BuildGraph": func() (map[uint][]Edge, error) {
					return planner.BuildGraph(peers, links)
				},
				"BuildFinalGraph": func() (map[uint][]Edge, error) {
					return planner.BuildFinalGraph(peers, links)
				},
			}
			for entrypoint, run := range entrypoints {
				t.Run(entrypoint, func(t *testing.T) {
					adj, err := run()
					if err != nil {
						t.Fatalf("stale external manual link must not block planning: %v", err)
					}
					if mode, ok := adjacencyDialMode(adj, 1, 2); !ok || mode != pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_ACTIVE {
						t.Fatalf("managed link pair must remain in adjacency, got mode=%s found=%v", mode, ok)
					}
				})
			}
		})
	}
}

func containsStr(ss []string, want string) bool {
	for _, s := range ss {
		if s == want {
			return true
		}
	}
	return false
}

// 显式 link 触及 external 必须被跳过(routing_planner.go:250-254,spec §5.2):管理员手动配置的
// A<->E link 不应产生重复/额外边——external 唯一的边只能来自静态注入(buildAdjacency 第 3 段)。
// 用可区分的 UpBandwidthMbps 标记显式 link,断言落地的边其 upMbps 是 policy 默认值而非显式 link
// 携带的数值,从而证明显式 link 确实被跳过(而不仅仅是恰好被静态注入段的 edgeSet 去重覆盖掉)。
func TestExplicitLinkTouchingExternalIsSkipped(t *testing.T) {
	ap := managedNode(1, "10.0.0.1/24", udpEP("ap"))
	ext := extNode(3, 1)

	idToPeer := map[uint]*models.WireGuard{1: ap, 3: ext}
	links := []*models.WireGuardLink{
		{
			WireGuardLinkEntity: &models.WireGuardLinkEntity{
				FromWireGuardID: 1, ToWireGuardID: 3, Active: true,
				UpBandwidthMbps: 999, // 与 policy.DefaultEndpointUpMbps(50) 可区分的标记值
			},
		},
		{
			WireGuardLinkEntity: &models.WireGuardLinkEntity{
				FromWireGuardID: 3, ToWireGuardID: 1, Active: true,
				UpBandwidthMbps: 888, // 与 policy.DefaultEndpointUpMbps(50) 可区分的标记值
			},
		},
	}
	policy := DefaultRoutingPolicy(NewACL(), nil, nil)

	adj := buildAdjacency([]uint{1, 3}, idToPeer, links, policy)

	if len(adj[3]) != 1 || adj[3][0].to != 1 {
		t.Fatalf("external must have exactly one edge to its access point, got %+v", adj[3])
	}
	if adj[3][0].upMbps != policy.DefaultEndpointUpMbps {
		t.Fatalf("external's edge must be the statically injected edge (upMbps=%d), got explicit link leaking through with upMbps=%d",
			policy.DefaultEndpointUpMbps, adj[3][0].upMbps)
	}

	apToExtCount := 0
	var apToExtUpMbps uint32
	for _, e := range adj[1] {
		if e.to == 3 {
			apToExtCount++
			apToExtUpMbps = e.upMbps
		}
	}
	if apToExtCount != 1 {
		t.Fatalf("access point must have exactly one edge to external (no duplicate from explicit link), got %d edges: %+v", apToExtCount, adj[1])
	}
	if apToExtUpMbps != policy.DefaultEndpointUpMbps {
		t.Fatalf("access point's edge to external must be the statically injected edge (upMbps=%d), got explicit link leaking through with upMbps=%d",
			policy.DefaultEndpointUpMbps, apToExtUpMbps)
	}
}

// Dijkstra 中间跳排除 external(routing_planner.go:579-582)是纵深防御:正常拓扑下 buildAdjacency
// 的 3a/3b 已把 external 出度限制为 1,该行永远不会被触达。本测试绕开 buildAdjacency,直接调用
// computeAllowedIPs 白盒入口,手工构造一个 external 节点 E 度为 2(A-E-B,A/B 间无直连边)的邻接图,
// 断言即便邻接图违反"出度≤1"的结构性保证,Dijkstra 仍然不会把 E 当中间跳来连通 A 与 B。
func TestComputeAllowedIPsExcludesExternalMidHop(t *testing.T) {
	a := managedNode(1, "10.0.0.1/24", udpEP("a"))
	b := managedNode(2, "10.0.0.2/24", udpEP("b"))
	ext := extNode(3, 1)

	order := []uint{1, 2, 3}
	idToPeer := map[uint]*models.WireGuard{1: a, 2: b, 3: ext}

	cidrByID, err := buildNodeCIDRMap(order, idToPeer)
	if err != nil {
		t.Fatalf("buildNodeCIDRMap: %v", err)
	}

	// 手工邻接:A<->E、E<->B 均直连(双向对称),A<->B 之间无边,唯一连通路径是 A-E-B。
	// E 的出度为 2(到 A 与到 B),违反 buildAdjacency 3a/3b 本应保证的"external 出度≤1"。
	adj := map[uint][]Edge{
		1: {{to: 3, latency: 10, upMbps: 50, explicit: true}},
		2: {{to: 3, latency: 10, upMbps: 50, explicit: true}},
		3: {
			{to: 1, latency: 10, upMbps: 50, explicit: true},
			{to: 2, latency: 10, upMbps: 50, explicit: true},
		},
	}

	policy := DefaultRoutingPolicy(NewACL(), nil, nil)

	result, _, err := computeAllowedIPs(order, idToPeer, cidrByID, adj, adj, policy)
	if err != nil {
		t.Fatalf("computeAllowedIPs: %v", err)
	}

	bCIDR := cidrByID[2][0]
	aCIDR := cidrByID[1][0]

	for _, pc := range result[1] {
		if pc.GetId() == 3 && containsStr(pc.GetAllowedIps(), bCIDR) {
			t.Fatalf("A must not route B's cidr %s through external mid-hop E, got %v", bCIDR, pc.GetAllowedIps())
		}
	}
	for _, pc := range result[2] {
		if pc.GetId() == 3 && containsStr(pc.GetAllowedIps(), aCIDR) {
			t.Fatalf("B must not route A's cidr %s through external mid-hop E, got %v", aCIDR, pc.GetAllowedIps())
		}
	}
}

// 宣告子网随 /32 一起进入沿途 AllowedIPs(spec §6 选路传播)
func TestAdvertisedRoutesPropagate(t *testing.T) {
	a := managedNode(1, "10.0.0.1/24", udpEP("a"))
	b := managedNode(2, "10.0.0.2/24", udpEP("b"))
	b.AdvertisedRoutes = models.GormArray[string]{"192.168.1.0/24"}

	// a<->b 是推断边(两端均有 endpoint,无显式 link):filterAdjacencyForSPF 要求推断边必须有
	// 探测延迟数据才会保留(见 routing_planner.go filterAdjacencyForSPF),故提供 fakeTopologyCache。
	cache := &fakeTopologyCache{lat: map[[2]uint]uint32{{1, 2}: 10, {2, 1}: 10}}
	policy := DefaultRoutingPolicy(NewACL(), cache, nil)
	result, _, err := PlanAllowedIPs([]*models.WireGuard{a, b}, nil, policy)
	if err != nil {
		t.Fatal(err)
	}
	// a 对 peer b 的 AllowedIPs 必须同时含 b 的 /32 与其宣告子网
	for _, pc := range result[1] {
		if pc.GetId() == 2 {
			if !containsStr(pc.GetAllowedIps(), "10.0.0.2/32") || !containsStr(pc.GetAllowedIps(), "192.168.1.0/24") {
				t.Fatalf("a's allowed ips for b must include /32 and advertised route, got %v", pc.GetAllowedIps())
			}
			return
		}
	}
	t.Fatal("peer b not found on a")
}

// 中继场景:C 经 B 中继到 A,A 的宣告子网要出现在 C 对 B 的 AllowedIPs 里
func TestAdvertisedRoutesPropagateViaRelay(t *testing.T) {
	a := managedNode(1, "10.0.0.1/24") // 无 endpoint,只能被中继到达
	a.AdvertisedRoutes = models.GormArray[string]{"172.16.0.0/24"}
	b := managedNode(2, "10.0.0.2/24", udpEP("b"))
	c := managedNode(3, "10.0.0.3/24", udpEP("c"))

	// 只给 a<->b、b<->c 提供探测延迟,不给 a<->c——迫使 c 到 a 必须经 b 中继
	// (a<->c 作为推断边若无探测数据会被 filterAdjacencyForSPF 剔除)。
	cache := &fakeTopologyCache{lat: map[[2]uint]uint32{
		{1, 2}: 10, {2, 1}: 10,
		{2, 3}: 10, {3, 2}: 10,
	}}
	policy := DefaultRoutingPolicy(NewACL(), cache, nil)
	result, _, err := PlanAllowedIPs([]*models.WireGuard{a, b, c}, nil, policy)
	if err != nil {
		t.Fatal(err)
	}
	// c 到 a 若经 b:c 对 b 的 AllowedIPs 含 a 的 /32 与宣告子网;
	// 若 c-a 有直连边(a 无 endpoint 但 c 有,推断边对称成立)则出现在 peer a 名下——两者取一即可
	found := false
	for _, pc := range result[3] {
		if containsStr(pc.GetAllowedIps(), "172.16.0.0/24") {
			found = true
		}
	}
	if !found {
		t.Fatal("a's advertised route must appear somewhere in c's routing table")
	}
}

// 14 个节点连成环，再加 8 条跨接线，每条边一样快：很多点对之间有几条一样短的路。
// 去程和回程必须走同一条路（每个节点上一个地址只分给一个邻居），诊断显示的预期路径也必须是这条。
// 修复前，04 去 08 走 05、01，08 回 04 从 03 进来，规划直接报 duplicate allowed ip。
func TestComputeAllowedIPs_EqualCostMeshRoutesSymmetrically(t *testing.T) {
	const n = 14
	order := make([]uint, 0, n)
	idToPeer := make(map[uint]*models.WireGuard, n)
	for id := uint(1); id <= n; id++ {
		order = append(order, id)
		idToPeer[id] = managedNode(id, fmt.Sprintf("10.68.0.%d/24", id), udpEP(fmt.Sprintf("h%d", id)))
	}
	cidrByID, err := buildNodeCIDRMap(order, idToPeer)
	if err != nil {
		t.Fatalf("buildNodeCIDRMap: %v", err)
	}
	adj := map[uint][]Edge{}
	link := func(a, b uint) {
		adj[a] = append(adj[a], Edge{to: b, latency: 1, upMbps: 100, explicit: true})
		adj[b] = append(adj[b], Edge{to: a, latency: 1, upMbps: 100, explicit: true})
	}
	for id := uint(1); id <= n; id++ {
		link(id, id%n+1)
	}
	for _, pair := range [][2]uint{{1, 5}, {2, 8}, {3, 11}, {4, 13}, {6, 10}, {7, 14}, {9, 12}, {1, 8}} {
		link(pair[0], pair[1])
	}
	policy := DefaultRoutingPolicy(NewACL(), nil, nil)

	result, finalEdges, err := computeAllowedIPs(order, idToPeer, cidrByID, adj, adj, policy)
	if err != nil {
		t.Fatalf("computeAllowedIPs: %v", err)
	}

	// 按各节点下发的 AllowedIPs 逐跳走，得到 from 到 to 实际经过的节点。
	route := func(from, to uint) []uint {
		path := []uint{from}
		for cur := from; cur != to; {
			next := uint(0)
			for _, peer := range result[cur] {
				if containsStr(peer.GetAllowedIps(), cidrByID[to][0]) {
					next = uint(peer.GetId())
				}
			}
			if next == 0 || len(path) > n {
				t.Fatalf("%d -> %d: no route or loop at %d, path so far %v", from, to, cur, path)
			}
			path = append(path, next)
			cur = next
		}
		return path
	}
	for _, a := range order {
		for _, b := range order {
			if a == b {
				continue
			}
			there, back := route(a, b), route(b, a)
			slices.Reverse(back)
			if !slices.Equal(there, back) {
				t.Fatalf("%d -> %d goes %v but returns along %v", a, b, there, back)
			}
			if expected := ExpectedPath(finalEdges, idToPeer, policy, a, b); !slices.Equal(expected, there) {
				t.Fatalf("%d -> %d: expected path %v, actual route %v", a, b, expected, there)
			}
		}
	}
}
