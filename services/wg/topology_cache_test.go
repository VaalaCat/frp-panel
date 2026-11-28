package wg

import (
	"github.com/VaalaCat/frp-panel/pb"
	"math"
	"strconv"
	"testing"
)

// GetLatencyMs 的两路来源(endpoint 探测 / virtAddr 探测)必须对称:任何一路明确探测到
// 不可达哨兵都要让整条边判死,不能因为另一路恰好没有采样就把死讯吞掉。
//
// 回归背景:原实现把 endpoint 当作必需来源——endpoint 无采样时直接 return (0,false),
// virtAddr 的哨兵永远读不到。下游 usedEdgesAlive 又把 ok=false 解释为"探测缺失≠死",
// 于是隧道已断的边被判定存活,冷却期内不重算,多跳故障切换永不触发。这在 UDP 被封
// (endpoint 探测拿不到采样、隧道走 WS)的场景下是必然路径,正是 spec 的核心场景。
func TestGetLatencyMs_TwoSourcesSymmetric(t *testing.T) {
	const unreachable = uint32(math.MaxUint32)

	cases := []struct {
		name     string
		endpoint map[uint32]uint32
		virt     map[uint32]uint32
		wantOK   bool
		wantLat  uint32
	}{
		{
			name:   "endpoint 无采样 + virt 判死 -> 整体判死(核心回归)",
			virt:   map[uint32]uint32{3: unreachable},
			wantOK: true, wantLat: unreachable,
		},
		{
			name:     "endpoint 判死 + virt 无采样 -> 整体判死",
			endpoint: map[uint32]uint32{3: unreachable},
			wantOK:   true, wantLat: unreachable,
		},
		{
			name:     "endpoint 判死 + virt 正常 -> 整体判死(不被平均稀释)",
			endpoint: map[uint32]uint32{3: unreachable},
			virt:     map[uint32]uint32{3: 9},
			wantOK:   true, wantLat: unreachable,
		},
		{
			name:   "两路都无采样 -> 探测缺失,不判死",
			wantOK: false, wantLat: 0,
		},
		{
			name:     "仅 endpoint 有采样 -> 用 endpoint",
			endpoint: map[uint32]uint32{3: 20},
			wantOK:   true, wantLat: 20,
		},
		{
			name:   "仅 virt 有采样 -> 用 virt(不再被 endpoint 缺失吞掉)",
			virt:   map[uint32]uint32{3: 30},
			wantOK: true, wantLat: 30,
		},
		{
			name:     "两路都有采样 -> 取均值",
			endpoint: map[uint32]uint32{3: 10},
			virt:     map[uint32]uint32{3: 30},
			wantOK:   true, wantLat: 20,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := NewNetworkTopologyCache()
			c.SetRuntimeInfo(2, makeRuntimeInfo(tc.endpoint, tc.virt))

			lat, ok := c.GetLatencyMs(2, 3)
			if ok != tc.wantOK {
				t.Fatalf("ok = %v, want %v (lat=%d)", ok, tc.wantOK, lat)
			}
			if ok && lat != tc.wantLat {
				t.Fatalf("lat = %d, want %d", lat, tc.wantLat)
			}
		})
	}
}

// 防御性:探测已不再产生不可达哨兵(判死改由握手年龄权威判定),但若延迟缓存里出现哨兵,
// usedEdgesAlive 仍必须把它当死链打破冷却——保留这条兜底路径不留隐患。idToPeer 传 nil:
// 本例走的是哨兵路径而非握手路径。
func TestUsedEdgesAlive_UnreachableSentinelDefensive(t *testing.T) {
	c := NewNetworkTopologyCache()
	c.SetRuntimeInfo(2, makeRuntimeInfo(nil, map[uint32]uint32{3: math.MaxUint32}))
	c.SetRuntimeInfo(3, makeRuntimeInfo(nil, map[uint32]uint32{2: math.MaxUint32}))

	pol := DefaultRoutingPolicy(nil, c, nil)
	used := map[EdgeKey]struct{}{NormalizeEdgeKey(2, 3): {}}
	if usedEdgesAlive(used, nil, pol) {
		t.Fatal("缓存里的不可达哨兵却判定存活 -> 冷却复用 -> 永不重算")
	}
}

