package wg

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/samber/lo"
	"github.com/sirupsen/logrus"
	"golang.zx2c4.com/wireguard/wgctrl"
	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"
	"google.golang.org/protobuf/proto"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
)

var _ app.WireGuard = (*kernelWireGuard)(nil)

// kernelPlatformOps 抽走 kernel 后端的平台差异:
// Linux = netlink 建链 + sysctl/iptables;Windows = wireguard.exe 隧道服务(Task 10);
// 其余平台 = 明确报错(spec §4.2:macOS 二期)。
type kernelPlatformOps interface {
	// createLink 创建 WG 链路并完成地址/MTU/up(Windows 由隧道服务按 conf 自行完成)
	createLink(ifce *defs.WireGuardConfig, log *logrus.Entry) error
	destroyLink(ifce *defs.WireGuardConfig, log *logrus.Entry)
	// postUp 链路就绪后的系统配置(转发/防火墙),返回中继能力
	postUp(ifce *defs.WireGuardConfig, log *logrus.Entry) (RelayCapability, error)
	preDown(ifce *defs.WireGuardConfig, log *logrus.Entry)
}

// kernelWireGuard 用 wgctrl 驱动原生 WireGuard(Linux 内核模块 / Windows WireGuardNT)。
// 与 embedded 的关键差异:无 multibind/WS 传输、无 gVisor 分支(spec §4.2)。
type kernelWireGuard struct {
	sync.RWMutex
	*pingProber

	ifce            *defs.WireGuardConfig
	peerDirectory   map[uint32]*pb.WireGuardPeerConfig
	preconnectPeers map[uint32]struct{}

	wgClient *wgctrl.Client
	ops      kernelPlatformOps
	relayCap RelayCapability
	running  bool

	svcLogger *logrus.Entry
	parentCtx *app.Context
	ctx       *app.Context
	cancel    context.CancelFunc
}

func NewKernelWireGuard(parent *app.Context, ifce defs.WireGuardConfig, logger *logrus.Entry) (app.WireGuard, error) {
	if err := validateKernelWGConfig(&ifce, logger); err != nil {
		return nil, errors.Join(errors.New("init and validate kernel wg config error"), err)
	}

	ops, err := newKernelPlatformOps()
	if err != nil {
		return nil, err
	}
	ctx, cancel := parent.CopyWithCancel() // 与 NewWireGuard(wireguard.go) 的 ctx 派生写法一致
	k := &kernelWireGuard{
		ifce:            &ifce,
		peerDirectory:   map[uint32]*pb.WireGuardPeerConfig{},
		preconnectPeers: map[uint32]struct{}{},
		ops:             ops,
		svcLogger:       logger.WithField("backend", defs.WGBackendKernel),
		parentCtx:       parent,
		ctx:             ctx,
		cancel:          cancel,
	}
	k.pingProber = newPingProber(k.snapshotIfceConfig, k.svcLogger)
	return k, nil
}

// resetRunCtxLocked 从 parentCtx 重建运行期 ctx/cancel，镜像 embedded 后端的同名方法
// （wireguard.go）。问题 N2：kernel 没有 WS 传输，ctx 只喂给 pingProber，但此前 Start 从不
// 重建它——RestartService 复用同一对象时（Stop→Start），Stop 已 cancel 掉的旧 ctx 会被下一次
// Start 直接拿来起新一代 pingProber.run，其 done 第一次 select 就命中，探测永久停摆。持有
// k.Lock() 时调用。
func (k *kernelWireGuard) resetRunCtxLocked() {
	if k.cancel != nil {
		k.cancel()
	}
	k.ctx, k.cancel = k.parentCtx.CopyWithCancel()
}

