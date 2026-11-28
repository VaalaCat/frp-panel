package wg

import (
	"fmt"

	"google.golang.org/protobuf/proto"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/pb"
)

// diffPeersByPublicKey 按 PublicKey 做稳定匹配，把 oldPeers -> newPeers 的变化归类为
// add/update/remove。抽自 embedded PatchPeers(wireguard.go)：不要直接对 Equal() 做
// diff——Equal() 包含 AllowedIPs/Endpoint 等字段，任何路由变化都会被当作 remove+add，
// 叠加“先删后加”的执行顺序会导致短时断链/路由黑洞。embedded 与 kernel 后端共用同一份
// 归类逻辑，放无 build tag 文件，两侧平台都可见。
func diffPeersByPublicKey(oldPeers, newPeers []*defs.WireGuardPeerConfig) (add, update, remove []*defs.WireGuardPeerConfig) {
	oldByPK := make(map[string]*defs.WireGuardPeerConfig, len(oldPeers))
	for _, p := range oldPeers {
		if p == nil || p.GetPublicKey() == "" {
			continue
		}
		oldByPK[p.GetPublicKey()] = p
	}

	newByPK := make(map[string]*defs.WireGuardPeerConfig, len(newPeers))
	for _, p := range newPeers {
		if p == nil || p.GetPublicKey() == "" {
			continue
		}
		newByPK[p.GetPublicKey()] = p
	}

	add = make([]*defs.WireGuardPeerConfig, 0, 8)
	update = make([]*defs.WireGuardPeerConfig, 0, 8)
	remove = make([]*defs.WireGuardPeerConfig, 0, 8)

	for pk, np := range newByPK {
		op, ok := oldByPK[pk]
		if !ok { // new peer
			add = append(add, np)
			continue
		}
		if !op.Equal(np) { // update peer
			update = append(update, np)
		}
	}
	for pk, op := range oldByPK {
		if _, ok := newByPK[pk]; !ok { // remove peer
			remove = append(remove, op)
		}
	}

	return add, update, remove
}

// mergeConnectablePeersFromAdj 将本节点 adj 图中可直连的 peer 合并进目标 peers。
//
// - **只在目标 peers 中缺失时才补齐**（按 PublicKey 去重），避免覆盖由路由规划器计算出的 AllowedIPs。
// - **补齐的 peer AllowedIPs 置空**，确保不会引入额外路由。
// - 如链路显式携带 to_endpoint，则优先用它覆盖 peer.endpoint（用于快速恢复直连）。
//
// knownPeers 用于在目标 peers 缺失时提供“可用的 peer 基础信息”（公钥/预共享密钥/端点等），通常传 oldPeers。
//
// 纯逻辑函数，不依赖 embedded 的 *wireGuard（tagged !windows），放无 build tag 文件供
// kernel 后端（wireguard_kernel.go，无 tag）与 embedded 共用（发现 2：曾经只在 !windows
// 文件里，导致 GOOS=windows vet 下 kernel PatchPeers 引用处报 undefined）。
func mergeConnectablePeersFromAdj(ifce *defs.WireGuardConfig, desiredPeers []*defs.WireGuardPeerConfig, knownPeers []*defs.WireGuardPeerConfig) []*defs.WireGuardPeerConfig {
	if ifce == nil {
		return desiredPeers
	}
	localID := ifce.GetId()
	if localID == 0 {
		return desiredPeers
	}
	adjs := ifce.GetAdjs()
	if adjs == nil {
		return desiredPeers
	}
	localLinks, ok := adjs[localID]
	if !ok || localLinks == nil || len(localLinks.GetLinks()) == 0 {
		return desiredPeers
	}

	desiredByPK := make(map[string]*defs.WireGuardPeerConfig, len(desiredPeers))
	for _, p := range desiredPeers {
		if p == nil || p.GetPublicKey() == "" {
			continue
		}
		desiredByPK[p.GetPublicKey()] = p
	}

	// build id -> peer 基础信息索引（优先 desired，其次 known）
	idToPeer := make(map[uint32]*defs.WireGuardPeerConfig, len(desiredPeers)+len(knownPeers))
	putPeerIDs := func(p *defs.WireGuardPeerConfig) {
		if p == nil {
			return
		}
		// 1) peer.id
		if id := p.GetId(); id != 0 {
			if _, exists := idToPeer[id]; !exists {
				idToPeer[id] = p
			}
		}
		// 2) endpoint.wireguard_id（有些下发场景可能不填 peer.id，但 endpoint 里带 wireguard_id）
		if p.GetEndpoint() != nil {
			if id := p.GetEndpoint().GetWireguardId(); id != 0 {
				if _, exists := idToPeer[id]; !exists {
					idToPeer[id] = p
				}
			}
		}
	}
	for _, p := range desiredPeers {
		putPeerIDs(p)
	}
	for _, p := range knownPeers {
		putPeerIDs(p)
	}

	// 仅补齐：adj 中的直连节点（to_wireguard_id）
	for _, l := range localLinks.GetLinks() {
		if l == nil {
			continue
		}
		toID := l.GetToWireguardId()
		if toID == 0 || toID == localID {
			continue
		}

		base, ok := idToPeer[toID]
		if !ok || base == nil || base.GetPublicKey() == "" {
			continue
		}
		if _, exists := desiredByPK[base.GetPublicKey()]; exists {
			// 已在目标列表中（通常含有路由规划器计算出的 AllowedIPs），不覆盖。
			continue
		}

		// 复制一份（避免直接改 oldPeers / knownPeers 的底层 pb 指针）
		cloned := clonePeerConfig(base)
		// 不分配路由：AllowedIPs 置空
		cloned.AllowedIps = nil
		// 显式链路 endpoint 优先
		if l.GetToEndpoint() != nil {
			cloned.Endpoint = l.GetToEndpoint()
		}
		// 确保 keepalive/AllowedIPs 格式一致（复用现有校验逻辑）
		if _, err := parseAndValidatePeerConfig(cloned); err != nil {
			continue
		}

		desiredPeers = append(desiredPeers, cloned)
		desiredByPK[cloned.GetPublicKey()] = cloned
	}

	return desiredPeers
}

