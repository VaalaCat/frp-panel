package wg

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
)

// RouteState 是某个 network 上一次 plan 结果的快照，供冷却复用/断链检测/钉边注入使用。
// RouteState 的字段在返回后为只读——冷却复用会返回缓存中的同一指针，调用方禁止原地修改。
type RouteState struct {
	UsedEdges map[EdgeKey]struct{}
	PlanHash  string
	// InputsHash 是本次 plan 所依赖的“配置输入”（peers/links/ACL/policy 覆盖参数）的哈希，
	// 见 hashPlanInputs。用于冷却复用的“配置身份”判定：CRUD 变更（增删 peer/link、ACL、
	// policy override）必须让 InputsHash 变化，从而立即打破冷却、绕开陈旧的 PlanHash 复用。
	InputsHash   string
	TopologyHash string // 候选边与可选路边的成员变化必须立即打破冷却。
	LastChange   time.Time
	PeerConfigs  map[uint][]*pb.WireGuardPeerConfig
	Adjs         map[uint][]Edge
	FinalEdges   map[uint][]Edge
}

// RouteChange 描述一次 PlanHash 变化（用于 Task 14 推送增量）。
type RouteChange struct {
	NetworkID    uint
	PlanHash     string
	AddedEdges   []EdgeKey
	RemovedEdges []EdgeKey
}

var _ app.RouteStateCache = (*routeStateCache)(nil)

// routeStateCache 实现 app.RouteStateCache：per-network 互斥 + 变更回调。
//
// 并发约束（供 Task 13/14 的回调实现遵守）：EmitChange 在 WithLock 持有的per-network 锁内被调用
// （见 PlanAllowedIPsWithState），因此 OnChange 注册的回调函数体内不得同步调用回同一 networkID 的
// WithLock/PlanAllowedIPsWithState，否则会自锁死锁；如需触发重算，应异步（另起 goroutine/投递队列）。
type routeStateCache struct {
	mu     sync.Mutex
	locks  map[uint]*sync.Mutex
	states map[uint]*RouteState
	cbMu   sync.RWMutex
	cbs    []func(payload any)
}

// NewRouteStateCache 构造一个空的 RouteStateCache。
func NewRouteStateCache() app.RouteStateCache {
	return &routeStateCache{locks: map[uint]*sync.Mutex{}, states: map[uint]*RouteState{}}
}

func (c *routeStateCache) netLock(networkID uint) *sync.Mutex {
	c.mu.Lock()
	defer c.mu.Unlock()
	if l, ok := c.locks[networkID]; ok {
		return l
	}
	l := &sync.Mutex{}
	c.locks[networkID] = l
	return l
}

func (c *routeStateCache) WithLock(networkID uint, fn func(prev any) (any, error)) (any, error) {
	l := c.netLock(networkID)
	l.Lock()
	defer l.Unlock()

	c.mu.Lock()
	prev := c.states[networkID]
	c.mu.Unlock()

	nextAny, err := fn(prevToAny(prev))
	if err != nil {
		return nil, err
	}
	if next, ok := nextAny.(*RouteState); ok && next != nil {
		c.mu.Lock()
		c.states[networkID] = next
		c.mu.Unlock()
	}
	return nextAny, nil
}

// GetNetworkSnapshot 读取指定网络已发布的只读路由状态。
func (c *routeStateCache) GetNetworkSnapshot(networkID uint) (any, bool) {
	// 1. 在缓存锁下读取已发布状态。
	c.mu.Lock()
	defer c.mu.Unlock()
	state, ok := c.states[networkID]
	return prevToAny(state), ok
}

func prevToAny(s *RouteState) any {
	if s == nil {
		return nil // 显式 nil interface，fn 里用 prev == nil 判断
	}
	return s
}

func (c *routeStateCache) OnChange(cb func(payload any)) {
	c.cbMu.Lock()
	defer c.cbMu.Unlock()
	c.cbs = append(c.cbs, cb)
}

func (c *routeStateCache) EmitChange(payload any) {
	c.cbMu.RLock()
	cbs := append([]func(any){}, c.cbs...)
	c.cbMu.RUnlock()
	for _, cb := range cbs {
		cb(payload)
	}
}