func (k *kernelWireGuard) Start() error {
	k.Lock()
	defer k.Unlock()
	log := k.svcLogger.WithField("op", "Start")
	if k.running {
		log.Info("service already running")
		return nil
	}

	// 问题 N2：重建运行 ctx，必须在起 pingProber 之前完成（见 resetRunCtxLocked 注释）。
	k.resetRunCtxLocked()

	if err := k.ops.createLink(k.ifce, log); err != nil {
		// createLink 可能在 LinkAdd 成功后的地址/MTU/up 配置阶段失败(链路已建),
		// 与下面 wgctrl.New 失败分支对称,统一交给 destroyLink 回滚;destroyLink
		// 对不存在的链路是安全的空操作(先 LinkByName 探测再删)。
		k.ops.destroyLink(k.ifce, log)
		return errors.Join(errors.New("create kernel wireguard link"), err)
	}
	c, err := wgctrl.New()
	if err != nil {
		k.ops.destroyLink(k.ifce, log)
		return errors.Join(errors.New("open wgctrl client"), err)
	}
	k.wgClient = c

	cfg, err := k.buildFullDeviceConfigLocked()
	if err != nil {
		k.teardownLocked(log)
		return err
	}
	if err := k.configureDeviceWithRetry(cfg, log); err != nil {
		k.teardownLocked(log)
		return errors.Join(errors.New("configure kernel wireguard device"), err)
	}

	relayCap, err := k.ops.postUp(k.ifce, log)
	if err != nil {
		log.WithError(err).Warn("post-up system configuration failed")
	}
	k.relayCap = relayCap

	k.running = true
	go k.pingProber.run(k.ctx.Done(), ReportInterval)
	log.Infof("kernel wireguard %s started", k.ifce.GetInterfaceName())
	return nil
}

// buildFullDeviceConfigLocked 全量配置:私钥/端口 + ReplacePeers(启动收敛到期望态)
func (k *kernelWireGuard) buildFullDeviceConfigLocked() (wgtypes.Config, error) {
	priv, err := wgtypes.ParseKey(k.ifce.GetPrivateKey())
	if err != nil {
		return wgtypes.Config{}, fmt.Errorf("parse private key: %w", err)
	}
	port := int(k.ifce.GetListenPort())
	cfg := wgtypes.Config{PrivateKey: &priv, ListenPort: &port, ReplacePeers: true}
	for _, p := range k.ifce.GetParsedPeers() {
		pc, err := peerToWgtypesConfig(p, true)
		if err != nil {
			k.svcLogger.WithError(err).Warnf("skip invalid peer %s", p.GetAgentId())
			continue
		}
		k.peerDirectory[p.GetId()] = p.WireGuardPeerConfig
		cfg.Peers = append(cfg.Peers, pc)
	}
	return cfg, nil
}

// configureDeviceWithRetry Windows 隧道服务异步就绪,重试等待 device 可见
func (k *kernelWireGuard) configureDeviceWithRetry(cfg wgtypes.Config, log *logrus.Entry) error {
	var lastErr error
	for i := 0; i < 10; i++ {
		if lastErr = k.wgClient.ConfigureDevice(k.ifce.GetInterfaceName(), cfg); lastErr == nil {
			return nil
		}
		log.WithError(lastErr).Debugf("configure device attempt %d", i+1)
		time.Sleep(500 * time.Millisecond)
	}
	return lastErr
}

func (k *kernelWireGuard) teardownLocked(log *logrus.Entry) {
	if k.wgClient != nil {
		_ = k.wgClient.Close()
		k.wgClient = nil
	}
	k.ops.preDown(k.ifce, log)
	k.ops.destroyLink(k.ifce, log)
}

func (k *kernelWireGuard) Stop() error {
	k.Lock()
	defer k.Unlock()
	log := k.svcLogger.WithField("op", "Stop")
	if !k.running {
		return nil
	}
	k.teardownLocked(log)
	k.cancel()
	k.running = false
	return nil
}

// GetIfceConfig implements app.WireGuard. 锁模式照抄 wireGuard.GetIfceConfig(wireguard.go)：
// 契约是返回调用时刻的快照，不是 k.ifce 的活指针（见 wireguard.go GetIfceConfig 上的注释，
// Task 16 review 发现 diagnosePath 无锁遍历活指针的 Peers/AllowedIps 后把快照语义收敛进
// GetIfceConfig 本身，kernel 侧同步修）。
func (k *kernelWireGuard) GetIfceConfig() (*defs.WireGuardConfig, error) {
	return k.snapshotIfceConfig()
}