// makeRuntimeInfo 构造最小 runtimeInfo：endpoint 延迟(PingMap: toWGID->ms)与
// 虚拟地址延迟(VirtAddrPingMap: virt->ms 配套 PeerVirtAddrMap: virt->toWGID)。
func makeRuntimeInfo(endpoint map[uint32]uint32, virt map[uint32]uint32) *pb.WGDeviceRuntimeInfo {
	info := &pb.WGDeviceRuntimeInfo{
		PingMap:         map[uint32]uint32{},
		VirtAddrPingMap: map[string]uint32{},
		PeerVirtAddrMap: map[string]uint32{},
	}
	for to, ms := range endpoint {
		info.PingMap[to] = ms
	}
	for to, ms := range virt {
		key := "10.0.0." + strconv.Itoa(int(to)) // 该 to 的虚拟地址占位，两张表配套
		info.VirtAddrPingMap[key] = ms
		info.PeerVirtAddrMap[key] = to
	}
	return info
}

// 核心缺陷：endpoint 不可达(MaxUint32)、virtAddr 正常(9ms)，合并结果必须仍判不可达，
// 不能因 uint32 溢出回绕算成低延迟边。
func TestGetLatencyMs_UnreachableEndpointNoOverflow(t *testing.T) {
	c := NewNetworkTopologyCache()
	c.SetRuntimeInfo(1, makeRuntimeInfo(
		map[uint32]uint32{2: math.MaxUint32}, // endpoint 1->2 不可达
		map[uint32]uint32{2: 9},              // virtAddr 1->2 9ms
	))
	got, ok := c.GetLatencyMs(1, 2)
	if !ok {
		t.Fatalf("expected ok=true")
	}
	if !isUnreachableLatency(got) {
		t.Fatalf("unreachable endpoint must stay unreachable, got %d (overflow bug averaged it low)", got)
	}
}

// 成功路径：两路都正常 → 取平均。
func TestGetLatencyMs_BothReachableAverages(t *testing.T) {
	c := NewNetworkTopologyCache()
	c.SetRuntimeInfo(1, makeRuntimeInfo(
		map[uint32]uint32{2: 20},
		map[uint32]uint32{2: 10},
	))
	if got, ok := c.GetLatencyMs(1, 2); !ok || got != 15 {
		t.Fatalf("want (15,true), got (%d,%v)", got, ok)
	}
}

// 边界：只有 endpoint 一路（无 virtAddr 数据）→ 原样返回 endpoint 延迟。
func TestGetLatencyMs_EndpointOnly(t *testing.T) {
	c := NewNetworkTopologyCache()
	c.SetRuntimeInfo(1, makeRuntimeInfo(
		map[uint32]uint32{2: 33},
		map[uint32]uint32{},
	))
	if got, ok := c.GetLatencyMs(1, 2); !ok || got != 33 {
		t.Fatalf("want (33,true), got (%d,%v)", got, ok)
	}
}

// 边界：virtAddr 不可达、endpoint 正常 → 也判不可达（D1：任一路哨兵即不可达）。
func TestGetLatencyMs_UnreachableVirtAddr(t *testing.T) {
	c := NewNetworkTopologyCache()
	c.SetRuntimeInfo(1, makeRuntimeInfo(
		map[uint32]uint32{2: 12},
		map[uint32]uint32{2: math.MaxUint32},
	))
	if got, ok := c.GetLatencyMs(1, 2); !ok || !isUnreachableLatency(got) {
		t.Fatalf("unreachable virt addr must make edge unreachable, got (%d,%v)", got, ok)
	}
}
