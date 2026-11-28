package wg

import (
	"errors"
	"fmt"
	"math"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"

	probing "github.com/prometheus-community/pro-bing"
	"github.com/sirupsen/logrus"
	"github.com/sourcegraph/conc"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/pb"
)

const (
	endpointPingCount   = 5
	endpointPingTimeout = 10 * time.Second
)

// ping 平滑参数（用于上报到 master 的 runtimeInfo.PingMap / VirtAddrPingMap）
const (
	pingSmoothAlpha           = 0.30 // EWMA: new*alpha + old*(1-alpha)
	pingSmoothMinMs    uint32 = 1
	pingSmoothMaxMs    uint32 = 1500
	pingSmoothBucketMs uint32 = 5 // 分桶：减少 1-2ms 的抖动引起的波动
)

func (p *pingProber) pingPeers() {
	log := p.log.WithField("op", "pingPeers")

	ifceConfig, err := p.getIfceConfig()
	if err != nil {
		log.WithError(err).Errorf("failed to get interface config")
		return
	}

	log.Debugf("start to ping peers, len: %d", len(ifceConfig.Peers))

	var waitGroup conc.WaitGroup
	p.scheduleEndpointPings(log, ifceConfig, &waitGroup)
	p.scheduleVirtualAddrPings(log, ifceConfig, &waitGroup)
	p.waitPingTasks(log, &waitGroup)
}

func (p *pingProber) scheduleEndpointPings(log *logrus.Entry, ifceConfig *defs.WireGuardConfig, waitGroup *conc.WaitGroup) {
	targets := collectEndpointPingTargets(ifceConfig)
	if len(targets) == 0 {
		return
	}

	log.Debugf("schedule endpoint pings, targets=%d", len(targets))

	for peerID, endpoint := range targets {
		peerId := peerID
		ep := endpoint
		if ep == nil {
			continue
		}

		// ws endpoint 不走 ICMP ping，改为 TCP connect 探测，避免误报/不可达。
		// 用 transportNameOf 而非只查 Type，与 node_capability.go/wgtypes_convert.go
		// 共享同一份 ws 判定口径（Type 含 ws 或 Uri 是 ws(s):// 前缀），避免这里漏判
		// Type 为空但 Uri 是 ws(s):// 的 endpoint（消灭最后一处 ws 判定口径漂移）。
		if transportNameOf(ep.GetType(), ep.GetUri()) == defs.TransportWS {
			tcpAddr, err := endpointTCPTarget(ep)
			if err != nil {
				log.WithError(err).Errorf("failed to resolve tcp target for endpoint, peer_id=%d, endpoint=%+v", peerId, ep)
				p.recordEndpointPingFailure(peerId)
				continue
			}

			waitGroup.Go(func() {
				avg, err := tcpPingAvg(tcpAddr, endpointPingCount, endpointPingTimeout)
				if err != nil {
					log.WithError(err).Errorf("tcp ping endpoint [%s] failed, peer_id=%d", tcpAddr, peerId)
					p.recordEndpointPingFailure(peerId)
					return
				}
				avgMs := uint32(avg.Milliseconds())
				if avgMs == 0 { // 0 means bug
					avgMs = 1
				}
				p.recordEndpointPingSuccess(peerId, avgMs)
				log.Debugf("tcp ping endpoint [%s] completed, peer_id=%d", tcpAddr, peerId)
			})
			continue
		}

		host := endpointICMPHost(ep)
		if host == "" {
			continue
		}

		epPinger, err := probing.NewPinger(host)
		if err != nil {
			log.WithError(err).Errorf("failed to create pinger for %s", host)
			continue
		}

		epPinger.Count = endpointPingCount
		epPinger.Timeout = endpointPingTimeout

		epPinger.OnFinish = func(stats *probing.Statistics) {
			log.Tracef("ping stats for %s: %v", host, stats)
			if stats.PacketsRecv == 0 { // 全丢：按失败计，禁止 AvgRtt=0 被 clamp 成 1ms 误报最优
				p.recordEndpointPingFailure(peerId)
				return
			}
			avgRttMs := uint32(stats.AvgRtt.Milliseconds())
			p.recordEndpointPingSuccess(peerId, avgRttMs)
		}

		epPinger.OnRecv = func(pkt *probing.Packet) {
			log.Tracef("recv from %s", pkt.IPAddr.String())
		}

		epPinger.OnSendError = func(_ *probing.Packet, err error) {
			log.WithError(err).Errorf("failed to send packet to %s", host)
		}

		waitGroup.Go(func() {
			if err := epPinger.Run(); err != nil {
				// Run() 报错 = 探测“没能执行”(raw-socket 权限不足、socket 建立失败等),对
				// 对端可达性零信息,与“探测执行了但零回应”(OnFinish PacketsRecv==0)语义不同。
				// 部署机器常缺 ICMP raw-socket 权限,若在此按失败计,连败会写不可达哨兵,把一条
				// 隧道其实健康的边误判死(GetLatencyMs 对称化后果更明显)。故这里只跳过本轮采样,
				// 握手上报负责链路存活判定，探测失败不改变路由可用性。
				log.WithError(err).Warnf("skip endpoint ping for %s: probe could not run (likely missing ICMP permission), leaving sample untouched", host)
				return
			}
			log.Debugf("ping endpoint [%s] completed, peer_id=%d", host, peerId)
		})
	}
}

