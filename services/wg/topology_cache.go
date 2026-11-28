package wg

import (
	"math"
	"sync"
	"time"

	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/utils"
)

var (
	_ app.NetworkTopologyCache = (*networkTopologyCache)(nil)
)

// maxRuntimeSamples 是每个 wgID 保留的最近速率采样个数（约 2 小时 @60s 上报间隔）。
const maxRuntimeSamples = 120

// peerTraffic 是某次采样时某个 peer 的累计流量计数器快照。
type peerTraffic struct{ tx, rx uint64 }

// runtimeSample 是某个 wgID 在某一时刻的一次全量 peer 流量快照。
type runtimeSample struct {
	at    time.Time
	peers map[string]peerTraffic // key: peer publicKey
}

// networkTopologyCache 目前只给服务端用
type networkTopologyCache struct {
	wireguardRuntimeInfoMap *utils.SyncMap[uint, *pb.WGDeviceRuntimeInfo]      // wireguardId -> peerRuntimeInfo
	fromToLatencyMap        *utils.SyncMap[uint, *utils.SyncMap[uint, uint32]] // fromWGID -> (toWGID -> latencyMs)
	virtAddrPingMap         *utils.SyncMap[uint, *utils.SyncMap[uint, uint32]] // fromWGID -> (toWGID -> pingMs)

	samplesMu sync.Mutex
	samples   map[uint][]*runtimeSample // 每 wgID 环形（append+截断），最多 maxRuntimeSamples 条
}

func NewNetworkTopologyCache() *networkTopologyCache {
	return &networkTopologyCache{
		wireguardRuntimeInfoMap: &utils.SyncMap[uint, *pb.WGDeviceRuntimeInfo]{},
		fromToLatencyMap:        &utils.SyncMap[uint, *utils.SyncMap[uint, uint32]]{},
		virtAddrPingMap:         &utils.SyncMap[uint, *utils.SyncMap[uint, uint32]]{},
		samples:                 make(map[uint][]*runtimeSample),
	}
}

func (c *networkTopologyCache) GetRuntimeInfo(wireguardId uint) (*pb.WGDeviceRuntimeInfo, bool) {
	return c.wireguardRuntimeInfoMap.Load(wireguardId)
}

func (c *networkTopologyCache) GetRuntimeSummary(wireguardId uint) *pb.WireGuardRuntimeSummary {
	c.samplesMu.Lock()
	defer c.samplesMu.Unlock()
	info, ok := c.GetRuntimeInfo(wireguardId)
	samples := c.samples[wireguardId]
	if !ok || info == nil || len(samples) == 0 {
		return nil
	}
	reportedAt := samples[len(samples)-1].at
	summary := &pb.WireGuardRuntimeSummary{
		Running:      info.GetErrno() == 0,
		PeerCount:    uint32(len(info.GetPeers())),
		ReportedAtMs: reportedAt.UnixMilli(),
	}
	threshold := DefaultRoutingPolicy(nil, nil, nil).HandshakeDeadThreshold
	for _, peer := range info.GetPeers() {
		handshake := time.Unix(int64(peer.GetLastHandshakeTimeSec()), int64(peer.GetLastHandshakeTimeNsec()))
		if peer.GetLastHandshakeTimeSec() > 0 && reportedAt.Sub(handshake) <= threshold {
			summary.ConnectedPeers++
		}
	}
	return summary
}

func (c *networkTopologyCache) SetRuntimeInfo(wireguardId uint, runtimeInfo *pb.WGDeviceRuntimeInfo) {
	c.SetRuntimeInfoAt(wireguardId, runtimeInfo, time.Now())
}

// SetRuntimeInfoAt 拆出时间参数便于测试；生产路径由 SetRuntimeInfo 以 time.Now() 调用。
func (c *networkTopologyCache) SetRuntimeInfoAt(wireguardId uint, runtimeInfo *pb.WGDeviceRuntimeInfo, at time.Time) {
	newFromToLatency := &utils.SyncMap[uint, uint32]{}
	for toWireGuardId, latencyMs := range runtimeInfo.GetPingMap() {
		newFromToLatency.Store(uint(toWireGuardId), latencyMs)
	}
	c.fromToLatencyMap.Store(wireguardId, newFromToLatency)

	newVirtAddrPing := &utils.SyncMap[uint, uint32]{}
	for virtAddr, pingMs := range runtimeInfo.GetVirtAddrPingMap() {
		if toWireGuardId, exists := runtimeInfo.PeerVirtAddrMap[virtAddr]; exists {
			newVirtAddrPing.Store(uint(toWireGuardId), pingMs)
		}
	}
	c.virtAddrPingMap.Store(wireguardId, newVirtAddrPing)

	s := &runtimeSample{at: at, peers: make(map[string]peerTraffic, len(runtimeInfo.GetPeers()))}
	for _, p := range runtimeInfo.GetPeers() {
		if p.GetPublicKey() == "" {
			continue
		}
		s.peers[p.GetPublicKey()] = peerTraffic{tx: p.GetTxBytes(), rx: p.GetRxBytes()}
	}
	c.samplesMu.Lock()
	c.wireguardRuntimeInfoMap.Store(wireguardId, runtimeInfo)
	buf := append(c.samples[wireguardId], s)
	if len(buf) > maxRuntimeSamples {
		buf = buf[len(buf)-maxRuntimeSamples:]
	}
	c.samples[wireguardId] = buf
	c.samplesMu.Unlock()
}