// PlanAllowedIPsWithState 带滞后/冷却的 plan 入口（spec §4.2 执行逻辑）：
//  1. 冷却期内、配置与候选/可用拓扑未变、且有非空在用边集合并全部存活 → 直接复用上次结果；
//  2. 否则重算，重算时把上次在用边作为钉边注入 policy，抑制抖动导致的路径切换；
//  3. 若重算后的 PlanHash 与上次相同，则视为未变化（但仍推进/保持冷却计时器）；
//  4. 若 PlanHash 变化，则记录 changed=true 并通过 cache.EmitChange 广播 RouteChange——
//     但 master 重启后的首次 plan（prev == nil）例外，不算“变化”（spec §7，见 Fix B 注释）。
//
// 冷却复用的前提缺一不可：
//   - InputsHash 相同 → “配置没变”（CRUD 增删 peer/link、ACL、policy override 都会体现在这里，
//     否则 Task-14 的推送会在冷却窗口内错误复用一份已经过期的 plan，见 route_state_cache_test.go
//     TestPlanWithState_ConfigChangeBreaksCooldown）；
//   - TopologyHash 相同 → 候选边和可用边未变，上线与首次握手成功立即重算；
//   - usedEdgesAlive 全部存活 → “探测没有发现死链”，是配置未变但底层链路已经不可达时的兜底
//     liveness exception（见 TestPlanWithState_DeadUsedEdgeBreaksCooldown）。
//
// len(prev.UsedEdges) == 0 时永不复用（TestPlanWithState_EmptyUsedEdgesNeverReuses）：单节点/
// 孤立网络没有边可判活，vacuous true 会把“无边”状态误钉死。
func PlanAllowedIPsWithState(cache app.RouteStateCache, networkID uint,
	peers []*models.WireGuard, links []*models.WireGuardLink,
	policy RoutingPolicy, now time.Time) (*RouteState, bool, error) {

	var changed bool
	currentInputsHash := hashPlanInputs(peers, links, policy)
	idToPeer, order := buildNodeIndexSorted(peers)
	res, err := cache.WithLock(networkID, func(prevAny any) (any, error) {
		var prev *RouteState
		if prevAny != nil {
			prev = prevAny.(*RouteState)
		}
		planner := &dijkstraAllowedIPsPlanner{policy: policy}
		adjs, err := planner.BuildGraph(peers, links)
		if err != nil {
			return nil, err
		}
		spfAdjs := filterAdjacencyForSymmetricLinks(order, filterAdjacencyForSPF(order, adjs, idToPeer, policy))
		topologyHash := hashGraphMembership(order, adjs, spfAdjs)

		// 1) 冷却复用：配置身份不变 + 期内 + 存在在用边 + 在用边全部存活
		if prev != nil && prev.InputsHash == currentInputsHash &&
			prev.TopologyHash == topologyHash &&
			now.Sub(prev.LastChange) < policy.RouteSwitchCooldown &&
			len(prev.UsedEdges) > 0 && usedEdgesAlive(prev.UsedEdges, idToPeer, policy) {
			return prev, nil
		}

		// 2) 重算（注入钉边）
		if prev != nil {
			planner.policy.PinnedEdges = prev.UsedEdges
		}
		cidrByID, err := buildNodeCIDRMap(order, idToPeer)
		if err != nil {
			return nil, err
		}
		cfgs, adjs, finalEdges, err := planner.computeFromGraph(order, idToPeer, cidrByID, adjs, spfAdjs)
		if err != nil {
			return nil, err
		}

		next := &RouteState{
			UsedEdges:    collectUsedEdges(finalEdges),
			PlanHash:     hashPlan(cfgs),
			InputsHash:   currentInputsHash,
			TopologyHash: topologyHash,
			PeerConfigs:  cfgs,
			Adjs:         adjs,
			FinalEdges:   finalEdges,
			LastChange:   now,
		}

		// 3) 变更检测
		if prev != nil && prev.PlanHash == next.PlanHash {
			next.LastChange = prev.LastChange // hash 没变不刷新冷却计时
			return next, nil
		}

		// Fix B（spec §7）：master 重启后（prev == nil）的首次 plan 只是把内存态和 DB
		// 现状对齐，不代表拓扑真的发生了变化——不算 changed，也不 EmitChange，避免重启
		// 后对所有 network 的 Task-14 推送风暴/事件刷屏。
		if prev == nil {
			return next, nil
		}

		changed = true
		added, removed := diffEdges(prev.UsedEdges, next.UsedEdges)
		cache.EmitChange(&RouteChange{NetworkID: networkID, PlanHash: next.PlanHash, AddedEdges: added, RemovedEdges: removed})
		return next, nil
	})
	if err != nil {
		return nil, false, err
	}
	return res.(*RouteState), changed, nil
}