func (p *pingProber) scheduleVirtualAddrPings(log *logrus.Entry, ifceConfig *defs.WireGuardConfig, waitGroup *conc.WaitGroup) {
	if p.useGvisorNet {
		return
	}

	peers := ifceConfig.Peers
	for _, peer := range peers {
		pr := peer
		// 没有 AllowedIPs 的 peer（例如仅用于保持连接/预连接的常驻 peer）不参与 virt addr 探测：
		// - 此时本机通常没有到对端 virtIP 的路由，探测必然失败
		// - 若失败写入不可达哨兵，会污染 master 的拓扑 cache，导致 SPF 误判为不可达，进而“完全不连通”
		if pr == nil || len(pr.GetAllowedIps()) == 0 {
			continue
		}
		addr := pr.GetVirtualIp()
		if addr == "" {
			continue
		}

		pinger, err := probing.NewPinger(addr)
		if err != nil {
			log.WithError(err).Warnf("skip virtual address ping for %s", addr)
			continue
		}
		pinger.Count = endpointPingCount
		pinger.Timeout = endpointPingTimeout
		pinger.OnFinish = func(stats *probing.Statistics) {
			if stats.PacketsRecv == 0 {
				p.recordVirtAddrPingFailure(addr)
				return
			}
			p.recordVirtAddrPingSuccess(addr, uint32(stats.AvgRtt.Milliseconds()))
		}
		waitGroup.Go(func() {
			if err := pinger.Run(); err != nil {
				log.WithError(err).Warnf("skip virtual address ping for %s: probe could not run", addr)
			}
		})
	}
}

func (p *pingProber) waitPingTasks(log *logrus.Entry, waitGroup *conc.WaitGroup) {
	log.Debugf("wait for pingers to complete")
	rcs := waitGroup.WaitAndRecover()
	if rcs != nil {
		log.WithError(rcs.AsError()).Errorf("failed to wait for pingers")
	}
}

// 探测(endpoint / virt addr)只做延迟采样，不再单独判死：探测失败即 keep-last(保留上次平滑值，
// 不写不可达哨兵、不删除)。判死改由传输无关的握手年龄权威判定(planner 的 edgeHandshakeDead)。
// ICMP 受权限和网络策略影响，WS 的物理端点 TCP 探测也不能证明隧道可用。
func (p *pingProber) recordEndpointPingFailure(peerID uint32) {
	// keep-last:不更新采样。稳态延迟保留,避免单次抖动改变边权重;边的生死交给握手判定。
}

func (p *pingProber) recordEndpointPingSuccess(peerID uint32, ms uint32) {
	p.storeEndpointPing(peerID, ms)
}

func (p *pingProber) recordVirtAddrPingFailure(addr string) {
	// keep-last:见 recordEndpointPingFailure。
}