// GetBaseIfceConfig implements app.WireGuard. 无 error 返回,直接给 ifce 指针即可。
func (k *kernelWireGuard) GetBaseIfceConfig() *defs.WireGuardConfig {
	return k.ifce
}

// snapshotIfceConfig 在读锁下 proto.Clone 出一份独立的接口配置快照，是 GetIfceConfig 的实现
// 主体，pingProber 等长期持有配置反复读取的消费者也直接调用它。
func (k *kernelWireGuard) snapshotIfceConfig() (*defs.WireGuardConfig, error) {
	k.RLock()
	defer k.RUnlock()
	if k.ifce == nil || k.ifce.WireGuardConfig == nil {
		return nil, errors.New("interface config not initialized")
	}
	return &defs.WireGuardConfig{WireGuardConfig: proto.Clone(k.ifce.WireGuardConfig).(*pb.WireGuardConfig)}, nil
}

// AddPeer implements app.WireGuard. 与 embedded AddPeer(wireguard.go)同构，把 UAPI 下发
// 换成 wgctrl.ConfigureDevice。
func (k *kernelWireGuard) AddPeer(peer *defs.WireGuardPeerConfig) error {
	peerCfg, err := parseAndValidatePeerConfig(peer)
	if err != nil {
		return errors.Join(errors.New("parse and validate peer config"), err)
	}

	pc, err := peerToWgtypesConfig(peerCfg, true)
	if err != nil {
		return err
	}

	k.Lock()
	defer k.Unlock()

	if err := k.wgClient.ConfigureDevice(k.ifce.GetInterfaceName(),
		wgtypes.Config{Peers: []wgtypes.PeerConfig{pc}}); err != nil {
		return errors.Join(errors.New("add peer via wgctrl"), err)
	}

	k.ifce.Peers = append(k.ifce.Peers, peer.WireGuardPeerConfig)
	k.indexPeerDirectoryLocked(peerCfg)
	return nil
}

