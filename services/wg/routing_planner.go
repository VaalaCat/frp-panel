package wg

import (
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"net/netip"
	"sort"
	"time"

	"github.com/samber/lo"
	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
)

// isExternalMember 判定节点是否为 external 成员；此类成员不绑定 Agent，不上报主动探测数据。
func isExternalMember(p *models.WireGuard) bool {
	return p != nil && p.WireGuardEntity != nil && p.MemberKind == defs.WGMemberExternal
}

// WireGuard 的 AllowedIPs 同时承担两件事：
// 1) 出站选路：目的 IP 匹配哪个 peer 的 AllowedIPs，就把包发给哪个 peer
// 2) 入站源地址校验：从某 peer 解密出来的 inner packet，其 source IP 必须落在该 peer 的 AllowedIPs
//
// 因此，多跳转发时，某节点 i 从“上一跳 peer=j”收到的包，其 inner source 仍是“原始源节点 s 的 /32”，
// 所以 i 配置 peer(j) 的 AllowedIPs 必须包含这些会经由 j 转发进来的“源地址集合”，否则会直接丢包。
// 思路：
// - 在一个“对称权重”的图上做最短路（保证路径可逆，避免重复/冲突）
// - 同时产出：
//   - Out(i->nextHop): i 出站时，哪些目的 /32 应走 nextHop（目的集合）
//   - In(i<-prevHop): i 入站时，从 prevHop 过来的包允许哪些源 /32（源集合）
// - 最终对每个 i 的每个直连 peer(j)，AllowedIPs = Out(i->j) ∪ In(i<-j)
// - 严格校验：对同一节点 i，不允许出现同一个 /32 同时出现在多个 peer 的 AllowedIPs（否则 WG 行为不确定）

type AllowedIPsPlanner interface {
	// Compute 基于拓扑与链路指标，计算每个节点应配置到直连邻居的 AllowedIPs。
	// 输入的 peers 应包含同一 Network 下的所有 WireGuard 节点，links 为其有向链路。
	// 返回：节点ID->PeerConfig 列表，节点ID->Edge 列表（完整候选图，用于展示）。
	Compute(peers []*models.WireGuard, links []*models.WireGuardLink) (map[uint][]*pb.WireGuardPeerConfig, map[uint][]Edge, error)
	// BuildGraph 基于拓扑与链路指标，返回完整候选图（用于展示/诊断）。
	BuildGraph(peers []*models.WireGuard, links []*models.WireGuardLink) (map[uint][]Edge, error)
	// BuildFinalGraph 返回“最终下发的直连边”与其 routes（用于展示 SPF 结果）。
	BuildFinalGraph(peers []*models.WireGuard, links []*models.WireGuardLink) (map[uint][]Edge, error)
}

type dijkstraAllowedIPsPlanner struct {
	policy RoutingPolicy
}

func NewDijkstraAllowedIPsPlanner(policy RoutingPolicy) AllowedIPsPlanner {
	return &dijkstraAllowedIPsPlanner{policy: policy}
}

func PlanAllowedIPs(peers []*models.WireGuard, links []*models.WireGuardLink, policy RoutingPolicy) (map[uint][]*pb.WireGuardPeerConfig, map[uint][]Edge, error) {
	return NewDijkstraAllowedIPsPlanner(policy).Compute(peers, links)
}

func (p *dijkstraAllowedIPsPlanner) Compute(peers []*models.WireGuard, links []*models.WireGuardLink) (map[uint][]*pb.WireGuardPeerConfig, map[uint][]Edge, error) {
	cfgs, adj, _, err := p.computeFull(peers, links)
	return cfgs, adj, err
}

// computeFull 与 Compute 相同，但额外返回“最终下发的直连边”（finalEdges），供 RouteStateCache
// 记录本次实际在用的边集合（用于冷却期断链检测与钉边注入）。
func (p *dijkstraAllowedIPsPlanner) computeFull(peers []*models.WireGuard, links []*models.WireGuardLink) (map[uint][]*pb.WireGuardPeerConfig, map[uint][]Edge, map[uint][]Edge, error) {
	if len(peers) == 0 {
		return map[uint][]*pb.WireGuardPeerConfig{}, map[uint][]Edge{}, map[uint][]Edge{}, nil
	}

	idToPeer, order := buildNodeIndexSorted(peers)
	cidrByID, err := buildNodeCIDRMap(order, idToPeer)
	if err != nil {
		return nil, nil, nil, err
	}

	adj, err := p.BuildGraph(peers, links)
	if err != nil {
		return nil, nil, nil, err
	}
	// SPF 参与的边：显式边 + 已探测可达的推断边，并要求“可用于转发”的边必须双向存在
	spfAdj := filterAdjacencyForSPF(order, adj, idToPeer, p.policy)
	spfAdj = filterAdjacencyForSymmetricLinks(order, spfAdj)
	return p.computeFromGraph(order, idToPeer, cidrByID, adj, spfAdj)
}

func (p *dijkstraAllowedIPsPlanner) computeFromGraph(order []uint, idToPeer map[uint]*models.WireGuard,
	cidrByID map[uint][]string, adj, spfAdj map[uint][]Edge) (map[uint][]*pb.WireGuardPeerConfig, map[uint][]Edge, map[uint][]Edge, error) {
	peerCfgs, finalEdges, err := computeAllowedIPs(order, idToPeer, cidrByID, spfAdj, adj, p.policy)
	if err != nil {
		return nil, nil, nil, err
	}

	// 填充没有链路的节点（展示用）
	for _, id := range order {
		if _, ok := adj[id]; !ok {
			adj[id] = []Edge{}
		}
		if _, ok := finalEdges[id]; !ok {
			finalEdges[id] = []Edge{}
		}
		if _, ok := peerCfgs[id]; !ok {
			peerCfgs[id] = []*pb.WireGuardPeerConfig{}
		}
	}

	return peerCfgs, adj, finalEdges, nil
}

