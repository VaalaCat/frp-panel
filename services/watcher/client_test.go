package watcher

import (
	"sync"
	"testing"
	"time"
)

// 一个会 panic 的周期任务不得崩掉进程,且不影响其它任务继续跑(决策 D3)
func TestScheduledTaskPanicIsRecovered(t *testing.T) {
	c := NewClient()
	defer c.Stop()

	var mu sync.Mutex
	panicRan, okRan := 0, 0

	if err := c.AddDurationTask(50*time.Millisecond, func(msg string) {
		mu.Lock()
		panicRan++
		mu.Unlock()
		panic("boom: " + msg) // 带参数,验证 recover 包装保留了参数传递
	}, "task-a"); err != nil {
		t.Fatal(err)
	}
	if err := c.AddDurationTask(50*time.Millisecond, func() {
		mu.Lock()
		okRan++
		mu.Unlock()
	}); err != nil {
		t.Fatal(err)
	}

	c.Run()
	time.Sleep(250 * time.Millisecond) // 若 panic 未被 recover,这里进程直接崩溃,测试进程死亡

	mu.Lock()
	defer mu.Unlock()
	if panicRan == 0 {
		t.Fatal("panicking task never ran")
	}
	if okRan == 0 {
		t.Fatal("sibling task never ran — panic likely tore down the scheduler")
	}
}

// 边界:无参数任务不 panic 正常执行;wrapTaskWithRecover 对 nil parameters 安全
func TestWrapTaskWithRecoverNoParams(t *testing.T) {
	ran := false
	wrapped := wrapTaskWithRecover(func() { ran = true }, nil)
	wrapped()
	if !ran {
		t.Fatal("wrapped no-arg task did not run")
	}
}

// 边界:panic 被吞掉后 wrapped() 正常返回(不再向上抛)
func TestWrapTaskWithRecoverSwallowsPanic(t *testing.T) {
	wrapped := wrapTaskWithRecover(func() { panic("x") }, nil)
	wrapped() // 不 panic 即通过;若未 recover 本行会让测试崩溃
}
