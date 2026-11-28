//go:build !windows
// +build !windows

package wg

import (
	"errors"
	"fmt"

	"github.com/samber/lo"
	"github.com/sirupsen/logrus"
	"github.com/vishvananda/netlink"
	"google.golang.org/protobuf/proto"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/wg/multibind"
	"github.com/VaalaCat/frp-panel/services/wg/transport/ws"
)

func NewWireGuard(ctx *app.Context, ifce defs.WireGuardConfig, logger *logrus.Entry) (app.WireGuard, error) {
	if logger == nil {
		defaultLog := logrus.New()
		logger = logrus.NewEntry(defaultLog)
	}
	cfg := ifce

	if err := InitAndValidateWGConfig(&cfg, logger); err != nil {
		return nil, errors.Join(errors.New("init and validate wg config error"), err)
	}

	svcCtx, cancel := ctx.CopyWithCancel()

	useGvisorNet := ctx.GetApp().GetConfig().App.UseGvisorNet
	if !useGvisorNet {
		useGvisorNet = cfg.GetUseGvisorNet()
	}

	fwManager := newFirewallManager(logger.WithField("component", "iptables"))

	w := &wireGuard{
		ifce:            &cfg,
		parentCtx:       ctx,
		ctx:             svcCtx,
		cancel:          cancel,
		svcLogger:       logger,
		useGvisorNet:    useGvisorNet,
		fwManager:       fwManager,
		peerDirectory:   make(map[uint32]*pb.WireGuardPeerConfig, 64),
		preconnectPeers: make(map[uint32]struct{}, 64),
	}
	w.pingProber = newPingProber(w.snapshotIfceConfig, logger)
	w.pingProber.useGvisorNet = useGvisorNet

	return w, nil
}

// resetRunCtxLocked 从 parentCtx 重建运行期 ctx/cancel。RestartService 复用同一对象时，
// 上一轮 Stop 已 cancel 了 w.ctx，若不重建，重启后 WS serverLoop 会立刻收到 done 而退出
// （问题 1b）；pingProber 不再持有 done 字段（问题 N1），改由 Start 在 go w.pingProber.run(...)
// 时把这里重建出的 w.ctx.Done() 当参数传入，天然只绑定发起这次调用的这一代。持有 w.Lock()
// 时调用。
func (w *wireGuard) resetRunCtxLocked() {
	// T3：先 cancel 旧 ctx 再重建。首次 Start 时 w.cancel 是 NewWireGuard 里 CopyWithCancel
	// 派生出的那个 child ctx 的 cancel，不先释放会一直挂在 parentCtx 的 children 上直到
	// parentCtx 本身结束；重启时旧 ctx 已经被 Stop 的 w.cancel() cancel 过，这里是幂等 no-op。
	if w.cancel != nil {
		w.cancel()
	}
	w.ctx, w.cancel = w.parentCtx.CopyWithCancel()
}