func (p *dijkstraAllowedIPsPlanner) BuildGraph(peers []*models.WireGuard, links []*models.WireGuardLink) (map[uint][]Edge, error) {
	if len(peers) == 0 {
		return map[uint][]Edge{}, nil
	}
	idToPeer, order := buildNodeIndexSorted(peers)
	resolvedLinks, err := resolveWireGuardLinkDialModes(idToPeer, filterExternalManualLinks(idToPeer, links))
	if err != nil {
		return nil, err
	}
	adj := buildAdjacency(order, idToPeer, resolvedLinks, p.policy)
	for _, id := range order {
		if _, ok := adj[id]; !ok {
			adj[id] = []Edge{}
		}
	}
	return adj, nil
}

func (p *dijkstraAllowedIPsPlanner) BuildFinalGraph(peers []*models.WireGuard, links []*models.WireGuardLink) (map[uint][]Edge, error) {
	if len(peers) == 0 {
		return map[uint][]Edge{}, nil
	}

	idToPeer, order := buildNodeIndexSorted(peers)
	cidrByID, err := buildNodeCIDRMap(order, idToPeer)
	if err != nil {
		return nil, err
	}

	resolvedLinks, err := resolveWireGuardLinkDialModes(idToPeer, filterExternalManualLinks(idToPeer, links))
	if err != nil {
		return nil, err
	}
	adj := buildAdjacency(order, idToPeer, resolvedLinks, p.policy)
	spfAdj := filterAdjacencyForSPF(order, adj, idToPeer, p.policy)
	spfAdj = filterAdjacencyForSymmetricLinks(order, spfAdj)

	_, finalEdges, err := computeAllowedIPs(order, idToPeer, cidrByID, spfAdj, adj, p.policy)
	if err != nil {
		return nil, err
	}
	for _, id := range order {
		if _, ok := finalEdges[id]; !ok {
			finalEdges[id] = []Edge{}
		}
	}
	return finalEdges, nil
}

// Edge 表示候选/最终图里的“有向直连边”。
type Edge struct {
	to         uint
	latency    uint32
	upMbps     uint32
	toEndpoint *models.Endpoint // 指定的目标端点，可能为 nil
	dialMode   pb.WireGuardLinkDialMode
	routes     []string // 最终展示：该直连 peer 承载的路由（AllowedIPs）
	explicit   bool     // true: 显式 link；false: 推断/探测用 link
}

// EdgeKey 无向边标识（From < To 归一）。
type EdgeKey struct{ From, To uint }

// NormalizeEdgeKey 将一对节点 ID 归一为无向边标识（较小者作为 From）。
func NormalizeEdgeKey(a, b uint) EdgeKey {
	if a > b {
		a, b = b, a
	}
	return EdgeKey{From: a, To: b}
}

func (e *Edge) ToPB() *pb.WireGuardLink {
	link := &pb.WireGuardLink{
		ToWireguardId:   uint32(e.to),
		LatencyMs:       e.latency,
		UpBandwidthMbps: e.upMbps,
		Active:          true,
		DialMode:        e.dialMode,
		Routes:          e.routes,
	}
	if e.toEndpoint != nil {
		link.ToEndpoint = e.toEndpoint.ToPB()
	}
	return link
}

// buildNodeIndexSorted 返回：id->peer 映射 与 按 id 排序的 order（用于确定性）
func buildNodeIndexSorted(peers []*models.WireGuard) (map[uint]*models.WireGuard, []uint) {
	idToPeer := make(map[uint]*models.WireGuard, len(peers))
	order := make([]uint, 0, len(peers))
	for _, p := range peers {
		if p == nil {
			continue
		}
		id := uint(p.ID)
		idToPeer[id] = p
		order = append(order, id)
	}
	sort.Slice(order, func(i, j int) bool { return order[i] < order[j] })
	return idToPeer, order
}

type configuredLinkPair struct {
	lowToHigh *models.WireGuardLink
	highToLow *models.WireGuardLink
}

func filterExternalManualLinks(idToPeer map[uint]*models.WireGuard, links []*models.WireGuardLink) []*models.WireGuardLink {
	filtered := make([]*models.WireGuardLink, 0, len(links))
	for _, link := range links {
		if link == nil || link.WireGuardLinkEntity == nil {
			filtered = append(filtered, link)
			continue
		}
		from := idToPeer[link.FromWireGuardID]
		to := idToPeer[link.ToWireGuardID]
		// behavior change: links touching any known external are replaced by its static access-point edge.
		if isExternalMember(from) || isExternalMember(to) {
			continue
		}
		filtered = append(filtered, link)
	}
	return filtered
}

func resolveWireGuardLinkDialModes(idToPeer map[uint]*models.WireGuard, links []*models.WireGuardLink) ([]*models.WireGuardLink, error) {
	pairs, err := collectConfiguredLinkPairs(links)
	if err != nil {
		return nil, err
	}
	keys := lo.Keys(pairs)
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].From != keys[j].From {
			return keys[i].From < keys[j].From
		}
		return keys[i].To < keys[j].To
	})
	resolved := make([]*models.WireGuardLink, 0, len(links))
	for _, key := range keys {
		lowToHigh, highToLow, err := resolveConfiguredLinkPair(key, pairs[key], idToPeer)
		if err != nil {
			return nil, err
		}
		resolved = append(resolved, lowToHigh, highToLow)
	}
	return resolved, nil
}

