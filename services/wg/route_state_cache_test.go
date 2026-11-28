//go:build !windows

package wg

import (
	"math"
	"testing"
	"time"

	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"

	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/samber/lo"
	"github.com/stretchr/testify/require"
)

func TestRouteStateCacheGetNetworkSnapshot(t *testing.T) {
	cache := NewRouteStateCache()
	var events int
	cache.OnChange(func(any) { events++ })
	snapshot, ok := cache.GetNetworkSnapshot(1)
	require.False(t, ok)
	require.Nil(t, snapshot)

	state := &RouteState{UsedEdges: map[EdgeKey]struct{}{NormalizeEdgeKey(1, 2): {}}}
	_, err := cache.WithLock(1, func(any) (any, error) { return state, nil })
	require.NoError(t, err)
	snapshot, ok = cache.GetNetworkSnapshot(1)
	require.True(t, ok)
	require.Same(t, state, snapshot)
	require.Zero(t, events)
}

// 用真实 planner + 三节点线型拓扑（Task 11 helper）驱动 WithState 逻辑。

// TestPlanWithState_CooldownReusesPrevResult：配置输入完全不变，第二次调用落在冷却期内 →
// 复用上次结果（PlanHash 相同、changed=false）。这是冷却机制本身要保证的行为：配置没变时
// 不应该在冷却期内重算。
func TestPlanWithState_CooldownReusesPrevResult(t *testing.T) {
	peers, links := buildLineTopology3(t)
	cache := NewRouteStateCache()
	pol := DefaultRoutingPolicy(nil, nil, nil)

	t0 := time.Unix(1000, 0)
	st1, changed1, err := PlanAllowedIPsWithState(cache, 1, peers, links, pol, t0)
	if err != nil {
		t.Fatal(err)
	}
	if changed1 {
		t.Fatalf("first plan after master restart must not be reported as change (Fix B)")
	}

	// 冷却期内（+60s < 180s）、配置输入完全不变 → 复用上次结果
	st2, changed2, err := PlanAllowedIPsWithState(cache, 1, peers, links, pol, t0.Add(60*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if changed2 {
		t.Fatalf("cooldown window must not produce change")
	}
	if st2.PlanHash != st1.PlanHash {
		t.Fatalf("cooldown must reuse prev result")
	}
	if st2 != st1 {
		t.Fatalf("cooldown reuse must return the very same cached pointer")
	}
}

// TestPlanWithState_MetricNoiseStillReuses：InputsHash 不变（DB 配置没动），只有探测缓存的
// latency 采样在方向内部抖动（但都不是不可达哨兵）→ 这是冷却机制真正要吸收的噪声，必须复用。
func TestPlanWithState_MetricNoiseStillReuses(t *testing.T) {
	peers, links := buildLineTopology3(t)
	cache := NewRouteStateCache()

	topo := &fakeTopologyCache{lat: map[[2]uint]uint32{
		{1, 2}: 10, {2, 1}: 10,
		{2, 3}: 12, {3, 2}: 12,
	}}
	pol := DefaultRoutingPolicy(nil, topo, nil)

	t0 := time.Unix(1000, 0)
	st1, _, err := PlanAllowedIPsWithState(cache, 1, peers, links, pol, t0)
	if err != nil {
		t.Fatal(err)
	}

	// 冷却期内只抖动探测延迟数值（非哨兵），不改 DB 配置
	topo.lat[[2]uint{1, 2}] = 30
	topo.lat[[2]uint{2, 1}] = 31

	st2, changed2, err := PlanAllowedIPsWithState(cache, 1, peers, links, pol, t0.Add(60*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if changed2 {
		t.Fatalf("metric noise within cooldown must not produce change")
	}
	if st2.PlanHash != st1.PlanHash {
		t.Fatalf("metric noise within cooldown must reuse prev result")
	}
}

func TestPlanWithState_NewlyOnlineNodeJoinsDuringCooldown(t *testing.T) {
	peers, links := buildLineTopology3(t)
	connections := &streamConnections{streamUp: map[string]bool{"first": true, "second": true}}
	for i, name := range []string{"first", "second", "third"} {
		peers[i].AgentID = lo.ToPtr(name)
	}
	policy := DefaultRoutingPolicy(nil, nil, connections)
	cache := NewRouteStateCache()
	now := time.Now()
	first, _, err := PlanAllowedIPsWithState(cache, 1, peers, links, policy, now)
	if err != nil {
		t.Fatal(err)
	}
	if nodeHasAllowedCIDR(first.PeerConfigs[1], "10.0.0.3/32") {
		t.Fatal("offline node unexpectedly routed")
	}
	connections.streamUp["third"] = true
	joined, changed, err := PlanAllowedIPsWithState(cache, 1, peers, links, policy, now.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if !changed || !nodeHasAllowedCIDR(joined.PeerConfigs[1], "10.0.0.3/32") || len(joined.Adjs[3]) == 0 {
		t.Fatal("newly online node must receive routes and preconnect candidates during cooldown")
	}
}

func TestPlanWithState_FirstSuccessfulHandshakeJoinsDuringCooldown(t *testing.T) {
	peers, links := buildLineTopology3(t)
	topology := NewNetworkTopologyCache()
	key, err := peers[2].DerivePublicKey()
	if err != nil {
		t.Fatal(err)
	}
	topology.SetRuntimeInfo(2, &pb.WGDeviceRuntimeInfo{Peers: []*pb.WGPeerRuntimeInfo{{PublicKey: key}}})
	policy := DefaultRoutingPolicy(nil, topology, nil)
	cache := NewRouteStateCache()
	now := time.Now()
	first, _, err := PlanAllowedIPsWithState(cache, 1, peers, links, policy, now)
	if err != nil {
		t.Fatal(err)
	}
	if nodeHasAllowedCIDR(first.PeerConfigs[1], "10.0.0.3/32") {
		t.Fatal("unverified peer unexpectedly routed")
	}
	topology.SetRuntimeInfo(2, &pb.WGDeviceRuntimeInfo{Peers: []*pb.WGPeerRuntimeInfo{{PublicKey: key, LastHandshakeTimeSec: uint64(now.Unix())}}})
	joined, changed, err := PlanAllowedIPsWithState(cache, 1, peers, links, policy, now.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if !changed || !nodeHasAllowedCIDR(joined.PeerConfigs[1], "10.0.0.3/32") {
		t.Fatal("first successful handshake must make the peer routable during cooldown")
	}
}

func TestPlanWithState_CooldownExpiredRecomputes(t *testing.T) {
	peers, links := buildLineTopology3(t)
	cache := NewRouteStateCache()
	pol := DefaultRoutingPolicy(nil, nil, nil)

	t0 := time.Unix(1000, 0)
	st1, _, err := PlanAllowedIPsWithState(cache, 1, peers, links, pol, t0)
	if err != nil {
		t.Fatal(err)
	}
	// 过冷却期后重算（拓扑没变 → hash 不变 → changed=false 但走了重算路径）
	st2, changed, err := PlanAllowedIPsWithState(cache, 1, peers, links, pol, t0.Add(200*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if changed {
		t.Fatalf("same topology must not change hash")
	}
	if st2.LastChange != st1.LastChange {
		t.Fatalf("unchanged hash must not refresh cooldown timer")
	}
}

// TestPlanWithState_ConfigChangeBreaksCooldown：DB 配置在冷却期内发生 CRUD 变更（这里新增一条
// link），即便探测指标/剩余在用边都健在，也必须立即打破冷却重算——这是 Fix A 的核心场景：
// Task-14 的推送不能在冷却窗口内复用一份已经过期的 plan。
func TestPlanWithState_ConfigChangeBreaksCooldown(t *testing.T) {
	peers, links := buildLineTopology3(t)
	cache := NewRouteStateCache()
	pol := DefaultRoutingPolicy(nil, nil, nil)

	t0 := time.Unix(1000, 0)
	st1, _, err := PlanAllowedIPsWithState(cache, 1, peers, links, pol, t0)
	if err != nil {
		t.Fatal(err)
	}

	// 冷却期内修改配置字段（LatencyMs 是 hashPlanInputs 的一部分）。注意：这个改动幅度不足以
	// 改变最终选路结果（hashPlan 也不哈希 LatencyMs），所以不能用 PlanHash/LastChange 是否变化
	// 来判定是否重算——必须用返回指针是否等于 prev 来判定：冷却复用会原样返回 prev 指针，
	// 重算永远产生一个新对象，即便算出来的内容恰好相同。
	links[0].LatencyMs = links[0].LatencyMs + 3
	st2, _, err := PlanAllowedIPsWithState(cache, 1, peers, links, pol, t0.Add(60*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if st2.InputsHash == st1.InputsHash {
		t.Fatalf("config change must change InputsHash")
	}
	if st2 == st1 {
		t.Fatalf("config change within cooldown must trigger a real recompute, not reuse the cached pointer")
	}
}

// TestPlanWithState_DeadUsedEdgeBreaksCooldown：DB 配置不变、也在冷却期内，但探测缓存明确
// 探测到某条在用边的其中一个方向不可达（math.MaxUint32 哨兵）→ liveness exception 生效，
// 必须立即打破冷却重算，不能对着一条死链继续复用旧 plan。
func TestPlanWithState_DeadUsedEdgeBreaksCooldown(t *testing.T) {
	peers, links := buildLineTopology3(t)
	cache := NewRouteStateCache()

	topo := &fakeTopologyCache{lat: map[[2]uint]uint32{}}
	pol := DefaultRoutingPolicy(nil, topo, nil)

	t0 := time.Unix(1000, 0)
	st1, _, err := PlanAllowedIPsWithState(cache, 1, peers, links, pol, t0)
	if err != nil {
		t.Fatal(err)
	}
	if len(st1.UsedEdges) == 0 {
		t.Fatalf("expect used edges recorded")
	}

	// 找一条实际在用的边，标记其中一个方向为不可达哨兵
	var deadFrom, deadTo uint
	for k := range st1.UsedEdges {
		deadFrom, deadTo = k.From, k.To
		break
	}
	topo.lat[[2]uint{deadFrom, deadTo}] = math.MaxUint32

	// 死链不改变 DB 配置（InputsHash 不变），且路由结果本身也可能不变（探测哨兵不影响显式
	// link 的权重计算）——所以同样用指针身份判定是否真的走了重算路径，而不是 LastChange。
	st2, _, err := PlanAllowedIPsWithState(cache, 1, peers, links, pol, t0.Add(60*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if st2 == st1 {
		t.Fatalf("dead used edge (liveness exception) must trigger recompute despite cooldown and unchanged InputsHash")
	}
}

// TestPlanWithState_EmptyUsedEdgesNeverReuses：单节点/孤立网络没有任何边，UsedEdges 恒为空。
// 空集合不能被当成"全部健在"（vacuous true），否则会把"无边"状态误钉死——第二次调用即便在
// 冷却期内、配置不变，也必须重算（changed 仍可能为 false，因为结果确实没变，用返回指针是否
// 等于 prev 来判定是否发生了"真复用"，理由同上：单节点场景连 hashPlan 都不会变化）。
func TestPlanWithState_EmptyUsedEdgesNeverReuses(t *testing.T) {
	priv, err := wgtypes.GeneratePrivateKey()
	if err != nil {
		t.Fatalf("GeneratePrivateKey: %v", err)
	}
	p1 := &models.WireGuard{WireGuardEntity: &models.WireGuardEntity{AgentID: lo.ToPtr("solo"), PrivateKey: priv.String(), LocalAddress: "10.0.0.1/32"}}
	p1.ID = 1
	peers := []*models.WireGuard{p1}
	var links []*models.WireGuardLink

	cache := NewRouteStateCache()
	pol := DefaultRoutingPolicy(nil, nil, nil)

	t0 := time.Unix(1000, 0)
	st1, _, err := PlanAllowedIPsWithState(cache, 1, peers, links, pol, t0)
	if err != nil {
		t.Fatal(err)
	}
	if len(st1.UsedEdges) != 0 {
		t.Fatalf("single-node network must have no used edges, got %v", st1.UsedEdges)
	}

	st2, _, err := PlanAllowedIPsWithState(cache, 1, peers, links, pol, t0.Add(60*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if st2 == st1 {
		t.Fatalf("empty used-edges set must never be treated as vacuously alive; expected a real recompute")
	}
}

// TestPlanWithState_UsedEdgeGoneBreaksCooldown：冷却期内断链（删掉一条链路的双向 link）。
// 修复后链路删除会直接体现在 InputsHash（link 数量变化）上，即便探测/存活性检查都没触发，
// 也必须立即重算并产生变化。
func TestPlanWithState_UsedEdgeGoneBreaksCooldown(t *testing.T) {
	peers, links := buildLineTopology3(t)
	cache := NewRouteStateCache()
	pol := DefaultRoutingPolicy(nil, nil, nil)

	t0 := time.Unix(1000, 0)
	st1, _, err := PlanAllowedIPsWithState(cache, 1, peers, links, pol, t0)
	if err != nil {
		t.Fatal(err)
	}
	if len(st1.UsedEdges) == 0 {
		t.Fatalf("expect used edges recorded")
	}

	// 冷却期内断链（删掉 2-3 双向 link）→ InputsHash 变化 → 必须立即重算并产生变化
	links = links[:2] // buildLineTopology3 顺序：1->2, 2->1, 2->3, 3->2；保留前两条
	st2, changed, err := PlanAllowedIPsWithState(cache, 1, peers, links, pol, t0.Add(30*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if !changed {
		t.Fatalf("used-edge loss must break cooldown and change plan")
	}
	if st2.PlanHash == st1.PlanHash {
		t.Fatalf("hash must differ after link loss")
	}
}

// TestPlanWithState_EmitsChangeCallback：spec §7——master 重启后的首次 plan（prev == nil）
// 不算"变化"，不触发 EmitChange（Fix B），避免重启后对所有 network 的推送风暴/事件刷屏。
// 只有后续配置真的发生变化（这里新增一条 link）才应该触发回调。
func TestPlanWithState_EmitsChangeCallback(t *testing.T) {
	peers, links := buildLineTopology3(t)
	cache := NewRouteStateCache()
	var got *RouteChange
	cache.OnChange(func(p any) { got = p.(*RouteChange) })

	t0 := time.Unix(1000, 0)
	if _, changed, err := PlanAllowedIPsWithState(cache, 42, peers, links, DefaultRoutingPolicy(nil, nil, nil), t0); err != nil {
		t.Fatal(err)
	} else if changed {
		t.Fatalf("first plan after master restart must not be reported as change")
	}
	if got != nil {
		t.Fatalf("first plan must not emit change callback, got=%+v", got)
	}

	// 过了冷却期再变更配置（新增一条 3->1 link，制造真实的拓扑变化）
	links = append(links,
		&models.WireGuardLink{WireGuardLinkEntity: &models.WireGuardLinkEntity{
			FromWireGuardID: 3, ToWireGuardID: 1, UpBandwidthMbps: 100, LatencyMs: 5, Active: true,
		}},
		&models.WireGuardLink{WireGuardLinkEntity: &models.WireGuardLinkEntity{
			FromWireGuardID: 1, ToWireGuardID: 3, UpBandwidthMbps: 100, LatencyMs: 5, Active: true,
		}},
	)
	if _, changed, err := PlanAllowedIPsWithState(cache, 42, peers, links, DefaultRoutingPolicy(nil, nil, nil), t0.Add(200*time.Second)); err != nil {
		t.Fatal(err)
	} else if !changed {
		t.Fatalf("config change after first plan must be reported as change")
	}
	if got == nil || got.NetworkID != 42 {
		t.Fatalf("second (real) plan change must emit change callback, got=%+v", got)
	}
}

// TestHashPlan_EndpointHostPortChange 直接单测 hashPlan：两份 cfg 只有一个 peer 的
// Endpoint.Host 不同（Uri 都为空，模拟普通 UDP endpoint），hash 必须不同。
// 修复前 hashPlan 只 hash Uri，Host/Port-only 的变化对 hash 不可见，此用例会红。
func TestHashPlan_EndpointHostPortChange(t *testing.T) {
	mkCfgs := func(host string) map[uint][]*pb.WireGuardPeerConfig {
		return map[uint][]*pb.WireGuardPeerConfig{
			1: {
				{
					Id:         2,
					PublicKey:  "pub2",
					AllowedIps: []string{"10.0.0.2/32"},
					Endpoint:   &pb.Endpoint{Host: host, Port: 51820},
				},
			},
		}
	}

	h1 := hashPlan(mkCfgs("host-a.example"))
	h2 := hashPlan(mkCfgs("host-b.example"))
	if h1 == h2 {
		t.Fatalf("hashPlan must differ when only Endpoint.Host changes (Uri empty in both), got equal hash %s", h1)
	}
}

// TestHashPlanInputs_ACLChangeDiffers：ACL 规则变化必须反映到 InputsHash（RoutingPolicyOverride/
// ACL 编辑都通过这里生效）。
func TestHashPlanInputs_ACLChangeDiffers(t *testing.T) {
	peers, links := buildLineTopology3(t)

	aclA := NewACL().LoadFromPB(&pb.AclConfig{Acls: []*pb.AclRuleConfig{
		{Action: "allow", Src: []string{"a"}, Dst: []string{"b"}},
	}})
	aclB := NewACL().LoadFromPB(&pb.AclConfig{Acls: []*pb.AclRuleConfig{
		{Action: "allow", Src: []string{"a"}, Dst: []string{"c"}},
	}})

	polA := DefaultRoutingPolicy(aclA, nil, nil)
	polB := DefaultRoutingPolicy(aclB, nil, nil)

	if hashPlanInputs(peers, links, polA) == hashPlanInputs(peers, links, polB) {
		t.Fatalf("ACL change must change InputsHash")
	}
	if hashPlanInputs(peers, links, polA) != hashPlanInputs(peers, links, polA) {
		t.Fatalf("hashPlanInputs must be deterministic for identical inputs")
	}
}

// TestHashPlanInputs_PeerTagsChangeDiffers：peer Tags 参与 ACL 匹配（ACL.CanConnect →
// GetTags），tag 编辑必须体现在 InputsHash 里打破冷却，否则 tag 驱动的 ACL 变更会被冻结
// 至多 180s。同时验证：tag 集合相同仅顺序不同 → hash 相同（排序归一）；排序过程不改动
// 调用方持有的原始 Tags 切片。
func TestHashPlanInputs_PeerTagsChangeDiffers(t *testing.T) {
	peers, links := buildLineTopology3(t)
	pol := DefaultRoutingPolicy(nil, nil, nil)
	hBefore := hashPlanInputs(peers, links, pol)

	peers[0].Tags = models.GormArray[string]{"zone-b", "zone-a"} // 故意乱序，验证不 mutate
	hTagged := hashPlanInputs(peers, links, pol)
	if hBefore == hTagged {
		t.Fatalf("peer Tags change must change InputsHash")
	}
	if peers[0].Tags[0] != "zone-b" || peers[0].Tags[1] != "zone-a" {
		t.Fatalf("hashPlanInputs must not mutate the caller's Tags slice, got %v", peers[0].Tags)
	}

	// 同一集合、不同顺序 → hash 必须相同
	peers[0].Tags = models.GormArray[string]{"zone-a", "zone-b"}
	if hTagged != hashPlanInputs(peers, links, pol) {
		t.Fatalf("same tag set in different order must produce the same InputsHash")
	}
}

// TestHashPlanInputs_AgentIDChangeDiffers：AgentID 是 buildAdjacency 在线判定（online()）
// 与 runtimeInfo 关联的 key，变化必须反映到 InputsHash。
func TestHashPlanInputs_AgentIDChangeDiffers(t *testing.T) {
	peers, links := buildLineTopology3(t)
	pol := DefaultRoutingPolicy(nil, nil, nil)
	hBefore := hashPlanInputs(peers, links, pol)

	peers[0].AgentID = lo.ToPtr("another-client")
	if hBefore == hashPlanInputs(peers, links, pol) {
		t.Fatalf("peer AgentID change must change InputsHash")
	}
}

func TestHashPlanInputsChangesWithDialMode(t *testing.T) {
	policy := DefaultRoutingPolicy(nil, nil, nil)
	newLink := func(mode pb.WireGuardLinkDialMode) *models.WireGuardLink {
		link := &models.WireGuardLink{}
		link.FromPB(&pb.WireGuardLink{
			Id:                1,
			FromWireguardId:   1,
			ToWireguardId:     2,
			UpBandwidthMbps:   100,
			DownBandwidthMbps: 100,
			LatencyMs:         10,
			Active:            true,
			DialMode:          mode,
		})
		return link
	}

	active := hashPlanInputs(nil, []*models.WireGuardLink{newLink(pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_ACTIVE)}, policy)
	passive := hashPlanInputs(nil, []*models.WireGuardLink{newLink(pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_PASSIVE)}, policy)
	if active == passive {
		t.Fatalf("changing only link dial mode must change plan input hash, got %s", active)
	}
}
