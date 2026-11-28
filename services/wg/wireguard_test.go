//go:build !windows
// +build !windows

package wg

import (
	"math"
	"sync"
	"testing"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/wg/multibind"
	"github.com/VaalaCat/frp-panel/services/wg/transport/ws"
	"github.com/VaalaCat/frp-panel/utils"
	"github.com/sirupsen/logrus"
	"golang.zx2c4.com/wireguard/device"
)

// TestGetIfceConfigDiagnosePathRace 是 Task 16 code review 发现的回归探针：
// biz/client/wg_diagnose.go 的 diagnosePath 通过 svc.GetIfceConfig() 拿到 *defs.WireGuardConfig
// 后脱离锁遍历 cfg.GetPeers()/AllowedIps，而 AddPeer/RemovePeer/UpdatePeer/PatchPeers 都在
// w.Lock() 内整体替换 w.ifce.Peers。修复前 GetIfceConfig 只在 RLock 内返回 w.ifce 活指针，随后
// cfg.GetPeers() 这一步的字段读取完全无锁，与写者的 w.ifce.Peers = newPeers 构成 data race，
// 和 Task 9 修复的 pingProber 活指针读（wireguard.go:189-203 的 snapshotIfceConfig）是同一类
// 问题；这里把同样的锁内 proto.Clone 快照策略收敛进 GetIfceConfig 本身。
//
// 写者直接在 w.Lock() 下整体替换 w.ifce.Peers（模拟 PatchPeers/AddPeer 的落盘步骤，参照
// 此处写者的写法，避免真实 wgDevice/root 依赖）；读者调用真实的
// GetIfceConfig()，然后像 diagnosePath 一样遍历 Peers 和每个 peer 的 AllowedIps。
func TestGetIfceConfigDiagnosePathRace(t *testing.T) {
	w := &wireGuard{
		ifce: &defs.WireGuardConfig{WireGuardConfig: &pb.WireGuardConfig{
			Id:            1,
			InterfaceName: "frpp-race1",
		}},
	}

	const iterations = 1000
	var wg sync.WaitGroup
	stop := make(chan struct{})
	wg.Add(2)

	go func() { // 写者：模拟 AddPeer/PatchPeers 整体替换 Peers
		defer wg.Done()
		for i := 0; i < iterations; i++ {
			w.Lock()
			w.ifce.Peers = []*pb.WireGuardPeerConfig{{
				Id:         uint32(i),
				AgentId:    "peer",
				PublicKey:  "k",
				VirtualIp:  "10.0.0.2",
				AllowedIps: []string{"10.0.0.2/32"},
			}}
			w.Unlock()
		}
		close(stop)
	}()

	go func() { // 读者：模拟 diagnosePath
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
			}
			cfg, err := w.GetIfceConfig()
			if err != nil {
				t.Errorf("GetIfceConfig: %v", err)
				return
			}
			for _, p := range cfg.GetPeers() {
				for range p.GetAllowedIps() {
					// 遍历触发对 Peers 底层数据的读取，模拟 diagnosePath 的最长前缀匹配循环
				}
			}
		}
	}()

	wg.Wait()
}

func TestFillTransportRuntimeInfo(t *testing.T) {
	info := &pb.WGDeviceRuntimeInfo{
		Peers: []*pb.WGPeerRuntimeInfo{
			{PublicKey: "a", Endpoint: "1.2.3.4:51820"},
			{PublicKey: "b", Endpoint: "ws://5.6.7.8:8080/api/x"},
			{PublicKey: "c", Endpoint: ""},
		},
	}
	mb := map[string]multibind.TransportStats{
		"udp": {TxPackets: 10, RxPackets: 20},
		"ws":  {TxPackets: 1, RxPackets: 2},
	}
	wsStats := &ws.Stats{Reconnects: 3, DialFailures: 4, RxBlockedNanos: 5}
	relay := RelayCapability{IPv4Capable: true, IPv6Capable: false}

	fillTransportRuntimeInfo(info, mb, wsStats, relay)

	if !info.GetRelayCapable() || info.RelayCapable == nil {
		t.Fatalf("relay_capable must be set true with presence")
	}
	if info.GetTransportStats()["udp"].GetTxPackets() != 10 {
		t.Fatalf("udp stats missing")
	}
	if info.GetTransportStats()["ws"].GetReconnects() != 3 || info.GetTransportStats()["ws"].GetRxBlockedNanos() != 5 {
		t.Fatalf("ws detailed stats not merged")
	}
	if info.Peers[0].GetActiveTransport() != "udp" || info.Peers[1].GetActiveTransport() != "ws" {
		t.Fatalf("active transport wrong: %v / %v", info.Peers[0].GetActiveTransport(), info.Peers[1].GetActiveTransport())
	}
	if info.Peers[2].GetActiveTransport() != "" {
		t.Fatalf("no-endpoint peer must stay unknown, got %q", info.Peers[2].GetActiveTransport())
	}
}