func collectConfiguredLinkPairs(links []*models.WireGuardLink) (map[EdgeKey]*configuredLinkPair, error) {
	pairs := make(map[EdgeKey]*configuredLinkPair, len(links)/2)
	for _, link := range links {
		if link == nil || link.WireGuardLinkEntity == nil {
			continue
		}
		from, to := link.FromWireGuardID, link.ToWireGuardID
		if from == 0 || to == 0 || from == to {
			return nil, fmt.Errorf("invalid wireguard link endpoints %d -> %d", from, to)
		}
		key := NormalizeEdgeKey(from, to)
		pair := pairs[key]
		if pair == nil {
			pair = &configuredLinkPair{}
			pairs[key] = pair
		}
		if from == key.From {
			if pair.lowToHigh != nil {
				return nil, fmt.Errorf("duplicate wireguard link record %d -> %d", from, to)
			}
			pair.lowToHigh = link
			continue
		}
		if pair.highToLow != nil {
			return nil, fmt.Errorf("duplicate wireguard link record %d -> %d", from, to)
		}
		pair.highToLow = link
	}
	return pairs, nil
}

func resolveConfiguredLinkPair(key EdgeKey, pair *configuredLinkPair, idToPeer map[uint]*models.WireGuard) (*models.WireGuardLink, *models.WireGuardLink, error) {
	if pair.lowToHigh == nil || pair.highToLow == nil {
		return nil, nil, fmt.Errorf("wireguard link pair %d <-> %d is missing reverse record", key.From, key.To)
	}
	lowPeer, lowOK := idToPeer[key.From]
	highPeer, highOK := idToPeer[key.To]
	if !lowOK || !highOK {
		return nil, nil, fmt.Errorf("wireguard link pair %d <-> %d references unknown member", key.From, key.To)
	}
	if pair.lowToHigh.NetworkID != pair.highToLow.NetworkID || pair.lowToHigh.Active != pair.highToLow.Active {
		return nil, nil, fmt.Errorf("wireguard link pair %d <-> %d has inconsistent records", key.From, key.To)
	}

	lowMode, highMode, err := resolveConfiguredPairDialModes(key, pair, lowPeer, highPeer)
	if err != nil {
		return nil, nil, err
	}
	if err := validateActiveLinkDirection(key, pair, highMode, lowPeer, highPeer); err != nil {
		return nil, nil, err
	}
	return cloneWireGuardLinkForPlanner(pair.lowToHigh, lowMode),
		cloneWireGuardLinkForPlanner(pair.highToLow, highMode), nil
}

func resolveConfiguredPairDialModes(key EdgeKey, pair *configuredLinkPair, lowPeer, highPeer *models.WireGuard) (pb.WireGuardLinkDialMode, pb.WireGuardLinkDialMode, error) {
	lowMode := plannerConfiguredDialMode(pair.lowToHigh.DialMode)
	highMode := plannerConfiguredDialMode(pair.highToLow.DialMode)
	switch {
	case lowMode == pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_AUTO &&
		highMode == pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_AUTO:
		lowMode, highMode = resolveAutoDialDirection(pair.lowToHigh.Active, lowPeer, highPeer)
		if lowMode == pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_UNSPECIFIED {
			return 0, 0, fmt.Errorf("wireguard link pair %d <-> %d has no compatible endpoint", key.From, key.To)
		}
	case lowMode == pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_ACTIVE &&
		highMode == pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_PASSIVE:
	case lowMode == pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_PASSIVE &&
		highMode == pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_ACTIVE:
	default:
		return 0, 0, fmt.Errorf("wireguard link pair %d <-> %d has invalid dial mode pair %s/%s", key.From, key.To, lowMode, highMode)
	}
	return lowMode, highMode, nil
}

func validateActiveLinkDirection(key EdgeKey, pair *configuredLinkPair, highMode pb.WireGuardLinkDialMode, lowPeer, highPeer *models.WireGuard) error {
	if !pair.lowToHigh.Active {
		return nil
	}
	activeLink, activeFrom, activeTo := pair.lowToHigh, lowPeer, highPeer
	if highMode == pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_ACTIVE {
		activeLink, activeFrom, activeTo = pair.highToLow, highPeer, lowPeer
	}
	if linkDirectionHasCompatibleEndpoint(activeFrom, activeTo, activeLink) {
		return nil
	}
	return fmt.Errorf("wireguard link pair %d <-> %d active direction has no compatible endpoint", key.From, key.To)
}

func plannerConfiguredDialMode(mode pb.WireGuardLinkDialMode) pb.WireGuardLinkDialMode {
	if mode == pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_UNSPECIFIED {
		return pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_AUTO
	}
	return mode
}

func resolveAutoDialDirection(active bool, lowPeer, highPeer *models.WireGuard) (pb.WireGuardLinkDialMode, pb.WireGuardLinkDialMode) {
	if !active || len(usableEndpoints(lowPeer, highPeer)) > 0 {
		return pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_ACTIVE,
			pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_PASSIVE
	}
	if len(usableEndpoints(highPeer, lowPeer)) > 0 {
		return pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_PASSIVE,
			pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_ACTIVE
	}
	return pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_UNSPECIFIED,
		pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_UNSPECIFIED
}

func linkDirectionHasCompatibleEndpoint(from, to *models.WireGuard, link *models.WireGuardLink) bool {
	if link != nil && plannerConfiguredDialMode(link.DialMode) != pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_AUTO && link.ToEndpoint != nil {
		return transportUsableBetween(from, to, endpointTransportName(link.ToEndpoint))
	}
	return len(usableEndpoints(from, to)) > 0
}