// Start implements WireGuard.
func (w *wireGuard) Start() error {
	w.Lock()
	defer w.Unlock()

	log := w.svcLogger.WithField("op", "Start")

	if w.running {
		log.Warnf("wireguard is already running, skip start, ifce: %s", w.ifce.GetInterfaceName())
		return nil
	}

	// 重建运行 ctx：重启（Stop→Start 同一对象）时旧 ctx 已被 cancel，
	// initTransports/pingProber 都依赖它，必须先重建（问题 1b）。
	w.resetRunCtxLocked()

	// 问题 6b：Start 中途失败时 w.running 从未置 true，Stop 会因 `if !w.running return nil`
	// 直接短路、不清理已建立的 partial 状态（wgDevice/network/wsHTTPServer 泄漏），残留对象
	// 还会被下一轮 pull 的 GetService 命中并打到 PatchPeers。用 defer 在失败路径自愈回滚。
	started := false
	defer func() {
		if !started {
			w.svcLogger.WithField("op", "Start").Warn("start failed, rolling back partial state")
			w.cleanupPartialStartLocked()
		}
	}()

	if err := w.initTransports(); err != nil {
		return errors.Join(fmt.Errorf("init transports failed"), err)
	}

	if err := w.initWGDevice(); err != nil {
		return errors.Join(fmt.Errorf("init WG device failed"), err)
	}

	if err := w.applyPeerConfig(); err != nil {
		return errors.Join(fmt.Errorf("apply peer config failed"), err)
	}

	// 在应用配置后再启动设备
	if err := w.wgDevice.Up(); err != nil {
		return errors.Join(fmt.Errorf("wgDevice.Up '%s'", w.ifce.GetInterfaceName()), err)
	}

	if !w.useGvisorNet {
		if err := w.initNetwork(); err != nil {
			return errors.Join(errors.New("init network failed"), err)
		}
		w.relayCap = enableAndDetectRelayCapability(defaultProcRoot, w.ifce.GetInterfaceName())
		if !w.relayCap.IPv4Capable {
			log.Warnf("node cannot relay: %s", w.relayCap.Reason)
		}
	}

	// 在 WireGuard 设备启动后配置 gvisor
	if w.useGvisorNet {
		if err := w.initGvisorNetwork(); err != nil {
			return errors.Join(errors.New("init gvisor network failed"), err)
		}
		w.relayCap = RelayCapability{IPv4Capable: true, IPv6Capable: true}
	}

	if err := w.applyFirewallRulesLocked(); err != nil {
		return errors.Join(errors.New("apply firewall rules failed"), err)
	}

	log.Infof("Started service done for iface '%s'", w.ifce.GetInterfaceName())
	w.running = true
	started = true

	go w.pingProber.run(w.ctx.Done(), ReportInterval)

	return nil
}

// Stop implements WireGuard.
func (w *wireGuard) Stop() error {
	w.Lock()
	defer w.Unlock()

	log := w.svcLogger.WithField("op", "Stop")
	if !w.running {
		log.Info("Service already down.")
		return nil
	}

	log.Info("Stopping service...")

	if err := w.cleanupFirewallRulesLocked(); err != nil {
		log.WithError(err).Warn("cleanup firewall rules failed")
	}

	w.cleanupWGDevice()
	w.cleanupNetwork()
	w.cancel()

	if w.wsHTTPServer != nil {
		if err := w.wsHTTPServer.Close(); err != nil {
			log.WithError(err).Warn("close ws http server failed")
		}
		w.wsHTTPServer = nil
	}
	if w.wsBind != nil {
		_ = w.wsBind.Close()
		w.wsBind = nil
		w.multiBind = nil
	}

	w.running = false
	log.Info("Service stopped.")
	return nil
}

// cleanupPartialStartLocked 回滚一次失败的 Start 已建立的 partial 状态，使对象回到可安全
// Stop / 可重新 Start 的干净态（问题 6b：避免半初始化残留被后续 pull 命中）。持锁调用。
func (w *wireGuard) cleanupPartialStartLocked() {
	// 镜像 Stop 的清理：Start 恰在 applyFirewallRulesLocked 半途失败时会残留 iptables 规则；
	// 对更早步骤失败（尚未 apply）则是幂等 no-op（cleanupFirewallRulesLocked 内部按 iface 名清理，
	// gvisor/无 fwManager 时直接返回）。
	if err := w.cleanupFirewallRulesLocked(); err != nil {
		w.svcLogger.WithField("op", "cleanupPartialStart").WithError(err).Warn("cleanup firewall rules failed")
	}
	if w.wsHTTPServer != nil {
		_ = w.wsHTTPServer.Close()
		w.wsHTTPServer = nil
	}
	if w.wsBind != nil {
		_ = w.wsBind.Close()
		w.wsBind = nil
		w.multiBind = nil
	}
	if w.wgDevice != nil {
		w.cleanupWGDevice()
	}
	w.cleanupNetwork()
	if w.cancel != nil {
		w.cancel()
	}
}