func TestFillTransportRuntimeInfo_WebSocketPoolStats(t *testing.T) {
	info := &pb.WGDeviceRuntimeInfo{}
	want := &ws.Stats{
		ActivePeerPools: 7, PriorityConns: 3, DataConns: 12, QueuedBytes: 1 << 34,
		QueueDroppedPackets: 1 << 35, QueueDroppedBytes: 1 << 36,
		AuthFailures: 1 << 37, SessionReplacements: 1 << 38, LaneReconnects: 1 << 39,
	}

	fillTransportRuntimeInfo(info, nil, want, RelayCapability{})
	got := info.GetTransportStats()["ws"]
	if got == nil {
		t.Fatal("ws stats entry missing")
	}
	if got.GetActivePeerPools() != want.ActivePeerPools || got.GetPriorityConns() != want.PriorityConns || got.GetDataConns() != want.DataConns ||
		got.GetQueuedBytes() != want.QueuedBytes || got.GetQueueDroppedPackets() != want.QueueDroppedPackets || got.GetQueueDroppedBytes() != want.QueueDroppedBytes ||
		got.GetAuthFailures() != want.AuthFailures || got.GetSessionReplacements() != want.SessionReplacements || got.GetLaneReconnects() != want.LaneReconnects {
		t.Fatalf("websocket pool stats not mapped without truncation: got %+v want %+v", got, want)
	}
	if got.GetQueuedBytes() <= math.MaxUint32 || got.GetLaneReconnects() <= math.MaxUint32 {
		t.Fatal("test counters must exercise uint64 range")
	}
}

func TestFillTransportRuntimeInfo_NilAndZeroWebSocketStats(t *testing.T) {
	t.Run("nil does not create entry", func(t *testing.T) {
		info := &pb.WGDeviceRuntimeInfo{}
		fillTransportRuntimeInfo(info, nil, nil, RelayCapability{})
		if _, ok := info.GetTransportStats()["ws"]; ok {
			t.Fatal("nil websocket stats created a synthetic entry")
		}
	})

	t.Run("zero remains observable", func(t *testing.T) {
		info := &pb.WGDeviceRuntimeInfo{}
		fillTransportRuntimeInfo(info, nil, &ws.Stats{}, RelayCapability{})
		if got, ok := info.GetTransportStats()["ws"]; !ok || got == nil {
			t.Fatal("explicit zero websocket stats entry was discarded")
		}
	})
}

func TestFillTransportRuntimeInfo_NotCapableWithReason(t *testing.T) {
	info := &pb.WGDeviceRuntimeInfo{}
	fillTransportRuntimeInfo(info, nil, nil, RelayCapability{IPv4Capable: false, Reason: "write denied"})
	if info.GetRelayCapable() {
		t.Fatalf("expect not capable")
	}
	if info.GetRelayIncapableReason() != "write denied" {
		t.Fatalf("reason not filled")
	}
}

// TestWireGuardPatchPeersUpdateAdjsRace 是发现 1（embedded carry-forward 存量）的回归探针。
// embedded PatchPeers 此前（wireguard.go:326/:335）对 w.ifce 的 oldPeers 读取与
// mergeConnectablePeersFromAdj 调用完全无锁（比 kernel 侧的短 RLock IIFE 还要彻底），与
// UpdateAdjs 在 w.Lock() 内对 w.ifce.Adjs 的写构成 data race。
//
// 不需要真实可用的 wgDevice，但需要一个非 nil 占位指针：Task 4 给 PatchPeers 加了头部
// nil-device 防护（问题 6b），wgDevice == nil 会在触碰 w.ifce 之前直接返回 error，绕过本测试
// 想覆盖的锁路径。用 &device.Device{} 这个零值占位符满足 non-nil 检查即可——两个 goroutine
// 仍都保持"空 diff"（w.ifce.Peers 全程为空、adjs 引用的 peer id 既不在 desired 也不在
// peerDirectory 中），PatchPeers/ensureConnectablePeersLocked 都会在真正调用
// w.wgDevice.IpcSet 之前提前 return，因此占位符从不会被真正调用，无需真实设备/root 权限。
func TestWireGuardPatchPeersUpdateAdjsRace(t *testing.T) {
	w := &wireGuard{
		ifce: &defs.WireGuardConfig{WireGuardConfig: &pb.WireGuardConfig{
			Id:            1,
			InterfaceName: "frpp-race0",
		}},
		peerDirectory:   map[uint32]*pb.WireGuardPeerConfig{},
		preconnectPeers: map[uint32]struct{}{},
		svcLogger:       logrus.NewEntry(logrus.New()),
		wgDevice:        &device.Device{},
	}

	const iterations = 500
	var wg sync.WaitGroup
	wg.Add(2)

	go func() { // 模拟 PatchPeers 的高频调用方
		defer wg.Done()
		for i := 0; i < iterations; i++ {
			if _, err := w.PatchPeers(nil); err != nil {
				t.Errorf("PatchPeers: %v", err)
				return
			}
		}
	}()

	go func() { // 模拟拓扑变化触发的 UpdateAdjs
		defer wg.Done()
		adjs := map[uint32]*pb.WireGuardLinks{
			1: {Links: []*pb.WireGuardLink{{ToWireguardId: 2}}},
		}
		for i := 0; i < iterations; i++ {
			if err := w.UpdateAdjs(adjs); err != nil {
				t.Errorf("UpdateAdjs: %v", err)
				return
			}
		}
	}()

	wg.Wait()
}