func clonePeerConfig(p *defs.WireGuardPeerConfig) *defs.WireGuardPeerConfig {
	if p == nil || p.WireGuardPeerConfig == nil {
		return &defs.WireGuardPeerConfig{}
	}

	// 使用 proto.Clone 避免直接拷贝 protoimpl.MessageState（内部含 mutex，会触发拷贝锁值的告警）
	cp, _ := proto.Clone(p.WireGuardPeerConfig).(*pb.WireGuardPeerConfig)
	if cp == nil {
		return &defs.WireGuardPeerConfig{}
	}
	return &defs.WireGuardPeerConfig{WireGuardPeerConfig: cp}
}

func endpointForLog(ep *pb.Endpoint) string {
	if ep == nil {
		return ""
	}
	if ep.GetUri() != "" {
		return ep.GetUri()
	}
	if ep.GetHost() != "" || ep.GetPort() != 0 {
		return fmt.Sprintf("%s:%d", ep.GetHost(), ep.GetPort())
	}
	return ""
}

// cleanupStalePreconnectIDs 从 preconnectPeers 集合里删除已不在 ifce 当前 peers 列表中的
// id，避免其无限增长。用 peer.id 与 endpoint.wireguard_id 双索引判断“是否仍存在”，
// 与 ensureConnectablePeersLocked/indexPeerDirectoryLocked 的索引口径一致。
// embedded(cleanupPreconnectPeersLocked)与 kernel(RemovePeer/PatchPeers)共用。
func cleanupStalePreconnectIDs(ifce *defs.WireGuardConfig, preconnectPeers map[uint32]struct{}) {
	if ifce == nil || len(preconnectPeers) == 0 {
		return
	}
	exists := make(map[uint32]struct{}, len(ifce.GetPeers()))
	for _, p := range ifce.GetParsedPeers() {
		if p == nil {
			continue
		}
		if id := p.GetId(); id != 0 {
			exists[id] = struct{}{}
		}
		if p.GetEndpoint() != nil {
			if id := p.GetEndpoint().GetWireguardId(); id != 0 {
				exists[id] = struct{}{}
			}
		}
	}
	for id := range preconnectPeers {
		if _, ok := exists[id]; !ok {
			delete(preconnectPeers, id)
		}
	}
}
