//go:build !windows

package wg

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/sirupsen/logrus"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/utils"
)

func newRestartTestProber() *pingProber {
	return &pingProber{
		endpointPingMap:  &utils.SyncMap[uint32, uint32]{},
		virtAddrPingMap:  &utils.SyncMap[string, uint32]{},
		endpointPingEWMA: make(map[uint32]float64),
		virtAddrPingEWMA: make(map[string]float64),
		getIfceConfig: func() (*defs.WireGuardConfig, error) {
			return nil, errors.New("no config in test")
		},
		log: logrus.NewEntry(logrus.New()),
	}
}

func waitGroupDone(wg *sync.WaitGroup) <-chan struct{} {
	ch := make(chan struct{})
	go func() {
		wg.Wait()
		close(ch)
	}()
	return ch
}

// TestPingProber_Run_RestartDoesNotLeakOldGoroutine 是发现 N1 的回归探针。
//
// 修复前：run(interval) 在每次循环里读结构体字段 p.done；resetRunCtxLocked 在每次 Start
// 时把 p.done 整体重写成新 ctx 的 done。RestartService 复用同一个 wireGuard 对象
// （Stop→Start）时，旧一代仍在跑的 goroutine 下一次读到的就是新 done，永远等不到自己那次
// Stop 的取消信号——每次重启净增一个探测 goroutine，且该字段的并发读写本身就是一个 data
// race（-race 实测见本任务 fix 报告）。
//
// 修复后：done 改成 run() 的函数参数，由调用方（wireguard.go Start：
// go w.pingProber.run(w.ctx.Done(), ReportInterval)）在起 goroutine 时按值传入，天然只
// 绑定发起这次调用的那一代，不再共享可变状态。
//
// 本测试让同一个 *pingProber（镜像 wireGuard 对象被 RestartService 复用）先后两次调用
// run()，模拟一次重启：验证老一代在自己的 done 关闭后确实退出，且完全不受新一代 done
// 的影响（新一代此时应仍然存活）。
func TestPingProber_Run_RestartDoesNotLeakOldGoroutine(t *testing.T) {
	p := newRestartTestProber()

	// 第一代：模拟首次 Start。
	doneA := make(chan struct{})
	var wgA sync.WaitGroup
	wgA.Add(1)
	go func() {
		defer wgA.Done()
		p.run(doneA, time.Millisecond)
	}()
	time.Sleep(20 * time.Millisecond) // 让第一代先跑几轮，确认它已经在跑

	// 第二代：模拟 RestartService 里的 Stop→Start，resetRunCtxLocked 重建出新 ctx，
	// Start 用新 ctx.Done() 起第二代 run。
	doneB := make(chan struct{})
	var wgB sync.WaitGroup
	wgB.Add(1)
	go func() {
		defer wgB.Done()
		p.run(doneB, time.Millisecond)
	}()
	time.Sleep(20 * time.Millisecond)

	// 模拟 Stop() 对旧一代 ctx 的 cancel：只关旧一代的 done。
	close(doneA)

	select {
	case <-waitGroupDone(&wgA):
	case <-time.After(2 * time.Second):
		t.Fatal("old-generation prober.run did not exit after its own done was closed — restart leaked a goroutine")
	}

	// 新一代必须完全不受老一代 done 关闭的影响，此时（doneB 未关闭）应仍然存活。
	select {
	case <-waitGroupDone(&wgB):
		t.Fatal("new-generation prober.run must not exit before its own done is closed")
	case <-time.After(50 * time.Millisecond):
	}

	close(doneB)
	select {
	case <-waitGroupDone(&wgB):
	case <-time.After(2 * time.Second):
		t.Fatal("new-generation prober.run did not exit after its own done was closed")
	}
}