// AddPeer implements WireGuard.
func (w *wireGuard) AddPeer(peer *defs.WireGuardPeerConfig) error {
	log := w.svcLogger.WithField("op", "AddPeer")

	peerCfg, err := parseAndValidatePeerConfig(peer)
	if err != nil {
		return errors.Join(errors.New("parse and validate peer config"), err)
	}

	w.Lock()
	defer w.Unlock()

	desiredPBPeers := append(append([]*pb.WireGuardPeerConfig(nil), w.ifce.Peers...), peer.WireGuardPeerConfig)
	desiredPeers := wrapWireGuardPeerConfigs(desiredPBPeers)

	if err = w.applyPeersWithWSTargets(desiredPeers, func() error {
		uapiBuilder := NewUAPIBuilder().AddPeerConfig(peerCfg)
		log.Debugf("uapiBuilder: %s", uapiBuilder.Build())
		return w.wgDevice.IpcSet(uapiBuilder.Build())
	}); err != nil {
		return errors.Join(errors.New("add peer IpcSet error"), err)
	}
	w.ifce.Peers = desiredPBPeers
	w.indexPeerDirectoryLocked(peerCfg)

	// 补齐本节点可连接的常驻 peer（若目录里有基础信息）
	w.onPeersChangedLocked("after AddPeer")

	return nil
}

// GenWGConfig implements WireGuard.
func (w *wireGuard) GenWGConfig() (string, error) {
	panic("unimplemented")
}

// GetIfceConfig 在读锁内复制接口配置，返回独立快照，供 Agent 诊断等调用方安全读取。
func (w *wireGuard) GetIfceConfig() (*defs.WireGuardConfig, error) {
	return w.snapshotIfceConfig()
}

// GetBaseIfceConfig implements WireGuard.
func (w *wireGuard) GetBaseIfceConfig() *defs.WireGuardConfig {
	return w.ifce
}

// snapshotIfceConfig 在读锁下 proto.Clone 出一份独立的接口配置快照,是 GetIfceConfig 的实现
// 主体,pingProber 等长期持有配置反复读取的消费者也直接调用它。
func (w *wireGuard) snapshotIfceConfig() (*defs.WireGuardConfig, error) {
	w.RLock()
	defer w.RUnlock()
	if w.ifce == nil || w.ifce.WireGuardConfig == nil {
		return nil, errors.New("interface config not initialized")
	}
	return &defs.WireGuardConfig{WireGuardConfig: proto.Clone(w.ifce.WireGuardConfig).(*pb.WireGuardConfig)}, nil
}

// GetPeer implements WireGuard.
func (w *wireGuard) GetPeer(peerNameOrPk string) (*defs.WireGuardPeerConfig, error) {
	w.RLock()
	defer w.RUnlock()

	for _, p := range w.ifce.Peers {
		if p.AgentId == peerNameOrPk || p.PublicKey == peerNameOrPk {
			return &defs.WireGuardPeerConfig{WireGuardPeerConfig: p}, nil
		}
	}
	return nil, errors.New("peer not found")
}

// ListPeers implements WireGuard.
func (w *wireGuard) ListPeers() ([]*defs.WireGuardPeerConfig, error) {
	w.RLock()
	defer w.RUnlock()

	return w.ifce.GetParsedPeers(), nil
}

// RemovePeer implements WireGuard.
func (w *wireGuard) RemovePeer(peerNameOrPk string) error {
	log := w.svcLogger.WithField("op", "RemovePeer")

	w.Lock()
	defer w.Unlock()

	// 语义：真正移除 peer（下发 remove=true），并从本地配置中删除。
	// 如需要“只移除路由但保持连接”，请使用 PatchPeers/UpdatePeer 下发 AllowedIPs=nil 的更新策略。

	var removedPeerPB *pb.WireGuardPeerConfig
	newPeers := make([]*pb.WireGuardPeerConfig, 0, len(w.ifce.Peers))
	for _, p := range w.ifce.Peers {
		if p.AgentId == peerNameOrPk || p.PublicKey == peerNameOrPk {
			removedPeerPB = p
			continue
		}
		newPeers = append(newPeers, p)
	}

	if removedPeerPB == nil {
		return errors.New("peer not found")
	}

	removedPeer := &defs.WireGuardPeerConfig{WireGuardPeerConfig: removedPeerPB}
	log.Debugf("remove peer completely: key=%s pk=%s", truncate(peerNameOrPk, 10), truncate(removedPeer.GetPublicKey(), 10))

	if err := w.applyPeersWithWSTargets(wrapWireGuardPeerConfigs(newPeers), func() error {
		uapiBuilder := NewUAPIBuilder().RemovePeerByKey(removedPeer.GetParsedPublicKey())
		log.Debugf("uapiBuilder: %s", uapiBuilder.Build())
		return w.wgDevice.IpcSet(uapiBuilder.Build())
	}); err != nil {
		return errors.Join(errors.New("remove peer IpcSet error"), err)
	}

	// IpcSet 成功后再更新本地缓存，避免不一致
	w.ifce.Peers = newPeers
	w.deletePeerDirectoryLocked(removedPeer)
	if id := removedPeer.GetId(); id != 0 {
		delete(w.preconnectPeers, id)
	}
	if removedPeer.GetEndpoint() != nil {
		if id := removedPeer.GetEndpoint().GetWireguardId(); id != 0 {
			delete(w.preconnectPeers, id)
		}
	}
	w.cleanupPreconnectPeersLocked()

	// 移除后也补齐其他可连接 peer（若目录里有基础信息）
	w.onPeersChangedLocked("after RemovePeer")

	return nil
}

