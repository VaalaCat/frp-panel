package wg

import (
	"math"
	"testing"
)

// 分桶必须发生在限幅之前：先 clamp 到 [1,1500] 再四舍五入到 5ms 桶，会把 clamp 刚保住的
// 下限重新打回 0（(1+2)/5*5 = 0），于是同机房/容器/局域网这类 ≤2ms 的链路延迟一律记成 0。
// 0 既与"无采样"在语义上混淆，又会让 smoothEndpointPing 的 `old <= 0` 恒真，
// 使这些链路的 EWMA 平滑永久失效。
func TestPingSmoothing_SubBucketLatencyKeepsFloor(t *testing.T) {
	for _, raw := range []uint32{0, 1, 2} {
		if got := clampPingMs(bucketPingMs(raw)); got < pingSmoothMinMs {
			t.Errorf("raw=%dms -> %d, want >= %d: 低延迟链路不能被记成 0",
				raw, got, pingSmoothMinMs)
		}
	}
}

// 平滑后的采样值同样不得跌破下限，否则 EWMA 状态里存 0，`old <= 0` 恒真。
func TestSmoothEndpointPing_NeverReturnsZero(t *testing.T) {
	p := newPingTestWG()
	for i := 0; i < 5; i++ {
		if got := p.smoothEndpointPing(1, 1); got < pingSmoothMinMs {
			t.Fatalf("sample #%d: smoothEndpointPing(1ms) = %d, want >= %d", i, got, pingSmoothMinMs)
		}
	}
	p2 := newPingTestWG()
	for i := 0; i < 5; i++ {
		if got := p2.smoothVirtAddrPing("10.0.0.9", 2); got < pingSmoothMinMs {
			t.Fatalf("sample #%d: smoothVirtAddrPing(2ms) = %d, want >= %d", i, got, pingSmoothMinMs)
		}
	}
}

// 不可达哨兵必须原样穿过平滑，不能被限幅打成 1500。
func TestSmoothPing_SentinelSurvives(t *testing.T) {
	p := newPingTestWG()
	if got := p.smoothEndpointPing(1, math.MaxUint32); !isUnreachableLatency(got) {
		t.Fatalf("endpoint sentinel = %d, want unreachable", got)
	}
	if got := p.smoothVirtAddrPing("10.0.0.9", math.MaxUint32); !isUnreachableLatency(got) {
		t.Fatalf("virt sentinel = %d, want unreachable", got)
	}
}

// 正常量级的延迟仍然分桶（102ms -> 100ms），限幅不改变既有行为。
func TestPingSmoothing_NormalLatencyStillBucketed(t *testing.T) {
	if got := clampPingMs(bucketPingMs(102)); got != 100 {
		t.Errorf("102ms -> %d, want 100 (5ms 桶)", got)
	}
	if got := clampPingMs(bucketPingMs(9000)); got != pingSmoothMaxMs {
		t.Errorf("9000ms -> %d, want clamp 到 %d", got, pingSmoothMaxMs)
	}
}
