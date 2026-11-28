//go:build !windows
// +build !windows

package wg

import (
	"google.golang.org/protobuf/proto"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/pb"
)

// peer 预连接/常驻补齐逻辑
//
// 目标：在拓扑(adjs)变化时，确保本节点对“可直连/可连接”的 peer 已配置到 wg 设备，
// 但 AllowedIPs 为空（只保持连接，不承载路由），从而避免路由变化导致频繁 remove+add 造成断链。

func (w *wireGuard) onPeersChangedLocked(reason string) {
	if w == nil {
		return
	}
	if err := w.ensureConnectablePeersLocked(); err != nil {
		w.svcLogger.WithError(err).WithField("op", "onPeersChanged").Warnf("ensure connectable peers failed (%s)", reason)
	}
	// gVisor 数据面：AllowedIPs 变化后刷新 netstack 路由表（问题 7）。netlink 后端不需要。
	if w.useGvisorNet {
		if err := w.syncGvisorRoutesLocked(); err != nil {
			w.svcLogger.WithError(err).WithField("op", "onPeersChanged").Warnf("sync gvisor routes failed (%s)", reason)
		}
	}
}

func (w *wireGuard) cleanupPreconnectPeersLocked() {
	if w == nil {
		return
	}
	cleanupStalePreconnectIDs(w.ifce, w.preconnectPeers)
}

func (w *wireGuard) indexPeerDirectoryLocked(p *defs.WireGuardPeerConfig) {
	if p == nil || p.WireGuardPeerConfig == nil {
		return
	}
	// 1) peer.id
	if id := p.GetId(); id != 0 {
		w.peerDirectory[id] = proto.Clone(p.WireGuardPeerConfig).(*pb.WireGuardPeerConfig)
	}
	// 2) endpoint.wireguard_id（部分场景 peer.id 可能未填，但 endpoint 带 wireguard_id）
	if p.GetEndpoint() != nil {
		if id := p.GetEndpoint().GetWireguardId(); id != 0 {
			w.peerDirectory[id] = proto.Clone(p.WireGuardPeerConfig).(*pb.WireGuardPeerConfig)
		}
	}
}

func (w *wireGuard) deletePeerDirectoryLocked(p *defs.WireGuardPeerConfig) {
	if p == nil {
		return
	}
	if id := p.GetId(); id != 0 {
		delete(w.peerDirectory, id)
	}
	if p.GetEndpoint() != nil {
		if id := p.GetEndpoint().GetWireguardId(); id != 0 {
			delete(w.peerDirectory, id)
		}
	}
}

// ensureConnectablePeersLocked 保证本节点在 wg 设备里已配置所有“当前可直连/可连接”的 peer，
// 但这些补齐 peer 的 AllowedIPs 为空（只保持连接，不承载路由）。
//
// 约束：必须在持有 w.Lock() 的情况下调用。
func (w *wireGuard) ensureConnectablePeersLocked() error {
	if w == nil || w.ifce == nil || w.wgDevice == nil {
		return nil
	}
	return w.ensureConnectablePeersWithApplyLocked(w.wgDevice.IpcSet)
}