// UpdatePeer implements WireGuard.
func (w *wireGuard) UpdatePeer(peer *defs.WireGuardPeerConfig) error {
	log := w.svcLogger.WithField("op", "UpdatePeer")

	peerCfg, err := parseAndValidatePeerConfig(peer)
	if err != nil {
		return errors.Join(errors.New("parse and validate peer config"), err)
	}

	w.Lock()
	defer w.Unlock()

	newPeers := []*pb.WireGuardPeerConfig{}
	var oldPeer *defs.WireGuardPeerConfig
	for _, p := range w.ifce.Peers {
		if p.PublicKey != peer.PublicKey {
			newPeers = append(newPeers, p)
			continue
		}
		oldPeer = &defs.WireGuardPeerConfig{WireGuardPeerConfig: p}
		newPeers = append(newPeers, peer.WireGuardPeerConfig)
	}

	if err := w.applyPeersWithWSTargets(wrapWireGuardPeerConfigs(newPeers), func() error {
		uapiBuilder := NewUAPIBuilder()
		appendPeerUpdate(uapiBuilder, oldPeer, peerCfg)
		log.Debugf("uapiBuilder: %s", uapiBuilder.Build())
		return w.wgDevice.IpcSet(uapiBuilder.Build())
	}); err != nil {
		return errors.Join(errors.New("update peer IpcSet error"), err)
	}
	w.ifce.Peers = newPeers
	w.indexPeerDirectoryLocked(peerCfg)

	// 更新后补齐常驻 peer（若目录里有基础信息）
	w.onPeersChangedLocked("after UpdatePeer")

	return nil
}

