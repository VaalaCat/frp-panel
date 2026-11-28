package wg

import (
	"sync/atomic"
	"testing"
	"time"
)

func TestNotifier_DebouncesPerNetwork(t *testing.T) {
	var fired atomic.Int32
	n := NewNetworkChangeNotifier(50 * time.Millisecond)
	n.sendFn = func(networkID uint) { fired.Add(1) } // 测试注入，绕过真实 RPC

	for i := 0; i < 10; i++ {
		n.Notify(nil, 1) // 50ms 窗口内多次触发
	}
	time.Sleep(120 * time.Millisecond)
	if got := fired.Load(); got != 1 {
		t.Fatalf("debounce failed: fired %d times, want 1", got)
	}
}

func TestNotifier_DifferentNetworksIndependent(t *testing.T) {
	var fired atomic.Int32
	n := NewNetworkChangeNotifier(50 * time.Millisecond)
	n.sendFn = func(networkID uint) { fired.Add(1) }

	n.Notify(nil, 1)
	n.Notify(nil, 2)
	time.Sleep(120 * time.Millisecond)
	if got := fired.Load(); got != 2 {
		t.Fatalf("networks must debounce independently, fired %d", got)
	}
}

func TestNotifier_SecondWindowFiresAgain(t *testing.T) {
	var fired atomic.Int32
	n := NewNetworkChangeNotifier(30 * time.Millisecond)
	n.sendFn = func(networkID uint) { fired.Add(1) }

	n.Notify(nil, 1)
	time.Sleep(80 * time.Millisecond)
	n.Notify(nil, 1)
	time.Sleep(80 * time.Millisecond)
	if got := fired.Load(); got != 2 {
		t.Fatalf("want 2 fires across windows, got %d", got)
	}
}