func cloneWireGuardLinkForPlanner(link *models.WireGuardLink, mode pb.WireGuardLinkDialMode) *models.WireGuardLink {
	clone := *link
	entity := *link.WireGuardLinkEntity
	clone.WireGuardLinkEntity = &entity
	clone.DialMode = mode
	if mode == pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_PASSIVE ||
		plannerConfiguredDialMode(link.DialMode) == pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_AUTO {
		clone.ToEndpoint = nil
		clone.ToEndpointID = nil
	}
	return &clone
}

// buildNodeCIDRMap 返回每个节点的目的 CIDR 集合:首元素恒为其 /32 主地址,后接其
// 宣告的子网路由(spec §6)。Out/In 聚合遍历消费整个集合,使宣告子网随 /32 一起
// 传播进沿途节点的 AllowedIPs。
func buildNodeCIDRMap(order []uint, idToPeer map[uint]*models.WireGuard) (map[uint][]string, error) {
	out := make(map[uint][]string, len(order))
	for _, id := range order {
		p := idToPeer[id]
		if p == nil {
			continue
		}
		base, err := p.AsBasePeerConfig(nil)
		if err != nil || len(base.GetAllowedIps()) == 0 {
			return nil, fmt.Errorf("invalid wireguard local address for id=%d", id)
		}
		cidrs := []string{base.GetAllowedIps()[0]} // 首元素恒为 /32 主地址
		for _, r := range p.AdvertisedRoutes {
			if r != "" {
				cidrs = append(cidrs, r) // 宣告子网一并作为该节点的目的集合(spec §6)
			}
		}
		out[id] = cidrs
	}
	return out, nil
}

// buildAdjacency 构建“候选直连边”：
// 1) 显式链路（管理员配置）直接加入
// 2) 若某节点具备 endpoint，则其他节点可按 ACL 推断直连它（用于探测/候选）
func buildAdjacency(order []uint, idToPeer map[uint]*models.WireGuard, links []*models.WireGuardLink, policy RoutingPolicy) map[uint][]Edge {
	adj := make(map[uint][]Edge, len(order))

	online := func(id uint) bool {
		if policy.Connections == nil {
			return true
		}
		p := idToPeer[id]
		if p == nil || p.AgentID == nil {
			return false
		}
		// 控制连接在线即视为可达；无活动连接时继续沿用最近心跳阈值。
		if policy.Connections.Get(*p.AgentID) != nil {
			return true
		}
		// 无活动连接时回退到最近一次可观测心跳。
		lastSeenAt, ok := policy.Connections.GetLastSeenAt(*p.AgentID)
		if !ok {
			return false
		}
		if policy.OfflineThreshold > 0 && time.Since(lastSeenAt) > policy.OfflineThreshold {
			return false
		}
		return true
	}

	// 1) 显式链路
	for _, l := range links {
		if l == nil || !l.Active {
			continue
		}
		from := l.FromWireGuardID
		to := l.ToWireGuardID
		if _, ok := idToPeer[from]; !ok {
			continue
		}
		if _, ok := idToPeer[to]; !ok {
			continue
		}
		// external 唯一的边是下方静态注入的接入点边;显式 link 不适用于 external,
		// 避免管理员手动 link 与静态边重复(spec §5.2)。
		if isExternalMember(idToPeer[from]) || isExternalMember(idToPeer[to]) {
			continue
		}
		if !online(from) || !online(to) {
			continue
		}
		// 显式链路指定的 endpoint 与两端传输能力不交时,链路不可用(spec §4.3)
		if l.ToEndpoint != nil && !transportUsableBetween(idToPeer[from], idToPeer[to], endpointTransportName(l.ToEndpoint)) {
			continue
		}
		// 如果两个 peer 都没有"可用"endpoint,则不建立链路(无法直连)
		if len(usableEndpoints(idToPeer[to], idToPeer[from])) == 0 && len(usableEndpoints(idToPeer[from], idToPeer[to])) == 0 {
			continue
		}

		latency := l.LatencyMs
		if latency == 0 {
			if policy.NetworkTopologyCache != nil {
				if latencyMs, ok := policy.NetworkTopologyCache.GetLatencyMs(from, to); ok {
					latency = latencyMs
				}
			}
			if latency == 0 {
				latency = policy.DefaultEndpointLatencyMs
			}
		}

		adj[from] = append(adj[from], Edge{
			to:         to,
			latency:    latency,
			upMbps:     l.UpBandwidthMbps,
			toEndpoint: l.ToEndpoint,
			dialMode:   l.DialMode,
			explicit:   true,
		})
	}

	// 2) 推断/探测用边：若某节点具备 endpoint，则所有其他节点可直连它
	edgeSet := make(map[[2]uint]struct{}, 64)
	for from, edges := range adj {
		for _, e := range edges {
			edgeSet[[2]uint{from, e.to}] = struct{}{}
		}
	}

	for _, to := range order {
		peerTo := idToPeer[to]
		if peerTo == nil || len(peerTo.AdvertisedEndpoints) == 0 {
			continue
		}
		// external 是静态叶子,即使意外配置了 endpoint 也不参与推断边(唯一边下方静态注入)
		if isExternalMember(peerTo) {
			continue
		}
		for _, from := range order {
			if from == to {
				continue
			}
			// external 是静态叶子,不参与推断边(其唯一的边在下方静态注入)
			if isExternalMember(idToPeer[from]) {
				continue
			}
			if _, ok := idToPeer[from]; !ok {
				continue
			}
			if !online(from) || !online(to) {
				continue
			}
			// from 连不上 to 的任何 endpoint(传输能力不交)则双向都不建推断边
			if len(usableEndpoints(idToPeer[from], peerTo)) == 0 {
				continue
			}

			latency := policy.DefaultEndpointLatencyMs
			if policy.NetworkTopologyCache != nil {
				if latencyMs, ok := policy.NetworkTopologyCache.GetLatencyMs(from, to); ok {
					latency = latencyMs
				}
			}

			// 注意：推断边需要按“两个方向”分别判断 ACL 并分别建边。
			// 这样即使 from 没有 endpoint，也能被 endpoint 节点纳入邻接（满足对称直连 peer 的要求）。

			// from -> to
			if policy.ACL == nil || policy.ACL.CanConnect(idToPeer[from], idToPeer[to]) {
				key := [2]uint{from, to}
				if _, exists := edgeSet[key]; !exists {
					adj[from] = append(adj[from], Edge{
						to:       to,
						latency:  latency,
						upMbps:   policy.DefaultEndpointUpMbps,
						dialMode: pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_ACTIVE,
						explicit: false,
					})
					edgeSet[key] = struct{}{}
				}
			}

			// to -> from（反向边同样使用同一对节点的 latency 估计；GetLatencyMs 本身已做正反向兜底）
			if policy.ACL == nil || policy.ACL.CanConnect(idToPeer[to], idToPeer[from]) {
				key := [2]uint{to, from}
				if _, exists := edgeSet[key]; !exists {
					adj[to] = append(adj[to], Edge{
						to:       from,
						latency:  latency,
						upMbps:   policy.DefaultEndpointUpMbps,
						dialMode: pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_ACTIVE,
						explicit: false,
					})
					edgeSet[key] = struct{}{}
				}
			}
		}
	}

	// 3) external 静态叶子:唯一的边 external <-> 接入点(spec §5.2)。
	// 无需探测数据即成立——设备不跑 frp-panel,没有探测来源;
	// external 不绑定 Agent，因此仅检查接入点在线状态。
	for _, id := range order {
		p := idToPeer[id]
		if p == nil || !isExternalMember(p) {
			continue
		}
		if p.AccessPointWGID == nil {
			continue
		}
		ap := *p.AccessPointWGID
		if ap == id {
			continue
		}
		apPeer, ok := idToPeer[ap]
		if !ok || apPeer == nil || isExternalMember(apPeer) {
			continue // 接入点不在本网络或本身是 external:配置错误,不成边
		}
		if !online(ap) {
			continue // 接入点离线,external 不可达(spec §11)
		}
		for _, pair := range [][2]uint{{id, ap}, {ap, id}} {
			if _, exists := edgeSet[pair]; exists {
				continue
			}
			adj[pair[0]] = append(adj[pair[0]], Edge{
				to:       pair[1],
				latency:  policy.DefaultEndpointLatencyMs,
				upMbps:   policy.DefaultEndpointUpMbps,
				dialMode: externalLinkDialMode(idToPeer[pair[0]]),
				explicit: true, // 静态边视为显式:不受推断边的对称过滤裁剪
			})
			edgeSet[pair] = struct{}{}
		}
	}

	// 稳定排序：保证遍历顺序确定性
	for _, from := range order {
		if edges, ok := adj[from]; ok {
			sort.SliceStable(edges, func(i, j int) bool {
				if edges[i].explicit != edges[j].explicit {
					return edges[i].explicit // explicit 优先
				}
				return edges[i].to < edges[j].to
			})
			adj[from] = edges
		}
	}

	return adj
}

