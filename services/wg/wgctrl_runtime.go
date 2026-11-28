package wg

import (
	"slices"

	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/pb"
)

// wgtypesDeviceToPB 把 wgctrl 的结构化状态映射为面板 runtime info,
// 字段语义与 UAPI 文本解析(runtime_parser.go ParseWGRunningInfo)一一对应。
// 注意编码差异:embedded 走 UAPI 文本,peer.PublicKey 是十六进制;这里走 wgtypes.Key.String()
// 是标准 base64。两种编码都要能命中 fillRuntimeMapsFromDirectory 的匹配表(见该函数注释)。
func wgtypesDeviceToPB(dev *wgtypes.Device) *pb.WGDeviceRuntimeInfo {
	info := &pb.WGDeviceRuntimeInfo{
		PrivateKey:    dev.PrivateKey.String(),
		ListenPort:    uint32(dev.ListenPort),
		InterfaceName: dev.Name,
		Peers:         make([]*pb.WGPeerRuntimeInfo, 0, len(dev.Peers)),
	}
	for _, p := range dev.Peers {
		peer := &pb.WGPeerRuntimeInfo{
			PublicKey:                   p.PublicKey.String(),
			RxBytes:                     uint64(p.ReceiveBytes),
			TxBytes:                     uint64(p.TransmitBytes),
			PersistentKeepaliveInterval: uint32(p.PersistentKeepaliveInterval.Seconds()),
			ActiveTransport:             defs.TransportUDP, // kernel 后端只有 udp(spec §4.2)
		}
		if p.Endpoint != nil {
			peer.Endpoint = p.Endpoint.String()
		}
		if !p.LastHandshakeTime.IsZero() {
			peer.LastHandshakeTimeSec = uint64(p.LastHandshakeTime.Unix())
			peer.LastHandshakeTimeNsec = uint64(p.LastHandshakeTime.Nanosecond())
		}
		for _, ip := range p.AllowedIPs {
			peer.AllowedIps = append(peer.AllowedIps, ip.String())
		}
		info.Peers = append(info.Peers, peer)
	}
	return info
}

// fillRuntimeMapsFromDirectory 填充与"具体后端如何拿到 wg 设备状态"无关的 runtime info 字段:
// ping 探测结果(PingMap/VirtAddrPingMap)、peer 虚拟地址索引(PeerVirtAddrMap)，以及把
// info.Peers(设备实测状态)与已知配置匹配后回填的 PeerConfigMap/peer.AgentId。
// 抽自 embedded GetWGRuntimeInfo(wireguard.go 的填充段),embedded 与 kernel 共用。
//
// activePeers 是"当前活跃"的 peer 集合（embedded 传 snapshotParsedPeers 的结果、kernel 传
// ifce.Peers 快照），只用于构建 PeerVirtAddrMap（发现 2：PeerVirtAddrMap 曾经从 peerDirectory
// 构建——peerDirectory 是故意不清理的 preconnect 底账，被 PatchPeers/RemovePeer 移除的 peer
// 会永久留在里面，用它建 PeerVirtAddrMap 会让已删 peer 永久留在上报里，下游
// topology_cache.go 用它过滤 VirtAddrPingMap 时屏障被打破。恢复与 59bd783 embedded 原行为一致
// 的"当前活跃 peers"语义）。
//
// peerDirectory 仍然用于 PeerConfigMap/peer.AgentId 的匹配——这段本来就以 info.GetPeers()
// (设备实测到的 peer 集合)为准做交集，peerDirectory 只是提供公钥之外的元信息，语义上不受
// "历史累积"影响，不用跟着收窄。
//
// info.Peers[].PublicKey 的编码在两个后端不同:embedded 走 UAPI 文本(ParseWGRunningInfo 透传
// public_key= 原始十六进制),kernel 走 wgtypesDeviceToPB(标准 base64)。用 peerDirectory 里
// 每个 peer 的 hex 与 base64 两种编码都建索引，让同一份匹配逻辑兼容两种来源，调用方不需要
// 关心编码差异。
func fillRuntimeMapsFromDirectory(info *pb.WGDeviceRuntimeInfo, peerDirectory map[uint32]*pb.WireGuardPeerConfig, activePeers []*defs.WireGuardPeerConfig, prober *pingProber) {
	if info == nil {
		return
	}
	if prober != nil {
		if prober.endpointPingMap != nil {
			info.PingMap = prober.endpointPingMap.Export()
		}
		if prober.virtAddrPingMap != nil {
			info.VirtAddrPingMap = prober.virtAddrPingMap.Export()
		}
	}

	info.PeerVirtAddrMap = make(map[string]uint32, len(activePeers))
	for _, p := range activePeers {
		if p == nil || p.GetVirtualIp() == "" {
			continue
		}
		id := p.GetId()
		if id == 0 && p.GetEndpoint() != nil {
			id = p.GetEndpoint().GetWireguardId()
		}
		if id == 0 {
			continue
		}
		info.PeerVirtAddrMap[p.GetVirtualIp()] = id
	}

	if len(peerDirectory) == 0 {
		return
	}

	byKey := make(map[string]*defs.WireGuardPeerConfig, len(peerDirectory)*2)
	for _, raw := range peerDirectory {
		if raw == nil || raw.GetPublicKey() == "" {
			continue
		}
		peer := &defs.WireGuardPeerConfig{WireGuardPeerConfig: raw}
		byKey[peer.GetPublicKey()] = peer
		byKey[peer.HexPublicKey()] = peer
	}

	for _, peerRuntimeInfo := range info.GetPeers() {
		peerConfig, ok := byKey[peerRuntimeInfo.PublicKey]
		if !ok {
			continue
		}
		if info.PeerConfigMap == nil {
			info.PeerConfigMap = make(map[string]*pb.WireGuardPeerConfig)
		}
		info.PeerConfigMap[peerRuntimeInfo.PublicKey] = peerConfig.WireGuardPeerConfig
		peerRuntimeInfo.AgentId = peerConfig.GetAgentId()
	}
}

