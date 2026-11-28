//go:build !windows

package wg

import (
	"testing"
	"time"

	"github.com/VaalaCat/frp-panel/pb"
	"github.com/samber/lo"
)

func TestGetRelayCapable_DefaultTrueWhenUnknown(t *testing.T) {
	c := NewNetworkTopologyCache()
	if !c.GetRelayCapable(1) { // 无 runtimeInfo
		t.Fatalf("unknown node must default to capable")
	}
	c.SetRuntimeInfo(2, &pb.WGDeviceRuntimeInfo{}) // 老版本：字段 absent
	if !c.GetRelayCapable(2) {
		t.Fatalf("absent field must default to capable")
	}
	c.SetRuntimeInfo(3, &pb.WGDeviceRuntimeInfo{RelayCapable: lo.ToPtr(false)})
	if c.GetRelayCapable(3) {
		t.Fatalf("explicit false must be false")
	}
}

func TestGetPeerRates_DiffBetweenSamples(t *testing.T) {
	c := NewNetworkTopologyCache()
	mk := func(tx, rx uint64) *pb.WGDeviceRuntimeInfo {
		return &pb.WGDeviceRuntimeInfo{Peers: []*pb.WGPeerRuntimeInfo{{PublicKey: "pk1", TxBytes: tx, RxBytes: rx}}}
	}
	c.SetRuntimeInfoAt(1, mk(1000, 2000), time.Unix(100, 0))
	c.SetRuntimeInfoAt(1, mk(2000, 4000), time.Unix(110, 0)) // 10s 后 +1000/+2000 字节

	rates := c.GetPeerRates(1)
	r, ok := rates["pk1"]
	if !ok {
		t.Fatalf("pk1 missing")
	}
	if r.TxBps < 799 || r.TxBps > 801 { // 1000B/10s*8 = 800bps
		t.Fatalf("tx bps=%v want 800", r.TxBps)
	}
	if r.RxBps < 1599 || r.RxBps > 1601 {
		t.Fatalf("rx bps=%v want 1600", r.RxBps)
	}
}

func TestGetPeerRates_SingleSampleEmpty(t *testing.T) {
	c := NewNetworkTopologyCache()
	c.SetRuntimeInfoAt(1, &pb.WGDeviceRuntimeInfo{Peers: []*pb.WGPeerRuntimeInfo{{PublicKey: "pk1", TxBytes: 1}}}, time.Unix(100, 0))
	if len(c.GetPeerRates(1)) != 0 {
		t.Fatalf("single sample must yield empty rates")
	}
}

func TestGetPeerRates_CounterResetYieldsZero(t *testing.T) {
	// 边界：client 重启计数回绕（new < old）时速率按 0 处理，不出现负数/巨值
	c := NewNetworkTopologyCache()
	mk := func(tx uint64) *pb.WGDeviceRuntimeInfo {
		return &pb.WGDeviceRuntimeInfo{Peers: []*pb.WGPeerRuntimeInfo{{PublicKey: "pk1", TxBytes: tx}}}
	}
	c.SetRuntimeInfoAt(1, mk(5000), time.Unix(100, 0))
	c.SetRuntimeInfoAt(1, mk(10), time.Unix(110, 0))
	if r := c.GetPeerRates(1)["pk1"]; r.TxBps != 0 {
		t.Fatalf("counter reset must give 0, got %v", r.TxBps)
	}
}

func TestSamplesRingBufferCap(t *testing.T) {
	c := NewNetworkTopologyCache()
	for i := 0; i < 200; i++ {
		c.SetRuntimeInfoAt(1, &pb.WGDeviceRuntimeInfo{}, time.Unix(int64(i), 0))
	}
	if n := c.SampleCount(1); n != 120 {
		t.Fatalf("ring buffer must cap at 120, got %d", n)
	}
}
