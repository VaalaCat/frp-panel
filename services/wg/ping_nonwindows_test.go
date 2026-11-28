//go:build !windows

package wg

import (
	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/pb"
	probing "github.com/prometheus-community/pro-bing"
	"github.com/sirupsen/logrus"
	"github.com/sourcegraph/conc"
	"io"
	"math"
	"testing"
	"time"

	"github.com/VaalaCat/frp-panel/utils"
)

func newPingTestWG() *pingProber {
	return &pingProber{
		endpointPingMap:  &utils.SyncMap[uint32, uint32]{},
		virtAddrPingMap:  &utils.SyncMap[string, uint32]{},
		endpointPingEWMA: make(map[uint32]float64),
		virtAddrPingEWMA: make(map[string]float64),
	}
}

// behavior change: 探测(endpoint / virt)只做延迟采样,不再单独判死。失败一律 keep-last——
// 保留上次平滑值,永不写不可达哨兵。判死改由传输无关的握手年龄权威判定(见 planner
// edgeHandshakeDead),因为 virt(TCP)探测探不到 udp-only 的 kernel 节点、endpoint(ICMP)
// 依赖权限且打的是物理地址,两者都不是可靠的隧道存活信号。

func TestRecordPingFailure_KeepsLastValueNoSentinel(t *testing.T) {
	w := newPingTestWG()
	w.recordEndpointPingSuccess(1, 50)
	for i := 0; i < 5; i++ { // 远超旧阈值 3
		w.recordEndpointPingFailure(1)
	}
	got, ok := w.endpointPingMap.Load(1)
	if !ok {
		t.Fatal("last value must be kept")
	}
	if got == math.MaxUint32 {
		t.Fatalf("endpoint 探测失败不得再写不可达哨兵, got=%v", got)
	}
}

func TestRecordVirtPingFailure_KeepsLastValueNoSentinel(t *testing.T) {
	w := newPingTestWG()
	w.recordVirtAddrPingSuccess("10.0.0.3", 20)
	for i := 0; i < 5; i++ {
		w.recordVirtAddrPingFailure("10.0.0.3")
	}
	got, ok := w.virtAddrPingMap.Load("10.0.0.3")
	if !ok {
		t.Fatal("last value must be kept")
	}
	if got == math.MaxUint32 {
		t.Fatalf("virt 探测失败不得写不可达哨兵(会孤立 kernel 节点), got=%v", got)
	}
}

// 从未成功过的 peer,探测失败也不建立任何采样(更不会是哨兵):无数据即"未知",
// 交给握手判定,而不是被探测判死。
func TestRecordPingFailure_NoPriorValueStaysAbsent(t *testing.T) {
	w := newPingTestWG()
	for i := 0; i < 5; i++ {
		w.recordEndpointPingFailure(7)
	}
	if got, ok := w.endpointPingMap.Load(7); ok {
		t.Fatalf("从未成功的 peer 不应因失败而产生采样, got=%v", got)
	}
}

// 成功即刷新采样(快恢复)。
func TestRecordPingSuccess_UpdatesSample(t *testing.T) {
	w := newPingTestWG()
	for i := 0; i < 5; i++ {
		w.recordEndpointPingFailure(1)
	}
	w.recordEndpointPingSuccess(1, 40)
	if got, ok := w.endpointPingMap.Load(1); !ok || got == math.MaxUint32 {
		t.Fatalf("success 后必须有正常采样, got=%v ok=%v", got, ok)
	}
}

func TestVirtualPing_SamplesUDPOnlyPeerWithoutTCPListener(t *testing.T) {
	probe, err := probing.NewPinger("127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	probe.Count = 1
	probe.Timeout = time.Second
	if err := probe.Run(); err != nil {
		t.Skipf("ICMP unavailable in test environment: %v", err)
	}
	if probe.Statistics().PacketsRecv == 0 {
		t.Skip("loopback ICMP unavailable in test environment")
	}
	p := newPingTestWG()
	logger := logrus.New()
	logger.SetOutput(io.Discard)
	var tasks conc.WaitGroup
	p.scheduleVirtualAddrPings(logrus.NewEntry(logger), &defs.WireGuardConfig{WireGuardConfig: &pb.WireGuardConfig{Peers: []*pb.WireGuardPeerConfig{{Id: 1, VirtualIp: "127.0.0.1", AllowedIps: []string{"127.0.0.1/32"}}}}}, &tasks)
	tasks.Wait()
	if latency, ok := p.virtAddrPingMap.Load("127.0.0.1"); !ok || latency == 0 {
		t.Fatal("UDP-only peer must yield virtual latency without a TCP listener")
	}
}