func externalLinkDialMode(from *models.WireGuard) pb.WireGuardLinkDialMode {
	// behavior change: external devices initiate the tunnel to their managed access point.
	if isExternalMember(from) {
		return pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_ACTIVE
	}
	return pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_PASSIVE
}

func isUnreachableLatency(latency uint32) bool {
	// 兼容两类不可达哨兵：
	// - math.MaxUint32（历史实现）
	// - math.MaxInt32（部分展示/转换链路里会出现 2147483647）
	return latency == math.MaxUint32 || latency == uint32(math.MaxInt32)
}

// filterAdjacencyForSPF：握手判死或 runtime 明确观测到尚未握手的边一律剔除；
// 其余显式边直接保留；推断边必须有探测数据，且不可达哨兵值剔除。
func filterAdjacencyForSPF(order []uint, adj map[uint][]Edge, idToPeer map[uint]*models.WireGuard, policy RoutingPolicy) map[uint][]Edge {
	ret := make(map[uint][]Edge, len(order))
	for from, edges := range adj {
		for _, e := range edges {
			// behavior change: preconnected peers without any successful handshake are not routing links yet.
			if edgeHasObservedPeerWithoutSuccessfulHandshake(from, e.to, idToPeer, policy) {
				continue
			}
			// 权威判死:握手过旧超阈值即剔边(对显式/推断边、udp/ws/kernel 均生效)。这是
			// 唯一能反映“隧道真死”的传输无关信号；endpoint 物理可达/virt TCP 探测都替代不了它
			// （UDP 被封时 endpoint ICMP 仍通、kernel 节点不应答 virt TCP）。
			if edgeHandshakeDead(from, e.to, idToPeer, policy) {
				continue
			}
			if e.explicit {
				ret[from] = append(ret[from], e)
				continue
			}
			if policy.NetworkTopologyCache == nil {
				continue
			}
			latency, ok := policy.NetworkTopologyCache.GetLatencyMs(from, e.to)
			if !ok {
				// 无延迟采样,但握手新鲜时保留该推断边:握手是隧道可用的权威证据(与判死同源,
				// 传输无关),比 ping 采样更强。否则 NAT 节点会死锁在“preconnect 握上手却永远拿不到
				// 路由”——它的 virt-ping 需要 AllowedIPs 才能路由、endpoint-ping 又常年无采样,两路
				// GetLatencyMs 都 ok=false。用 buildAdjacency 的估计延迟兜底(e.latency,通常
				// DefaultEndpointLatencyMs);一旦被下发路由,真实 latency 随后即可采样并在下一轮取代它。
				if edgeHandshakeAlive(from, e.to, idToPeer, policy) {
					ret[from] = append(ret[from], e)
				}
				continue
			}
			if isUnreachableLatency(latency) {
				continue
			}
			e.latency = latency
			ret[from] = append(ret[from], e)
		}
	}
	for _, id := range order {
		if _, ok := ret[id]; !ok {
			ret[id] = []Edge{}
		}
	}
	return ret
}