// RemovePeer implements app.WireGuard. 语义同 embedded RemovePeer(wireguard.go:210-262)：
// 真正移除 peer（下发 remove=true），并从本地配置中删除。
func (k *kernelWireGuard) RemovePeer(peerNameOrPk string) error {
	k.Lock()
	defer k.Unlock()

	var removedPeerPB *pb.WireGuardPeerConfig
	newPeers := make([]*pb.WireGuardPeerConfig, 0, len(k.ifce.Peers))
	for _, p := range k.ifce.Peers {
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

	if err := k.wgClient.ConfigureDevice(k.ifce.GetInterfaceName(), wgtypes.Config{
		Peers: []wgtypes.PeerConfig{{PublicKey: removedPeer.GetParsedPublicKey(), Remove: true}},
	}); err != nil {
		return errors.Join(errors.New("remove peer via wgctrl"), err)
	}

	// ConfigureDevice 成功后再更新本地缓存，避免不一致
	k.ifce.Peers = newPeers
	k.deletePeerDirectoryLocked(removedPeer)
	cleanupStalePreconnectIDs(k.ifce, k.preconnectPeers)
	return nil
}

// GetPeer implements app.WireGuard. 与 embedded GetPeer(wireguard.go)逐行同构。
func (k *kernelWireGuard) GetPeer(peerNameOrPk string) (*defs.WireGuardPeerConfig, error) {
	k.RLock()
	defer k.RUnlock()

	for _, p := range k.ifce.Peers {
		if p.AgentId == peerNameOrPk || p.PublicKey == peerNameOrPk {
			return &defs.WireGuardPeerConfig{WireGuardPeerConfig: p}, nil
		}
	}
	return nil, errors.New("peer not found")
}

// UpdatePeer implements app.WireGuard. wgctrl 的非 Remove peer 配置本就是 upsert 语义，
// 与 AddPeer 走同一条 wgctrl 调用；本地 k.ifce.Peers 列表按 embedded UpdatePeer(:264-285)
// 的替换逻辑更新。
func (k *kernelWireGuard) UpdatePeer(peer *defs.WireGuardPeerConfig) error {
	peerCfg, err := parseAndValidatePeerConfig(peer)
	if err != nil {
		return errors.Join(errors.New("parse and validate peer config"), err)
	}

	pc, err := peerToWgtypesConfig(peerCfg, true)
	if err != nil {
		return err
	}

	k.Lock()
	defer k.Unlock()

	if err := k.wgClient.ConfigureDevice(k.ifce.GetInterfaceName(),
		wgtypes.Config{Peers: []wgtypes.PeerConfig{pc}}); err != nil {
		return errors.Join(errors.New("update peer via wgctrl"), err)
	}

	newPeers := make([]*pb.WireGuardPeerConfig, 0, len(k.ifce.Peers))
	for _, p := range k.ifce.Peers {
		if p.PublicKey != peer.PublicKey {
			newPeers = append(newPeers, p)
			continue
		}
		newPeers = append(newPeers, peer.WireGuardPeerConfig)
	}
	k.ifce.Peers = newPeers
	k.indexPeerDirectoryLocked(peerCfg)
	return nil
}

// ListPeers implements app.WireGuard. 与 embedded ListPeers(wireguard.go)逐行同构。
func (k *kernelWireGuard) ListPeers() ([]*defs.WireGuardPeerConfig, error) {
	k.RLock()
	defer k.RUnlock()

	return k.ifce.GetParsedPeers(), nil
}

// PatchPeers implements app.WireGuard. 与 embedded PatchPeers(wireguard.go)语义一致：
// mergeConnectablePeersFromAdj 补齐常驻 peer -> diffPeersByPublicKey 按 PublicKey 稳定
// 归类 add/update/remove（避免路由变化被误判为 remove+add 导致断链）-> 一次
// wgctrl.ConfigureDevice 下发。
func (k *kernelWireGuard) PatchPeers(newPeers []*defs.WireGuardPeerConfig) (*app.WireGuardDiffPeersResponse, error) {
	// 发现 1（-race 探针命中）：oldPeers 与 merge 段必须在同一份快照上操作。此前 oldPeers
	// 在一个短 RLock 的 IIFE 里取出后锁即释放，随后 mergeConnectablePeersFromAdj 在完全无锁
	// 的状态下读 k.ifce（GetAdjs/GetId），与 UpdateAdjs 在 k.Lock() 内对 k.ifce.Adjs 的赋值
	// 构成 data race（race 报告：写在 UpdateAdjs 的 k.ifce.Adjs = adjs，读在
	// mergeConnectablePeersFromAdj 内部的 ifce.GetAdjs()）。snapshotIfceConfig 已经是
	// pingProber 用的“锁内 proto.Clone 一份独立快照”先例，这里复用同一思路：oldPeers 与
	// 喂给 merge 的 ifce 都只读这一份快照，不再触碰活指针 k.ifce。
	snap, err := k.snapshotIfceConfig()
	if err != nil {
		return nil, err
	}
	oldPeers := snap.GetParsedPeers()

	typedNewPeers, err := parseAndValidatePeerConfigs(newPeers)
	if err != nil {
		return nil, err
	}
	// knownPeers 不能只用 oldPeers：embedded 靠 PatchPeers 之后再跑一遍
	// ensureConnectablePeersLocked（读全量 peerDirectory）来补齐“曾经配置过、后来被
	// 移出 desired、现在因 adjs 重新可直连”的 peer；kernel 没有那第二遍，所以直接把
	// peerDirectory（持久存档，覆盖范围 ⊇ oldPeers）一起喂给 mergeConnectablePeersFromAdj，
	// 一次 merge 即可覆盖同样的场景（UpdateAdjs 依赖这一点：先清空 desired 再靠 adjs 重连）。
	knownPeers := append(append([]*defs.WireGuardPeerConfig{}, oldPeers...), k.snapshotPeerDirectoryPeers()...)
	typedNewPeers = mergeConnectablePeersFromAdj(snap, typedNewPeers, knownPeers)

	addPeers, updatePeers, removePeers := diffPeersByPublicKey(oldPeers, typedNewPeers)

	resp := &app.WireGuardDiffPeersResponse{AddPeers: addPeers, RemovePeers: removePeers}
	if len(addPeers)+len(updatePeers)+len(removePeers) == 0 {
		return resp, nil
	}

	cfg := wgtypes.Config{}
	for _, p := range append(append([]*defs.WireGuardPeerConfig{}, addPeers...), updatePeers...) {
		pc, err := peerToWgtypesConfig(p, true)
		if err != nil {
			return nil, err
		}
		cfg.Peers = append(cfg.Peers, pc)
	}
	for _, p := range removePeers {
		cfg.Peers = append(cfg.Peers, wgtypes.PeerConfig{PublicKey: p.GetParsedPublicKey(), Remove: true})
	}

	k.Lock()
	defer k.Unlock()

	if err := k.wgClient.ConfigureDevice(k.ifce.GetInterfaceName(), cfg); err != nil {
		return nil, errors.Join(errors.New("patch peers via wgctrl"), err)
	}

	newPBPeers := make([]*pb.WireGuardPeerConfig, 0, len(typedNewPeers))
	for _, p := range typedNewPeers {
		if p == nil || p.WireGuardPeerConfig == nil {
			continue
		}
		k.indexPeerDirectoryLocked(p)
		newPBPeers = append(newPBPeers, p.WireGuardPeerConfig)
	}
	k.ifce.Peers = newPBPeers
	cleanupStalePreconnectIDs(k.ifce, k.preconnectPeers)

	return resp, nil
}

// snapshotPeerDirectoryPeers 在读锁下把 peerDirectory 的值拷贝成 peer 切片。
// 直接把裸 map 传出去会在调用方遍历时和 indexPeerDirectoryLocked/deletePeerDirectoryLocked
// 的并发写产生 data race（map 原地写入，语义上不像 k.ifce.Peers 那样整体替换切片引用），
// 因此和 embedded 的 snapshotPeerDirectory 一样，先在锁内拷贝一份。
func (k *kernelWireGuard) snapshotPeerDirectoryPeers() []*defs.WireGuardPeerConfig {
	k.RLock()
	defer k.RUnlock()
	out := make([]*defs.WireGuardPeerConfig, 0, len(k.peerDirectory))
	for _, p := range k.peerDirectory {
		if p == nil {
			continue
		}
		out = append(out, &defs.WireGuardPeerConfig{WireGuardPeerConfig: p})
	}
	return out
}

// indexPeerDirectoryLocked 把 peer 基础信息登记进 peerDirectory（按 peer.id 与
// endpoint.wireguard_id 双索引），语义与 embedded 的同名方法(wireguard_peers_preconnect.go)
// 一致，用于后续 UpdateAdjs 补齐常驻 peer。约束：必须持有 k.Lock()。
func (k *kernelWireGuard) indexPeerDirectoryLocked(p *defs.WireGuardPeerConfig) {
	if p == nil || p.WireGuardPeerConfig == nil {
		return
	}
	if id := p.GetId(); id != 0 {
		k.peerDirectory[id] = p.WireGuardPeerConfig
	}
	if p.GetEndpoint() != nil {
		if id := p.GetEndpoint().GetWireguardId(); id != 0 {
			k.peerDirectory[id] = p.WireGuardPeerConfig
		}
	}
}

// deletePeerDirectoryLocked 从 peerDirectory 里移除 peer，语义与 embedded 同名方法一致。
// 约束：必须持有 k.Lock()。
func (k *kernelWireGuard) deletePeerDirectoryLocked(p *defs.WireGuardPeerConfig) {
	if p == nil {
		return
	}
	if id := p.GetId(); id != 0 {
		delete(k.peerDirectory, id)
	}
	if p.GetEndpoint() != nil {
		if id := p.GetEndpoint().GetWireguardId(); id != 0 {
			delete(k.peerDirectory, id)
		}
	}
}

// NeedRecreate implements app.WireGuard. 复用 embedded 抽出的共享比较函数，额外比较
// BackendType（wireguard.go configNeedsRecreate 的注释解释了为什么要新增这一项）。
func (k *kernelWireGuard) NeedRecreate(newCfg *defs.WireGuardConfig) bool {
	return configNeedsRecreate(k.ifce, newCfg)
}

// GenWGConfig implements app.WireGuard. kernel 后端不走这条路径（embedded 侧用于生成
// UAPI 配置文本），调用到这里说明上层用错了后端；防御性返回 error 而不是像 embedded 那样
// panic，因为 kernel 侧确实“可能”被误调用到（没有其内部前置保证）。
func (k *kernelWireGuard) GenWGConfig() (string, error) {
	return "", errors.New("unimplemented")
}

// GetWGRuntimeInfo implements app.WireGuard. 用 wgctrl 查询设备状态替代 embedded 的
// UAPI IpcGet，其余填充逻辑（ping/虚拟地址/relay 能力）与 embedded 共用。
func (k *kernelWireGuard) GetWGRuntimeInfo() (*pb.WGDeviceRuntimeInfo, error) {
	k.RLock()
	defer k.RUnlock()

	if !k.running || k.wgClient == nil {
		return nil, errors.New("kernel wireguard not running")
	}

	dev, err := k.wgClient.Device(k.ifce.GetInterfaceName())
	if err != nil {
		return nil, errors.Join(errors.New("query wgctrl device"), err)
	}

	info := wgtypesDeviceToPB(dev)
	fillRuntimeMapsFromDirectory(info, k.peerDirectory, k.ifce.GetParsedPeers(), k.pingProber)
	info.RelayCapable = lo.ToPtr(k.relayCap.IPv4Capable)
	info.RelayIncapableReason = k.relayCap.Reason
	return info, nil
}

// UpdateAdjs implements app.WireGuard. 与 embedded UpdateAdjs(wireguard.go)语义对齐：
// 拓扑变化后补齐/清理“可连接 peer 常驻”。embedded 用 ensureConnectablePeersLocked 单独
// 手搓一遍 UAPI add/remove；kernel 复用已实现的 PatchPeers（mergeConnectablePeersFromAdj
// 负责补齐，这里先把不再可直连、且只用于保活（AllowedIPs 为空）的 peer 从待保留列表剔除，
// diffPeersByPublicKey 会把它们自然归类为 remove），避免另起一套 wgctrl 版实现。
func (k *kernelWireGuard) UpdateAdjs(adjs map[uint32]*pb.WireGuardLinks) error {
	k.Lock()
	k.ifce.Adjs = adjs
	connectable := connectablePeerIDsFromAdj(k.ifce)

	currentPeers := k.ifce.GetParsedPeers()
	keptPeers := make([]*defs.WireGuardPeerConfig, 0, len(currentPeers))
	for _, p := range currentPeers {
		if p == nil {
			continue
		}
		if len(p.GetAllowedIps()) == 0 && connectable != nil {
			id := p.GetId()
			if id == 0 && p.GetEndpoint() != nil {
				id = p.GetEndpoint().GetWireguardId()
			}
			if id != 0 {
				if _, ok := connectable[id]; !ok {
					continue // 不再可直连：剔除，交给 PatchPeers 的 diff 产出 remove
				}
			}
		}
		keptPeers = append(keptPeers, p)
	}
	k.Unlock()

	_, err := k.PatchPeers(keptPeers)
	return err
}

// connectablePeerIDsFromAdj 返回 ifce.Adjs[ifce.Id] 中直连的 to_wireguard_id 集合，
// 供 UpdateAdjs 判断哪些“仅用于保持连接”的 peer 已不再可直连。纯函数，逻辑对照
// ensureConnectablePeersLocked(wireguard_peers_preconnect.go)里的 connectable 集合构建段。
func connectablePeerIDsFromAdj(ifce *defs.WireGuardConfig) map[uint32]struct{} {
	localID := ifce.GetId()
	if localID == 0 {
		return nil
	}
	adjs := ifce.GetAdjs()
	if adjs == nil {
		return nil
	}
	localLinks, ok := adjs[localID]
	if !ok || localLinks == nil {
		return nil
	}
	out := make(map[uint32]struct{}, len(localLinks.GetLinks()))
	for _, l := range localLinks.GetLinks() {
		if l == nil {
			continue
		}
		toID := l.GetToWireguardId()
		if toID == 0 || toID == localID {
			continue
		}
		out[toID] = struct{}{}
	}
	return out
}