func (w *wireGuard) PatchPeers(newPeers []*defs.WireGuardPeerConfig) (*app.WireGuardDiffPeersResponse, error) {
	log := w.svcLogger.WithField("op", "PatchPeers")

	// 问题 6b：Start 曾失败会残留 wgDevice == nil 的半初始化对象，若不在此提前拦截，
	// 后面的 w.wgDevice.IpcSet 会 nil-deref panic（叠加 gocron 无 recover 会崩进程）。
	w.RLock()
	dev := w.wgDevice
	w.RUnlock()
	if dev == nil {
		return nil, errors.New("wireguard device not initialized, cannot patch peers")
	}

	// 重要：不要使用 utils.Diff 直接对 Equal 做 diff。
	// Equal() 包含 AllowedIPs/Endpoint 等字段，任何路由变化都会被当作 remove+add，
	// 再叠加当前“先删后加”的执行顺序，会导致短时断链/路由黑洞。
	// 按 PublicKey 做稳定匹配，将变化归类为 add/update/remove

	// 发现 1 carry-forward（brief 授权一并修复的存量 race）：oldPeers 此前是对 w.ifce 的
	// 完全无锁读取，随后 mergeConnectablePeersFromAdj 同样无锁读 w.ifce（GetAdjs/GetId），
	// 与 UpdateAdjs 在 w.Lock() 内对 w.ifce.Adjs 的赋值构成 data race，和 kernel 侧同一个
	// 问题。用 snapshotIfceConfig（锁内 proto.Clone）拿一份独立快照，oldPeers 与喂给 merge
	// 的 ifce 都只读这份快照。
	snap, err := w.snapshotIfceConfig()
	if err != nil {
		return nil, err
	}
	oldPeers := snap.GetParsedPeers()
	typedNewPeers, err := parseAndValidatePeerConfigs(newPeers)
	if err != nil {
		return nil, err
	}

	// 优化：从 adj 中提取“本节点可直连/可连接”的 peer，确保它们常驻但不分配 AllowedIPs。
	// 这样后续路由变化只需要更新 AllowedIPs，不需要 remove+add 重新建立连接。
	beforeMerge := len(typedNewPeers)
	typedNewPeers = mergeConnectablePeersFromAdj(snap, typedNewPeers, oldPeers)
	if delta := len(typedNewPeers) - beforeMerge; delta > 0 {
		log.Debugf("merged connectable peers from adjs: +%d (desired=%d -> %d)", delta, beforeMerge, len(typedNewPeers))
	}

	// 更新 peerDirectory（把本次看到的 peer 基础信息都缓存起来，后续 adjs 变化可用于补齐常驻 peer）
	w.Lock()
	for _, p := range typedNewPeers {
		if p == nil {
			continue
		}
		w.indexPeerDirectoryLocked(p)
	}
	w.Unlock()

	addPeers, updatePeers, removePeers := diffPeersByPublicKey(oldPeers, typedNewPeers)
	oldPeersByPublicKey := make(map[string]*defs.WireGuardPeerConfig, len(oldPeers))
	for _, peer := range oldPeers {
		if peer != nil {
			oldPeersByPublicKey[peer.GetPublicKey()] = peer
		}
	}

	resp := &app.WireGuardDiffPeersResponse{
		AddPeers:    addPeers,
		RemovePeers: removePeers,
	}

	if len(addPeers) == 0 && len(updatePeers) == 0 && len(removePeers) == 0 {
		return resp, nil
	}

	w.Lock()
	defer w.Unlock()

	// T4b：上面 :380-385 的早期 nil 守卫只在一个短 RLock 里检查过一次就释放了锁，
	// 期间（snapshotIfceConfig/diff 计算等都不持锁）一次并发 Stop（现在每轮 pull 的孤儿
	// 回收都会触发）可以把 w.wgDevice 重新置 nil。这里在真正持锁调用 IpcSet 前再确认一次，
	// 否则会 nil-deref panic。
	if w.wgDevice == nil {
		return nil, errors.New("wireguard device not initialized, cannot patch peers")
	}

	if err := w.applyPeersWithWSTargets(typedNewPeers, func() error {
		uapiBuilder := NewUAPIBuilder()
		for _, p := range addPeers {
			uapiBuilder.AddPeerConfig(p)
		}
		for _, p := range updatePeers {
			appendPeerUpdate(uapiBuilder, oldPeersByPublicKey[p.GetPublicKey()], p)
		}
		for _, p := range removePeers {
			uapiBuilder.RemovePeerByKey(p.GetParsedPublicKey())
		}
		log.Debugf("uapiBuilder: %s", uapiBuilder.Build())
		return w.wgDevice.IpcSet(uapiBuilder.Build())
	}); err != nil {
		return nil, errors.Join(errors.New("patch peers IpcSet error"), err)
	}

	// IpcSet 成功后再更新本地缓存，避免不一致
	newPBPeers := make([]*pb.WireGuardPeerConfig, 0, len(typedNewPeers))
	for _, p := range typedNewPeers {
		if p == nil || p.WireGuardPeerConfig == nil {
			continue
		}
		newPBPeers = append(newPBPeers, p.WireGuardPeerConfig)
	}
	w.ifce.Peers = newPBPeers

	// 清理 preconnectPeers 中已不存在的 peer id，避免无限增长
	w.cleanupPreconnectPeersLocked()

	// PatchPeers 后再次补齐（主要覆盖：adjs 先于 peers 变化、且目录已有信息的场景）
	w.onPeersChangedLocked("after PatchPeers")

	return resp, nil
}