func hashGraphMembership(order []uint, graphs ...map[uint][]Edge) string {
	hash := sha256.New()
	for index, graph := range graphs {
		for _, from := range order {
			targets := make([]uint, 0, len(graph[from]))
			for _, edge := range graph[from] {
				targets = append(targets, edge.to)
			}
			sort.Slice(targets, func(i, j int) bool { return targets[i] < targets[j] })
			fmt.Fprintf(hash, "%d:%d:%v;", index, from, targets)
		}
	}
	return hex.EncodeToString(hash.Sum(nil))
}

// usedEdgesAlive 是冷却复用的“存活性”检查（metric identity，与 hashPlanInputs 的“配置身份”
// 正交）：任一在用边已死或明确未验证即打破冷却、立即重算。不可复用有三条独立依据——
//   - 权威信号:握手过旧，或 runtime 已有 peer 但从未握手;
//   - 兜底信号:探测缓存里明确的不可达哨兵(isDeadDirection,现已无探测写入,保留作防御)。
//
// 探测缺失/握手缺失不等于死——探测器抖动/尚未采样时不应误伤，仍视为存活。
// policy.NetworkTopologyCache 为 nil（单元测试常见）时视为全部存活，不参与判活。
func usedEdgesAlive(used map[EdgeKey]struct{}, idToPeer map[uint]*models.WireGuard, policy RoutingPolicy) bool {
	if policy.NetworkTopologyCache == nil {
		return true
	}
	for k := range used {
		if edgeHasObservedPeerWithoutSuccessfulHandshake(k.From, k.To, idToPeer, policy) {
			return false
		}
		if edgeHandshakeDead(k.From, k.To, idToPeer, policy) {
			return false
		}
		if isDeadDirection(policy.NetworkTopologyCache, k.From, k.To) ||
			isDeadDirection(policy.NetworkTopologyCache, k.To, k.From) {
			return false
		}
	}
	return true
}

func isDeadDirection(cache app.NetworkTopologyCache, from, to uint) bool {
	lat, ok := cache.GetLatencyMs(from, to)
	// isUnreachableLatency 与 planner（filterAdjacencyForSPF）共用同一份不可达哨兵定义：
	// math.MaxUint32 之外还包括 uint32(math.MaxInt32)（GetLatencyMs 的哨兵均值链路会产生）。
	// 判活标准必须与选路时的剔除标准一致，否则会对着一条 planner 都不会选的死链继续复用。
	return ok && isUnreachableLatency(lat)
}

func collectUsedEdges(finalEdges map[uint][]Edge) map[EdgeKey]struct{} {
	out := make(map[EdgeKey]struct{}, 32)
	for owner, edges := range finalEdges {
		for _, e := range edges {
			out[NormalizeEdgeKey(owner, e.to)] = struct{}{}
		}
	}
	return out
}

func diffEdges(prev, next map[EdgeKey]struct{}) (added, removed []EdgeKey) {
	for k := range next {
		if _, ok := prev[k]; !ok {
			added = append(added, k)
		}
	}
	for k := range prev {
		if _, ok := next[k]; !ok {
			removed = append(removed, k)
		}
	}
	sort.Slice(added, func(i, j int) bool {
		return added[i].From < added[j].From || (added[i].From == added[j].From && added[i].To < added[j].To)
	})
	sort.Slice(removed, func(i, j int) bool {
		return removed[i].From < removed[j].From || (removed[i].From == removed[j].From && removed[i].To < removed[j].To)
	})
	return added, removed
}