// ensureConnectablePeersWithApplyLocked stages the complete peer target set,
// applies the device delta, then commits the in-memory preconnect state. The
// caller must hold w.Lock(). The apply seam keeps the transaction ordering
// directly testable without constructing a wireguard-go device.
func (w *wireGuard) ensureConnectablePeersWithApplyLocked(apply func(string) error) error {
	if w == nil || w.ifce == nil {
		return nil
	}
	localID := w.ifce.GetId()
	if localID == 0 {
		return nil
	}
	adjs := w.ifce.GetAdjs()
	if adjs == nil {
		return nil
	}
	localLinks, ok := adjs[localID]
	if !ok || localLinks == nil || len(localLinks.GetLinks()) == 0 {
		return nil
	}

	// 当前可直连/可连接的 peer id 集合（来自 adj）
	connectable := make(map[uint32]struct{}, len(localLinks.GetLinks()))
	for _, l := range localLinks.GetLinks() {
		if l == nil {
			continue
		}
		toID := l.GetToWireguardId()
		if toID == 0 || toID == localID {
			continue
		}
		connectable[toID] = struct{}{}
	}

	log := w.svcLogger.WithField("op", "ensureConnectablePeers")
	log.Debugf("ensure connectable peers: local=%d connectable=%d peers=%d preconnect=%d directory=%d",
		localID, len(connectable), len(w.ifce.Peers), len(w.preconnectPeers), len(w.peerDirectory))

	// 当前已配置的 peer：用 peer.id 与 endpoint.wireguard_id 双索引，避免 peer.id 缺失导致重复补齐
	exists := make(map[uint32]struct{}, len(w.ifce.Peers))
	for _, p := range w.ifce.GetParsedPeers() {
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

	uapiBuilder := NewUAPIBuilder()
	added := 0
	removed := 0
	skippedNoBase := 0
	skippedAlready := 0

	// 先清理：相比上次，本次拓扑中已“完全不可直连”的 peer，需要彻底从设备移除
	// 仅清理“AllowedIPs 为空”的 peer（也就是不承载路由、只为保持连接而存在的 peer）
	finalPeers := make([]*pb.WireGuardPeerConfig, 0, len(w.ifce.Peers))
	nextPreconnectPeers := make(map[uint32]struct{}, len(w.preconnectPeers))
	for id := range w.preconnectPeers {
		nextPreconnectPeers[id] = struct{}{}
	}
	for _, raw := range w.ifce.GetParsedPeers() {
		if raw == nil || raw.WireGuardPeerConfig == nil {
			continue
		}
		// 仅对 AllowedIPs 为空的 peer 做自动清理
		if len(raw.GetAllowedIps()) != 0 {
			finalPeers = append(finalPeers, raw.WireGuardPeerConfig)
			continue
		}

		var peerID uint32
		if raw.GetId() != 0 {
			peerID = raw.GetId()
		} else if raw.GetEndpoint() != nil && raw.GetEndpoint().GetWireguardId() != 0 {
			peerID = raw.GetEndpoint().GetWireguardId()
		}

		// 无法识别 peer id：保守起见不清理
		if peerID == 0 {
			finalPeers = append(finalPeers, raw.WireGuardPeerConfig)
			continue
		}

		// 当前拓扑不可直连：彻底移除
		if _, ok := connectable[peerID]; !ok {
			log.Debugf("preconnect remove: peerID=%d pk=%s (reason=not_connectable)", peerID, truncate(raw.GetPublicKey(), 10))
			uapiBuilder.RemovePeerByKey(raw.GetParsedPublicKey())
			delete(nextPreconnectPeers, peerID)
			delete(exists, peerID)
			removed++
			continue
		}

		finalPeers = append(finalPeers, raw.WireGuardPeerConfig)
	}

	for _, l := range localLinks.GetLinks() {
		if l == nil {
			continue
		}
		toID := l.GetToWireguardId()
		if toID == 0 || toID == localID {
			continue
		}
		if _, ok := exists[toID]; ok {
			skippedAlready++
			continue
		}

		base, ok := w.peerDirectory[toID]
		if !ok || base == nil || base.GetPublicKey() == "" {
			skippedNoBase++
			continue
		}
		cloned := &defs.WireGuardPeerConfig{WireGuardPeerConfig: proto.Clone(base).(*pb.WireGuardPeerConfig)}
		cloned.AllowedIps = nil
		if l.GetToEndpoint() != nil {
			cloned.Endpoint = l.GetToEndpoint()
		}
		if _, err := parseAndValidatePeerConfig(cloned); err != nil {
			continue
		}

		log.Debugf("preconnect add: peerID=%d pk=%s endpoint=%s",
			toID, truncate(cloned.GetPublicKey(), 10), endpointForLog(cloned.GetEndpoint()))
		uapiBuilder.AddPeerConfig(cloned)
		finalPeers = append(finalPeers, cloned.WireGuardPeerConfig)
		exists[toID] = struct{}{}
		nextPreconnectPeers[toID] = struct{}{}
		added++
	}

	if added == 0 && removed == 0 {
		log.Debugf("ensure result: no-op (skippedAlready=%d skippedNoBase=%d)", skippedAlready, skippedNoBase)
		return nil
	}
	log.Debugf("ensure result: add=%d remove=%d skippedAlready=%d skippedNoBase=%d", added, removed, skippedAlready, skippedNoBase)
	if err := w.applyPeersWithWSTargets(wrapWireGuardPeerConfigs(finalPeers), func() error {
		return apply(uapiBuilder.Build())
	}); err != nil {
		log.WithError(err).Debugf("ensure IpcSet failed (add=%d remove=%d)", added, removed)
		return err
	}
	w.ifce.Peers = finalPeers
	w.preconnectPeers = nextPreconnectPeers
	return nil
}

// mergeConnectablePeersFromAdj、clonePeerConfig、endpointForLog 已挪到 peers_diff.go
// （无 build tag）：kernel 后端的 PatchPeers（wireguard_kernel.go，无 tag）也要引用
// mergeConnectablePeersFromAdj，若继续留在本文件（!windows tag）会导致 GOOS=windows
// 下引用处 undefined（vet 报错的存量表现见 peers_diff_test.go）。