// appendPeerUpdate 在主动转被动或切换传输时重建 peer，清除旧端点与握手会话。
// wireguard-go 在更新中省略 endpoint 会保留旧值；残留的主动 UDP 发包会让对端漫游回 UDP。
// 已经被动的 peer 仅更新路由时保留运行时学到的端点。
func appendPeerUpdate(builder *UAPIBuilder, oldPeer, newPeer *defs.WireGuardPeerConfig) {
	var oldEndpoint *pb.Endpoint
	if oldPeer != nil {
		oldEndpoint = oldPeer.GetEndpoint()
	}
	newEndpoint := newPeer.GetEndpoint()
	oldUsesWS := oldEndpoint != nil && transportNameOf(oldEndpoint.GetType(), oldEndpoint.GetUri()) == defs.TransportWS
	newUsesWS := newEndpoint != nil && transportNameOf(newEndpoint.GetType(), newEndpoint.GetUri()) == defs.TransportWS
	if oldPeer != nil && ((oldEndpoint != nil && newEndpoint == nil) || oldUsesWS != newUsesWS) {
		builder.RemovePeerByKey(oldPeer.GetParsedPublicKey())
		builder.AddPeerConfig(newPeer)
		return
	}
	builder.UpdatePeerConfig(newPeer)
}

func wrapWireGuardPeerConfigs(peers []*pb.WireGuardPeerConfig) []*defs.WireGuardPeerConfig {
	typed := make([]*defs.WireGuardPeerConfig, 0, len(peers))
	for _, peer := range peers {
		typed = append(typed, &defs.WireGuardPeerConfig{WireGuardPeerConfig: peer})
	}
	return typed
}

func (w *wireGuard) GetWGRuntimeInfo() (*pb.WGDeviceRuntimeInfo, error) {
	// 问题 N3：镜像 PatchPeers 的 nil 守卫（:380-385）。Start 失败回滚（cleanupPartialStartLocked）
	// 会残留 wgDevice == nil 的对象，周期上报任务（rpc_report_wireguard_runtime_info.go）每轮都
	// 会调用到这里，不 guard 会 nil-deref panic，拖垮整个上报周期。
	w.RLock()
	dev := w.wgDevice
	w.RUnlock()
	if dev == nil {
		return nil, errors.New("wireguard device not initialized, cannot get runtime info")
	}

	runningInfo, err := dev.IpcGet()
	if err != nil {
		return nil, errors.Join(errors.New("get WG running info error"), err)
	}

	runtimeInfo, err := ParseWGRunningInfo(runningInfo)
	if err != nil {
		return nil, err
	}

	ifaceName := func() string { w.RLock(); defer w.RUnlock(); return w.ifce.GetInterfaceName() }()

	if w.useGvisorNet {
		runtimeInfo.InterfaceName = ifaceName
	} else {
		link, err := netlink.LinkByName(ifaceName)
		if err != nil {
			return nil, errors.Join(fmt.Errorf("get iface '%s' via netlink", ifaceName), err)
		}
		runtimeInfo.InterfaceName = link.Attrs().Name
	}

	fillRuntimeMapsFromDirectory(runtimeInfo, w.snapshotPeerDirectory(), w.snapshotParsedPeers(), w.pingProber)

	var wsStats *ws.Stats
	if w.wsBind != nil {
		s := w.wsBind.Stats()
		wsStats = &s
	}
	var mbStats map[string]multibind.TransportStats
	if w.multiBind != nil {
		mbStats = w.multiBind.StatsByTransport()
	}
	fillTransportRuntimeInfo(runtimeInfo, mbStats, wsStats, w.relayCap)

	return runtimeInfo, nil
}