// filterAdjacencyForSymmetricLinks 仅保留“存在反向直连边”的邻接（用于可转发 SPF）。
func filterAdjacencyForSymmetricLinks(order []uint, adj map[uint][]Edge) map[uint][]Edge {
	ret := make(map[uint][]Edge, len(order))
	edgeSet := make(map[[2]uint]struct{}, 64)
	for from, edges := range adj {
		for _, e := range edges {
			edgeSet[[2]uint{from, e.to}] = struct{}{}
		}
	}
	for from, edges := range adj {
		for _, e := range edges {
			if _, ok := edgeSet[[2]uint{e.to, from}]; !ok {
				continue
			}
			ret[from] = append(ret[from], e)
		}
	}
	for _, id := range order {
		if _, ok := ret[id]; !ok {
			ret[id] = []Edge{}
		}
	}
	return ret
}

type directedEdgeInfo struct {
	latency    uint32
	upMbps     uint32
	toEndpoint *models.Endpoint
	dialMode   pb.WireGuardLinkDialMode
	explicit   bool
}

// computeAllowedIPs 是“最终下发路由”的核心：
// - 在 spfAdj 上构建“对称权重的无向图”
// - 对每个 src 做一次 Dijkstra，得到最短路树 prev
// - 同时生成 Out(dst prefixes) 与 In(src prefixes) 并合并到每条直连 peer 的 AllowedIPs
func computeAllowedIPs(
	order []uint,
	idToPeer map[uint]*models.WireGuard,
	cidrByID map[uint][]string,
	spfAdj map[uint][]Edge,
	fullAdj map[uint][]Edge, // 用于展示补齐 latency/up/endpoint
	policy RoutingPolicy,
) (map[uint][]*pb.WireGuardPeerConfig, map[uint][]Edge, error) {
	// 构建 directed edge info（用于 endpoint/展示），并构建 undirected graph（对称权重）
	dInfo := make(map[[2]uint]*directedEdgeInfo, 128)
	undir := make(map[uint][]undirectedNeighbor, len(order))

	// 先把 spfAdj 的 directed info 记下来
	for _, from := range order {
		for _, e := range spfAdj[from] {
			key := [2]uint{from, e.to}
			dInfo[key] = &directedEdgeInfo{
				latency:    e.latency,
				upMbps:     e.upMbps,
				toEndpoint: e.toEndpoint,
				dialMode:   e.dialMode,
				explicit:   e.explicit,
			}
		}
	}

	// 无向图：只添加“成对存在”的边，weight 用 max(w_uv, w_vu) 保证对称
	added := make(map[[2]uint]struct{}, 128)
	for _, u := range order {
		for _, e := range spfAdj[u] {
			v := e.to
			if u == v {
				continue
			}
			// 只处理一次 pair(u,v)
			a, b := u, v
			if a > b {
				a, b = b, a
			}
			pair := [2]uint{a, b}
			if _, ok := added[pair]; ok {
				continue
			}
			// 需要双向边信息
			uv, ok1 := dInfo[[2]uint{u, v}]
			vu, ok2 := dInfo[[2]uint{v, u}]
			if !ok1 || !ok2 || uv == nil || vu == nil {
				continue
			}
			// 用 policy.EdgeWeight 计算双向权重并取 max 做对称
			wuv := policy.EdgeWeight(u, Edge{to: v, latency: uv.latency, upMbps: uv.upMbps, toEndpoint: uv.toEndpoint, dialMode: uv.dialMode, explicit: uv.explicit}, idToPeer)
			wvu := policy.EdgeWeight(v, Edge{to: u, latency: vu.latency, upMbps: vu.upMbps, toEndpoint: vu.toEndpoint, dialMode: vu.dialMode, explicit: vu.explicit}, idToPeer)
			cost := edgeCost(a, b, math.Max(wuv, wvu))
			undir[a] = append(undir[a], undirectedNeighbor{to: b, cost: cost})
			undir[b] = append(undir[b], undirectedNeighbor{to: a, cost: cost})
			added[pair] = struct{}{}
		}
	}

	// 稳定排序
	for _, u := range order {
		neis := undir[u]
		sort.SliceStable(neis, func(i, j int) bool { return neis[i].to < neis[j].to })
		undir[u] = neis
	}

	// Out/ In 聚合：owner -> peer -> set[cidr]
	allowed := make(map[uint]map[uint]map[string]struct{}, len(order))

	canRelay := relayFilter(idToPeer, policy)
	for _, src := range order {
		prev := shortestPaths(order, src, undir, canRelay) // prev[dst] = 从 src 到 dst 的最短路上 dst 的前一跳

		// 1) 出站目的集合：dstCIDR -> nextHop(src,dst)
		for _, dst := range order {
			if dst == src {
				continue
			}
			if _, ok := prev[dst]; !ok {
				continue // unreachable
			}
			next := findNextHop(src, dst, prev)
			if next == 0 {
				continue
			}
			cidrs := cidrByID[dst]
			if len(cidrs) == 0 {
				continue
			}
			set := ensureAllowedSet(allowed, src, next)
			for _, cidr := range cidrs {
				set[cidr] = struct{}{}
			}
		}

		// 2) 入站源集合：srcCIDRs -> prevHop(src,dst) 归到 dst 节点的 peer(prevHop)
		srcCIDRs := cidrByID[src]
		if len(srcCIDRs) > 0 {
			for _, dst := range order {
				if dst == src {
					continue
				}
				pred, ok := prev[dst]
				if !ok || pred == 0 {
					continue
				}
				set := ensureAllowedSet(allowed, dst, pred)
				for _, cidr := range srcCIDRs {
					set[cidr] = struct{}{}
				}
			}
		}
	}

	// 构建 PeerConfigs，并做强校验（同一节点不允许 CIDR 分配到多个 peer）
	result := make(map[uint][]*pb.WireGuardPeerConfig, len(order))
	finalEdges := make(map[uint][]Edge, len(order))

	for _, owner := range order {
		peerToCIDRs := allowed[owner]
		if len(peerToCIDRs) == 0 {
			result[owner] = []*pb.WireGuardPeerConfig{}
			finalEdges[owner] = []Edge{}
			continue
		}

		seen := make(map[string]uint, 128)
		peerIDs := lo.Keys(peerToCIDRs)
		sort.Slice(peerIDs, func(i, j int) bool { return peerIDs[i] < peerIDs[j] })

		pcs := make([]*pb.WireGuardPeerConfig, 0, len(peerIDs))
		edges := make([]Edge, 0, len(peerIDs))

		for _, peerID := range peerIDs {
			cset := peerToCIDRs[peerID]
			if len(cset) == 0 {
				continue
			}
			remote := idToPeer[peerID]
			if remote == nil {
				continue
			}

			// endpoint：优先使用 spfAdj 的直连边的 toEndpoint（与实际更一致），
			// 再按两端传输能力过滤;能力不交时显式清空,防止 AsBasePeerConfig 的
			// AdvertisedEndpoints[0] fallback 绕过过滤(spec §4.3)
			info := dInfo[[2]uint{owner, peerID}]
			var picked *models.Endpoint
			if info != nil && info.dialMode == pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_ACTIVE {
				picked = pickPeerEndpoint(idToPeer[owner], remote, info.toEndpoint)
			}

			base, err := remote.AsBasePeerConfig(picked)
			if err != nil {
				return nil, nil, errors.Join(errors.New("build peer base config failed"), err)
			}
			if info == nil || info.dialMode != pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_ACTIVE || picked == nil {
				base.Endpoint = nil
			}

			cidrs := make([]string, 0, len(cset))
			for c := range cset {
				if prevOwner, ok := seen[c]; ok && prevOwner != peerID {
					return nil, nil, fmt.Errorf("duplicate allowed ip on node %d: %s appears in peer %d and peer %d", owner, c, prevOwner, peerID)
				}
				seen[c] = peerID
				cidrs = append(cidrs, c)
			}
			sort.Strings(cidrs)
			base.AllowedIps = lo.Uniq(cidrs)
			pcs = append(pcs, base)

			// 用 fullAdj 补齐展示指标（latency/up/endpoint）
			lat, up, ep, dialMode, explicit := lookupEdgeForDisplay(fullAdj, owner, peerID)
			edges = append(edges, Edge{
				to:         peerID,
				latency:    lat,
				upMbps:     up,
				toEndpoint: ep,
				dialMode:   dialMode,
				routes:     base.AllowedIps,
				explicit:   explicit,
			})
		}

		// 按 agent_id 稳定排序（保持原接口习惯）
		sort.SliceStable(pcs, func(i, j int) bool { return pcs[i].GetAgentId() < pcs[j].GetAgentId() })
		sort.SliceStable(edges, func(i, j int) bool { return edges[i].to < edges[j].to })

		result[owner] = pcs
		finalEdges[owner] = edges
	}

	return result, finalEdges, nil
}