func (p *pingProber) recordVirtAddrPingSuccess(addr string, ms uint32) {
	p.storeVirtAddrPing(addr, ms)
}

func (p *pingProber) storeEndpointPing(peerID uint32, ms uint32) {
	if p.endpointPingMap == nil {
		return
	}
	p.endpointPingMap.Store(peerID, p.smoothEndpointPing(peerID, ms))
}

func (p *pingProber) storeVirtAddrPing(addr string, ms uint32) {
	if p.virtAddrPingMap == nil || addr == "" {
		return
	}
	p.virtAddrPingMap.Store(addr, p.smoothVirtAddrPing(addr, ms))
}

func clampPingMs(ms uint32) uint32 {
	if ms == 0 {
		ms = 1
	}
	if ms < pingSmoothMinMs {
		return pingSmoothMinMs
	}
	if ms > pingSmoothMaxMs {
		return pingSmoothMaxMs
	}
	return ms
}

func bucketPingMs(ms uint32) uint32 {
	if pingSmoothBucketMs == 0 {
		return ms
	}
	b := pingSmoothBucketMs
	// 四舍五入到最近桶
	return ((ms + b/2) / b) * b
}

func (p *pingProber) smoothEndpointPing(peerID uint32, raw uint32) uint32 {
	// 不可达哨兵值：直接上报不可达，但保留历史 EWMA 以便恢复时平滑
	if raw == math.MaxUint32 {
		return math.MaxUint32
	}
	raw = clampPingMs(bucketPingMs(raw))
	v := float64(raw)

	p.pingAggMu.Lock()
	defer p.pingAggMu.Unlock()

	if p.endpointPingEWMA == nil {
		p.endpointPingEWMA = make(map[uint32]float64, 64)
	}
	old, ok := p.endpointPingEWMA[peerID]
	if !ok || old <= 0 {
		p.endpointPingEWMA[peerID] = v
		return raw
	}
	ema := pingSmoothAlpha*v + (1.0-pingSmoothAlpha)*old
	p.endpointPingEWMA[peerID] = ema
	ms := uint32(math.Round(ema))
	ms = clampPingMs(bucketPingMs(ms))
	return ms
}

func (p *pingProber) smoothVirtAddrPing(addr string, raw uint32) uint32 {
	if raw == math.MaxUint32 {
		return math.MaxUint32
	}
	raw = clampPingMs(bucketPingMs(raw))
	v := float64(raw)

	p.pingAggMu.Lock()
	defer p.pingAggMu.Unlock()

	if p.virtAddrPingEWMA == nil {
		p.virtAddrPingEWMA = make(map[string]float64, 64)
	}
	old, ok := p.virtAddrPingEWMA[addr]
	if !ok || old <= 0 {
		p.virtAddrPingEWMA[addr] = v
		return raw
	}
	ema := pingSmoothAlpha*v + (1.0-pingSmoothAlpha)*old
	p.virtAddrPingEWMA[addr] = ema
	ms := uint32(math.Round(ema))
	ms = clampPingMs(bucketPingMs(ms))
	return ms
}

// collectEndpointPingTargets 收集所有“可能直连”的节点 endpoint（高内聚：只关注 ping 需要的目标集合）。
//
// 优先级：
// 1) adjs[localID] 中 link.to_endpoint（显式链路可指定 endpoint）
// 2) peers 中的 peer.endpoint（兜底：已下发 peer config 的 endpoint）
//
// 注意：当前 runtimeInfo.ping_map 的 key 只有 wireguardId，因此这里对同一 peerID 只保留一个 endpoint。
func collectEndpointPingTargets(ifceConfig *defs.WireGuardConfig) map[uint32]*pb.Endpoint {
	if ifceConfig == nil {
		return nil
	}

	targets := make(map[uint32]*pb.Endpoint, 32)

	// 1) 从 adj 图里拿：本节点（ifceConfig.Id）可直连的边的目标 endpoint
	localID := ifceConfig.GetId()
	if localID != 0 {
		if adjs := ifceConfig.GetAdjs(); adjs != nil {
			if links, ok := adjs[localID]; ok && links != nil {
				for _, l := range links.GetLinks() {
					toID := l.GetToWireguardId()
					if toID == 0 || toID == localID {
						continue
					}
					if l.GetToEndpoint() == nil {
						continue
					}
					// 显式链路优先：直接覆盖
					targets[toID] = l.GetToEndpoint()
				}
			}
		}
	}

	// 2) 从 peers 列表兜底补齐
	for _, peer := range ifceConfig.GetPeers() {
		if peer == nil {
			continue
		}
		peerID := peer.GetId()
		if peerID == 0 || peerID == localID {
			continue
		}
		if _, exists := targets[peerID]; exists {
			continue
		}
		if peer.GetEndpoint() == nil {
			continue
		}
		targets[peerID] = peer.GetEndpoint()
	}

	return targets
}