// configNeedsRecreate 判断接口配置变化是否必须重建 wg 设备(而非增量下发)。
// 抽自 embedded NeedRecreate(wireguard.go)的字段比较,embedded 与 kernel 共用;
// 在此基础上追加 BackendType 比较——切换 embedded/kernel 后端必须重建(不同的
// 生命周期实现，无法原地切换)，这是本 task 新增的行为扩展(spec 要求，非搬移)。
func configNeedsRecreate(old, newCfg *defs.WireGuardConfig) bool {
	return old.GetId() != newCfg.GetId() ||
		old.GetInterfaceName() != newCfg.GetInterfaceName() ||
		old.GetPrivateKey() != newCfg.GetPrivateKey() ||
		old.GetLocalAddress() != newCfg.GetLocalAddress() ||
		old.GetListenPort() != newCfg.GetListenPort() ||
		effectiveWSListenPort(old) != effectiveWSListenPort(newCfg) ||
		effectiveMTU(old) != effectiveMTU(newCfg) ||
		old.GetUseGvisorNet() != newCfg.GetUseGvisorNet() ||
		old.GetNetworkId() != newCfg.GetNetworkId() ||
		!slices.Equal(old.GetAdvertisedRoutes(), newCfg.GetAdvertisedRoutes()) ||
		old.GetAdvertisedRoutesMasquerade() != newCfg.GetAdvertisedRoutesMasquerade() ||
		old.GetBackendType() != newCfg.GetBackendType()
}

// effectiveWSListenPort 归一 WS 端口的生效值：0 表示跟随 UDP 端口（与 initTransports 一致）。
// 旧配置存的是 0，master 现在写库时回填成 ListenPort；不归一的话首次编辑会无谓地重建接口。
func effectiveWSListenPort(cfg *defs.WireGuardConfig) uint32 {
	if port := cfg.GetWsListenPort(); port != 0 {
		return port
	}
	return cfg.GetListenPort()
}

// effectiveMTU 归一 MTU 的"生效值":0 表示未设置,构造器(validateKernelWGConfig /
// InitAndValidateWGConfig)会把它回填成 defs.DefaultDeviceMTU 并写进存储的 ifce。若不归一,
// 存储态(已回填 1400)与 master 持续下发的 0 每轮都被判为不同,导致 configNeedsRecreate 恒真、
// 每次 pull 全量重建 wg 设备,连带把 pingProber 的连败计数清零、多跳故障切换永远到不了阈值。
func effectiveMTU(cfg *defs.WireGuardConfig) uint32 {
	if mtu := cfg.GetInterfaceMtu(); mtu != 0 {
		return mtu
	}
	return defs.DefaultDeviceMTU
}