func ensureAllowedSet(m map[uint]map[uint]map[string]struct{}, owner, peer uint) map[string]struct{} {
	if _, ok := m[owner]; !ok {
		m[owner] = make(map[uint]map[string]struct{}, 8)
	}
	if _, ok := m[owner][peer]; !ok {
		m[owner][peer] = make(map[string]struct{}, 32)
	}
	return m[owner][peer]
}

func lookupEdgeForDisplay(fullAdj map[uint][]Edge, from, to uint) (latency uint32, up uint32, ep *models.Endpoint, dialMode pb.WireGuardLinkDialMode, explicit bool) {
	edges := fullAdj[from]
	for _, e := range edges {
		if e.to == to {
			return e.latency, e.upMbps, e.toEndpoint, e.dialMode, e.explicit
		}
	}
	return 0, 0, nil, pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_UNSPECIFIED, false
}

// findNextHop 返回从 src 到 dst 的 nextHop（src 的直连邻居），依赖 prev[dst] = predecessor(dst)
func findNextHop(src, dst uint, prev map[uint]uint) uint {
	next := dst
	for {
		p, ok := prev[next]
		if !ok {
			return 0
		}
		if p == src {
			return next
		}
		next = p
	}
}

// 仅用于测试/诊断：解析 /32 的 host ip（校验格式）
func parseHostFromCIDR(c string) (netip.Addr, bool) {
	p, err := netip.ParsePrefix(c)
	if err != nil {
		return netip.Addr{}, false
	}
	return p.Addr(), true
}

// edgeHandshakeDead 是“边判死”的权威判定：a<->b 的握手年龄(双向取最大)超过
// HandshakeDeadThreshold 即视为链路已断。传输无关(内核/embedded 都上报 last_handshake_time)，
// 不依赖 ICMP 权限或 TCP 监听，因此对 udp-only 的 kernel 节点同样成立——这是 virt(TCP)探测
// 做不到的。无握手数据(ok=false)时返回 false：只在有正面证据时判死，不误伤新建/未探测的边。
func edgeHandshakeDead(aWGID, bWGID uint, idToPeer map[uint]*models.WireGuard, policy RoutingPolicy) bool {
	if policy.HandshakeDeadThreshold <= 0 {
		return false
	}
	age, ok := getHandshakeAgeBetween(aWGID, bWGID, idToPeer, policy)
	return ok && age > policy.HandshakeDeadThreshold
}