// 问题 6b 根因：wgDevice 为 nil（Start 曾失败残留）时 PatchPeers 必须返回 error，
// 绝不 nil-deref panic（否则叠加 gocron 无 recover 会崩进程）。
func newNilDeviceWG() *wireGuard {
	return &wireGuard{
		ifce:            &defs.WireGuardConfig{WireGuardConfig: &pb.WireGuardConfig{}},
		svcLogger:       logrus.NewEntry(logrus.New()),
		wgDevice:        nil,
		peerDirectory:   map[uint32]*pb.WireGuardPeerConfig{},
		preconnectPeers: map[uint32]struct{}{},
	}
}

func TestPatchPeers_NilDeviceReturnsErrorNoPanic(t *testing.T) {
	w := newNilDeviceWG()
	if _, err := w.PatchPeers(nil); err == nil { // 不得 panic
		t.Fatal("expected error when device is nil, got nil")
	}
}

// 边界：带非空 peers 也一样返回 error 而非 panic。
func TestPatchPeers_NilDeviceWithPeersNoPanic(t *testing.T) {
	w := newNilDeviceWG()
	peers := []*defs.WireGuardPeerConfig{{WireGuardPeerConfig: &pb.WireGuardPeerConfig{
		PublicKey: "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
	}}}
	if _, err := w.PatchPeers(peers); err == nil {
		t.Fatal("expected error when device is nil, got nil")
	}
}

// N3 回归：GetWGRuntimeInfo 此前对 w.wgDevice 完全没有 nil 守卫（也没加锁），Start 失败
// 回滚（cleanupPartialStartLocked）残留的 wgDevice == nil 对象会被周期上报任务
// （rpc_report_wireguard_runtime_info.go）每轮反复调用到，直接 w.wgDevice.IpcGet() 会
// nil-deref panic（拖垮整个上报周期）。镜像 PatchPeers 已有的守卫（上面两个测试）。
func TestGetWGRuntimeInfo_NilDeviceReturnsErrorNoPanic(t *testing.T) {
	w := newNilDeviceWG()
	if _, err := w.GetWGRuntimeInfo(); err == nil { // 不得 panic
		t.Fatal("expected error when device is nil, got nil")
	}
}

// 只测锁语义：并发读 snapshot 与写 w.ifce.Peers 不产生 race。
// 不初始化 wgDevice，因此调用内部快照方法而非完整 GetWGRuntimeInfo。
func TestRuntimeInfoSnapshot_NoRaceWithPeerMutation(t *testing.T) {
	w := &wireGuard{
		ifce: &defs.WireGuardConfig{WireGuardConfig: &pb.WireGuardConfig{InterfaceName: "t0"}},
		pingProber: &pingProber{
			endpointPingMap: &utils.SyncMap[uint32, uint32]{},
			virtAddrPingMap: &utils.SyncMap[string, uint32]{},
		},
	}

	var wg sync.WaitGroup
	stop := make(chan struct{})
	wg.Add(2)
	go func() { // 写者：模拟 PatchPeers 改写 Peers
		defer wg.Done()
		for i := 0; i < 1000; i++ {
			w.Lock()
			w.ifce.Peers = []*pb.WireGuardPeerConfig{{Id: uint32(i), PublicKey: "k"}}
			w.Unlock()
		}
		close(stop)
	}()
	go func() { // 读者：快照
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
				_ = w.snapshotParsedPeers()
			}
		}
	}()
	wg.Wait()
}