func (c *networkTopologyCache) DeleteRuntimeInfo(wireguardId uint) {
	c.fromToLatencyMap.Delete(wireguardId)
	c.virtAddrPingMap.Delete(wireguardId)

	c.samplesMu.Lock()
	c.wireguardRuntimeInfoMap.Delete(wireguardId)
	delete(c.samples, wireguardId)
	c.samplesMu.Unlock()
}

// GetPeerRates 返回 wireguardId 上每个 peer 最近两次采样之间的瞬时速率。
// 采样不足两个点时返回空 map；计数器回绕（新值 < 旧值，通常因 Agent 重启）按 0 处理，
// 避免出现负数或巨大的错误速率。
func (c *networkTopologyCache) GetPeerRates(wireguardId uint) map[string]app.RateInfo {
	c.samplesMu.Lock()
	defer c.samplesMu.Unlock()

	buf := c.samples[wireguardId]
	if len(buf) < 2 {
		return map[string]app.RateInfo{}
	}
	prevS, curS := buf[len(buf)-2], buf[len(buf)-1]
	dt := curS.at.Sub(prevS.at).Seconds()
	if dt <= 0 {
		return map[string]app.RateInfo{}
	}

	out := make(map[string]app.RateInfo, len(curS.peers))
	for pk, cur := range curS.peers {
		prev, ok := prevS.peers[pk]
		if !ok {
			continue
		}
		var txBps, rxBps float64
		if cur.tx >= prev.tx { // 计数回绕（Agent 重启）按 0
			txBps = float64(cur.tx-prev.tx) * 8 / dt
		}
		if cur.rx >= prev.rx {
			rxBps = float64(cur.rx-prev.rx) * 8 / dt
		}
		out[pk] = app.RateInfo{TxBps: txBps, RxBps: rxBps, SampledAt: curS.at}
	}
	return out
}

// SampleCount 返回 wireguardId 当前保留的采样点数量（测试用，不进接口）。
func (c *networkTopologyCache) SampleCount(wireguardId uint) int {
	c.samplesMu.Lock()
	defer c.samplesMu.Unlock()
	return len(c.samples[wireguardId])
}

// GetRelayCapable 返回 wireguardId 是否可作为中继节点。
// 未上报（RelayCapable==nil 或无 runtimeInfo）视为 true，兼容升级期尚未上报该字段的旧版本节点。
func (c *networkTopologyCache) GetRelayCapable(wireguardId uint) bool {
	info, ok := c.GetRuntimeInfo(wireguardId)
	if !ok || info == nil || info.RelayCapable == nil {
		return true
	}
	return info.GetRelayCapable()
}

// GetLatencyMs 合并两路探测采样(endpoint 物理探测 / virtAddr 隧道内探测)得出边的延迟。
//
// 两路来源地位对称：任何一路都可能缺采样，缺采样只代表"这一路没话说"，不代表链路健康，
// 也不能让另一路已经得出的结论失效。UDP 被封时 endpoint 常年拿不到采样，此时 virtAddr
// 是隧道可用性的唯一真实信号——若把 endpoint 当作必需来源而在其缺失时整体短路，
// virtAddr 的不可达哨兵就永远读不到，下游 usedEdgesAlive 会把死链判成存活并复用旧路由。
func (c *networkTopologyCache) GetLatencyMs(fromWGID, toWGID uint) (uint32, bool) {
	endpointLatency, endpointOk := c.lookupLatencyBidirectional(c.fromToLatencyMap, fromWGID, toWGID)
	virtAddrLatency, virtAddrOk := c.lookupLatencyBidirectional(c.virtAddrPingMap, fromWGID, toWGID)

	// 决策 D1：任一路明确探测到不可达哨兵即整体不可达。必须在相加前短路，否则
	// (MaxUint32 + x) 在 uint32 上溢出回绕，/2 会把不可达边算成低延迟边混入选路。
	if (endpointOk && isUnreachableLatency(endpointLatency)) ||
		(virtAddrOk && isUnreachableLatency(virtAddrLatency)) {
		return math.MaxUint32, true
	}

	switch {
	case endpointOk && virtAddrOk:
		// 用 uint64 相加再取半，避免任何中间溢出。
		return uint32((uint64(endpointLatency) + uint64(virtAddrLatency)) / 2), true
	case endpointOk:
		return endpointLatency, true
	case virtAddrOk:
		return virtAddrLatency, true
	default:
		// 两路都无采样：探测缺失，交由调用方按"未知"处理，不等同于不可达。
		return 0, false
	}
}

// lookupLatencyBidirectional 先查 from->to，缺采样时回退查 to->from：探测是单向发起的，
// 但链路质量视作无向，任一方向的采样都可代表这条边。
func (c *networkTopologyCache) lookupLatencyBidirectional(
	m *utils.SyncMap[uint, *utils.SyncMap[uint, uint32]], fromWGID, toWGID uint,
) (uint32, bool) {
	if latency, ok := c.getLatencyFromMap(m, fromWGID, toWGID); ok {
		return latency, true
	}
	return c.getLatencyFromMap(m, toWGID, fromWGID)
}

// getLatencyFromMap 从嵌套 map 中查询延迟值
func (c *networkTopologyCache) getLatencyFromMap(m *utils.SyncMap[uint, *utils.SyncMap[uint, uint32]], fromWGID, toWGID uint) (uint32, bool) {
	innerMap, ok := m.Load(fromWGID)
	if !ok {
		return 0, false
	}
	return innerMap.Load(toWGID)
}