// edgeHandshakeAlive 是 edgeHandshakeDead 的对偶:a<->b 间存在“可观测且未超判死阈值”的握手即视为活。
// 与“无握手数据”(纯推断/未验证的边)严格区分——只有正面握手证据才算活,绝不对从未建立过的隧道
// 判活并下发路由。仅用于 filterAdjacencyForSPF 里“无延迟采样但隧道确已建立”的保活兜底。
// HandshakeDeadThreshold<=0(判死关闭)时返回 false:此时无法用阈值界定“活”,退回原有“需延迟采样”行为。
func edgeHandshakeAlive(aWGID, bWGID uint, idToPeer map[uint]*models.WireGuard, policy RoutingPolicy) bool {
	if policy.HandshakeDeadThreshold <= 0 {
		return false
	}
	age, ok := getHandshakeAgeBetween(aWGID, bWGID, idToPeer, policy)
	return ok && age <= policy.HandshakeDeadThreshold
}

// edgeHasObservedPeerWithoutSuccessfulHandshake 只在 runtime 已明确记录至少一侧 peer，
// 且双向所有匹配记录都从未成功握手时返回 true。完全缺少 runtime/peer 记录时保持兼容。
func edgeHasObservedPeerWithoutSuccessfulHandshake(aWGID, bWGID uint,
	idToPeer map[uint]*models.WireGuard, policy RoutingPolicy) bool {
	observationA := getOneWayPeerHandshakeObservation(aWGID, bWGID, idToPeer, policy)
	observationB := getOneWayPeerHandshakeObservation(bWGID, aWGID, idToPeer, policy)
	return (observationA.peerObserved || observationB.peerObserved) &&
		observationA.latestSuccessfulAt.IsZero() && observationB.latestSuccessfulAt.IsZero()
}

type oneWayPeerHandshakeObservation struct {
	peerObserved       bool
	latestSuccessfulAt time.Time
}

// getOneWayPeerHandshakeObservation 按具体 Peer 公钥匹配运行记录，避免同 Agent 多接口串用。
// 只有 sec>0 才表示成功握手；重复记录取最新时间，结果不依赖上报顺序。
func getOneWayPeerHandshakeObservation(fromWGID, toWGID uint,
	idToPeer map[uint]*models.WireGuard, policy RoutingPolicy) oneWayPeerHandshakeObservation {
	if policy.NetworkTopologyCache == nil {
		return oneWayPeerHandshakeObservation{}
	}
	toPeer := idToPeer[toWGID]
	if toPeer == nil {
		return oneWayPeerHandshakeObservation{}
	}
	publicKey, err := toPeer.DerivePublicKey()
	if err != nil {
		return oneWayPeerHandshakeObservation{}
	}
	// embedded 上报 UAPI 十六进制，kernel 上报标准 base64；沿用两种编码匹配。
	key, err := wgtypes.ParseKey(publicKey)
	if err != nil {
		return oneWayPeerHandshakeObservation{}
	}
	hexKey := hex.EncodeToString(key[:])
	runtimeInfo, ok := policy.NetworkTopologyCache.GetRuntimeInfo(fromWGID)
	if !ok || runtimeInfo == nil {
		return oneWayPeerHandshakeObservation{}
	}
	var observation oneWayPeerHandshakeObservation
	for _, peer := range runtimeInfo.GetPeers() {
		if peer == nil || (peer.GetPublicKey() != publicKey && peer.GetPublicKey() != hexKey) {
			continue
		}
		observation.peerObserved = true
		if peer.GetLastHandshakeTimeSec() == 0 {
			continue
		}
		candidate := time.Unix(
			int64(peer.GetLastHandshakeTimeSec()),
			int64(peer.GetLastHandshakeTimeNsec()),
		)
		if observation.latestSuccessfulAt.IsZero() || candidate.After(observation.latestSuccessfulAt) {
			observation.latestSuccessfulAt = candidate
		}
	}
	return observation
}

// getHandshakeAgeBetween 返回 a<->b 间 peer handshake 的“最大”年龄（只要任意一侧可观测到握手时间就生效）。
// 选择 max 的原因：如果任一方向握手过旧，都应抑制这对节点作为可靠转发 hop。
func getHandshakeAgeBetween(aWGID, bWGID uint, idToPeer map[uint]*models.WireGuard, policy RoutingPolicy) (time.Duration, bool) {
	ageA, okA := getOneWayHandshakeAge(aWGID, bWGID, idToPeer, policy)
	ageB, okB := getOneWayHandshakeAge(bWGID, aWGID, idToPeer, policy)
	if !okA && !okB {
		return 0, false
	}
	if !okA {
		return ageB, true
	}
	if !okB {
		return ageA, true
	}
	if ageA >= ageB {
		return ageA, true
	}
	return ageB, true
}

// getOneWayHandshakeAge 从 fromWGID 的 runtimeInfo 中查到 toWGID 对应 peer 的 last_handshake_time_sec/nsec，返回握手“距离现在”的时间差。
func getOneWayHandshakeAge(fromWGID, toWGID uint, idToPeer map[uint]*models.WireGuard, policy RoutingPolicy) (time.Duration, bool) {
	observation := getOneWayPeerHandshakeObservation(fromWGID, toWGID, idToPeer, policy)
	if observation.latestSuccessfulAt.IsZero() {
		return 0, false
	}
	age := time.Since(observation.latestSuccessfulAt)
	if age < 0 {
		age = 0
	}
	return age, true
}