// hashPlan 对 plan 结果做确定性哈希：owner → peer → AllowedIPs+endpoint。
func hashPlan(cfgs map[uint][]*pb.WireGuardPeerConfig) string {
	owners := make([]uint, 0, len(cfgs))
	for id := range cfgs {
		owners = append(owners, id)
	}
	sort.Slice(owners, func(i, j int) bool { return owners[i] < owners[j] })

	h := sha256.New()
	for _, owner := range owners {
		fmt.Fprintf(h, "o%d|", owner)
		for _, p := range cfgs[owner] { // computeAllowedIPs 已稳定排序
			ep := p.GetEndpoint() // pb getter 对 nil Endpoint 也安全
			fmt.Fprintf(h, "p%d;%s;%s;%s;%d;", p.GetId(), p.GetPublicKey(), ep.GetUri(), ep.GetHost(), ep.GetPort())
			for _, a := range p.GetAllowedIps() { // 已 sort.Strings
				fmt.Fprintf(h, "%s,", a)
			}
			fmt.Fprint(h, "|")
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

// hashPlanInputs 对 plan 的“配置输入”做确定性哈希，与 hashPlan（对“计算结果”哈希）正交：
// CRUD 改了配置（增删 peer/link、ACL、policy override）但恰好没改变计算结果时，PlanHash 可能
// 不变，但 InputsHash 一定会变——用于冷却复用的“配置身份”判定（Fix A）。
// 只 hash DB 侧原始配置字段，不 hash 探测得到的 latency/rate 等运行时指标（那些交给
// usedEdgesAlive 的存活性检查处理，避免探测噪声在冷却期内被误判为配置变化）。
func hashPlanInputs(peers []*models.WireGuard, links []*models.WireGuardLink, policy RoutingPolicy) string {
	h := sha256.New()

	// 1) peers（按 ID 排序）：身份 + 影响拓扑/选路的配置字段
	sortedPeers := make([]*models.WireGuard, len(peers))
	copy(sortedPeers, peers)
	sort.Slice(sortedPeers, func(i, j int) bool { return sortedPeers[i].ID < sortedPeers[j].ID })
	for _, p := range sortedPeers {
		if p == nil || p.WireGuardEntity == nil {
			continue
		}
		// Tags 参与 ACL 匹配（ACL.CanConnect 走 GetTags），AgentID 是 buildAdjacency 在线判定
		// （online()）与 runtimeInfo 关联的 key——两者变化都会改变选路结果，必须纳入配置身份。
		// Tags 排序前先拷贝，避免原地打乱调用方持有的 model 切片。
		tags := make([]string, len(p.Tags))
		copy(tags, p.Tags)
		sort.Strings(tags)
		fmt.Fprintf(h, "peer|%d|%s|%s|%s|%d|%d|%d|tags:%s|",
			p.ID, p.AgentIDOrEmpty(), p.PrivateKey, p.LocalAddress, p.ListenPort, p.WsListenPort, p.NetworkID, strings.Join(tags, ","))

		eps := make([]*models.Endpoint, len(p.AdvertisedEndpoints))
		copy(eps, p.AdvertisedEndpoints)
		sort.Slice(eps, func(i, j int) bool {
			a, b := eps[i], eps[j]
			if a == nil || a.EndpointEntity == nil {
				return true
			}
			if b == nil || b.EndpointEntity == nil {
				return false
			}
			if a.Host != b.Host {
				return a.Host < b.Host
			}
			if a.Port != b.Port {
				return a.Port < b.Port
			}
			if a.Uri != b.Uri {
				return a.Uri < b.Uri
			}
			return a.Type < b.Type
		})
		for _, e := range eps {
			if e == nil || e.EndpointEntity == nil {
				continue
			}
			fmt.Fprintf(h, "ep|%s|%d|%s|%s;", e.Host, e.Port, e.Uri, e.Type)
		}
		fmt.Fprint(h, "|")
	}

	// 2) links（按 ID 排序）：拓扑边的配置字段（LatencyMs 这里是配置/预设值，不是探测值）
	sortedLinks := make([]*models.WireGuardLink, len(links))
	copy(sortedLinks, links)
	sort.Slice(sortedLinks, func(i, j int) bool { return sortedLinks[i].ID < sortedLinks[j].ID })
	for _, l := range sortedLinks {
		if l == nil || l.WireGuardLinkEntity == nil {
			continue
		}
		fmt.Fprintf(h, "link|%d|%d|%d|%t|%d|%d|%d|%d|%d|",
			l.ID, l.FromWireGuardID, l.ToWireGuardID, l.Active,
			l.UpBandwidthMbps, l.DownBandwidthMbps, l.LatencyMs, l.ToEndpointIDOrZero(), l.DialMode)
	}

	// 3) ACL 原始配置：nil → 空字节，非 nil 直接序列化（Links 字段未被使用，AclConfig 变化即
	// 代表规则变化）
	if policy.ACL != nil {
		if b, err := json.Marshal(policy.ACL); err == nil {
			h.Write(b)
		}
	}

	// 4) RoutingPolicyOverride 落点的四个可覆盖数值参数（见 models.RoutingPolicyParams /
	// ApplyPolicyOverride），覆盖生效会直接体现在这里
	fmt.Fprintf(h, "|pol|%v|%v|%d|%v", policy.PinnedEdgeDiscount, policy.RouteSwitchCooldown, policy.LatencyBucketMs, policy.InverseBandwidthWeight)

	return hex.EncodeToString(h.Sum(nil))
}