func endpointICMPHost(ep *pb.Endpoint) string {
	if ep == nil {
		return ""
	}

	// 优先使用 Host（兼容老数据），并剥离可能的端口。
	if ep.GetHost() != "" {
		if host, _, err := net.SplitHostPort(ep.GetHost()); err == nil && host != "" {
			return host
		}
		return ep.GetHost()
	}

	// 兜底：从 Uri 提取 hostname
	if ep.GetUri() != "" {
		u, err := url.Parse(ep.GetUri())
		if err == nil {
			if hn := u.Hostname(); hn != "" {
				return hn
			}
		}
	}

	return ""
}

func endpointTCPTarget(ep *pb.Endpoint) (string, error) {
	if ep == nil {
		return "", errors.New("nil endpoint")
	}

	// 优先使用 Uri（ws/wss 场景更准确）
	if ep.GetUri() != "" {
		u, err := url.Parse(ep.GetUri())
		if err != nil {
			return "", errors.Join(fmt.Errorf("parse uri '%s'", ep.GetUri()), err)
		}
		if u.Host == "" {
			return "", fmt.Errorf("empty host in uri '%s'", ep.GetUri())
		}
		if u.Port() != "" {
			return u.Host, nil // 已含端口
		}
		port := defaultPortForScheme(u.Scheme)
		if port == 0 && ep.GetPort() != 0 {
			port = ep.GetPort()
		}
		if port == 0 {
			return "", fmt.Errorf("missing port for uri '%s'", ep.GetUri())
		}
		return net.JoinHostPort(u.Hostname(), strconv.FormatUint(uint64(port), 10)), nil
	}

	host := strings.TrimSpace(ep.GetHost())
	if host == "" {
		return "", errors.New("empty endpoint host")
	}

	// host 已经带端口
	if _, _, err := net.SplitHostPort(host); err == nil {
		return host, nil
	}

	port := ep.GetPort()
	if port == 0 {
		// ws 类型未显式配置端口时，默认按 ws=80 处理
		port = 80
	}
	return net.JoinHostPort(host, strconv.FormatUint(uint64(port), 10)), nil
}

func defaultPortForScheme(scheme string) uint32 {
	switch strings.ToLower(scheme) {
	case "ws", "http":
		return 80
	case "wss", "https":
		return 443
	default:
		return 0
	}
}

func tcpPingAvg(addr string, count int, timeout time.Duration) (time.Duration, error) {
	if count <= 0 {
		return 0, errors.New("invalid count")
	}
	if timeout <= 0 {
		return 0, errors.New("invalid timeout")
	}

	var (
		ok    int
		sum   time.Duration
		dial  = &net.Dialer{Timeout: timeout}
		sleep = 100 * time.Millisecond
	)

	for i := 0; i < count; i++ {
		start := time.Now()
		conn, err := dial.Dial("tcp", addr)
		if err == nil {
			_ = conn.Close()
			sum += time.Since(start)
			ok++
		}
		// 轻微抖动，避免瞬时突刺；保持逻辑简单，不引入全局 rate limiter。
		if i != count-1 {
			time.Sleep(sleep)
		}
	}

	if ok == 0 {
		return 0, fmt.Errorf("all tcp probes failed for %s", addr)
	}
	return sum / time.Duration(ok), nil
}