// fillTransportRuntimeInfo 把 relay 能力与传输统计填进上报结构（spec §6.1）。
func fillTransportRuntimeInfo(info *pb.WGDeviceRuntimeInfo, mbStats map[string]multibind.TransportStats, wsStats *ws.Stats, relayCap RelayCapability) {
	info.RelayCapable = lo.ToPtr(relayCap.IPv4Capable)
	info.RelayIncapableReason = relayCap.Reason

	if len(mbStats) > 0 {
		info.TransportStats = make(map[string]*pb.TransportStats, len(mbStats))
		for name, st := range mbStats {
			info.TransportStats[name] = &pb.TransportStats{
				TxPackets: st.TxPackets, TxBytes: st.TxBytes, TxErrors: st.TxErrors,
				RxPackets: st.RxPackets, RxBytes: st.RxBytes,
			}
		}
	}
	if wsStats != nil {
		if info.TransportStats == nil {
			info.TransportStats = make(map[string]*pb.TransportStats, 1)
		}
		if info.TransportStats["ws"] == nil {
			info.TransportStats["ws"] = &pb.TransportStats{}
		}
		t := info.TransportStats["ws"]
		t.RxBlockedNanos = wsStats.RxBlockedNanos
		t.Reconnects = wsStats.Reconnects
		t.DialFailures = wsStats.DialFailures
		t.ActiveConns = wsStats.ActiveConns
		t.ActivePeerPools = wsStats.ActivePeerPools
		t.PriorityConns = wsStats.PriorityConns
		t.DataConns = wsStats.DataConns
		t.QueuedBytes = wsStats.QueuedBytes
		t.QueueDroppedPackets = wsStats.QueueDroppedPackets
		t.QueueDroppedBytes = wsStats.QueueDroppedBytes
		t.AuthFailures = wsStats.AuthFailures
		t.SessionReplacements = wsStats.SessionReplacements
		t.LaneReconnects = wsStats.LaneReconnects
	}

	for _, p := range info.GetPeers() {
		if p.GetEndpoint() == "" {
			continue
		}
		p.ActiveTransport = multibind.TransportNameForEndpoint(p.GetEndpoint())
	}
}

// snapshotParsedPeers 在读锁下拷贝 peers 解析结果，避免与 PatchPeers 竞争。
func (w *wireGuard) snapshotParsedPeers() []*defs.WireGuardPeerConfig {
	w.RLock()
	defer w.RUnlock()
	return w.ifce.GetParsedPeers()
}

// snapshotPeerDirectory 在读锁下浅拷贝 peerDirectory，避免调用方在锁外遍历时
// 与 indexPeerDirectoryLocked/deletePeerDirectoryLocked 的并发写产生 data race
// （map 的键值写入是原地修改，不像 w.ifce.Peers 那样整体替换切片引用，
// 因此必须拷贝一份新 map 而不能直接把 w.peerDirectory 传出去）。
func (w *wireGuard) snapshotPeerDirectory() map[uint32]*pb.WireGuardPeerConfig {
	w.RLock()
	defer w.RUnlock()
	cp := make(map[uint32]*pb.WireGuardPeerConfig, len(w.peerDirectory))
	for id, p := range w.peerDirectory {
		cp[id] = p
	}
	return cp
}

func (w *wireGuard) UpdateAdjs(adjs map[uint32]*pb.WireGuardLinks) error {
	w.Lock()
	defer w.Unlock()

	// 被动端的配置没有 endpoint，切换协议时必须清除运行时学到的旧地址。
	// 否则旧传输上的 keepalive 会让主动端漫游回旧协议。
	if w.wgDevice != nil {
		builder := NewUAPIBuilder()
		resetPeers := false
		for _, peer := range w.ifce.GetParsedPeers() {
			if peer.GetEndpoint() != nil {
				continue
			}
			oldTransport := incomingPeerTransport(w.ifce.Adjs, peer.GetId(), w.ifce.GetId())
			newTransport := incomingPeerTransport(adjs, peer.GetId(), w.ifce.GetId())
			if oldTransport != "" && newTransport != "" && oldTransport != newTransport {
				builder.RemovePeerByKey(peer.GetParsedPublicKey())
				builder.AddPeerConfig(peer)
				resetPeers = true
			}
		}
		if resetPeers {
			if err := w.wgDevice.IpcSet(builder.Build()); err != nil {
				return fmt.Errorf("reset passive peers after transport change: %w", err)
			}
		}
	}
	w.ifce.Adjs = adjs

	// adjs 变化后立刻补齐“可连接 peer 常驻”（只要 peerDirectory 中已有其基础信息）
	return w.ensureConnectablePeersLocked()
}

func (w *wireGuard) NeedRecreate(newCfg *defs.WireGuardConfig) bool {
	return configNeedsRecreate(w.ifce, newCfg)
}
