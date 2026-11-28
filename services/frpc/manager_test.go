package frpc

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/sourcegraph/conc"
	"github.com/stretchr/testify/require"
)

type clientManagerTestService struct {
	app.FRPClientService
	starts atomic.Int32
	exits  atomic.Int32
}

func TestFRPClientManagerExistingManagement(t *testing.T) {
	c := NewFRPClientManager()
	first, second := &clientManagerTestService{}, &clientManagerTestService{}
	c.Add("one", first)
	c.Add("two", second)
	c.Run(context.Background(), "one")
	c.Run(context.Background(), "two")
	require.Eventually(t, func() bool { return first.starts.Load() == 1 && second.starts.Load() == 1 }, time.Second, time.Millisecond)
	require.Same(t, first, c.Get("one"))
	require.Same(t, second, c.Get("two"))
	replacement := &clientManagerTestService{}
	c.Add("one", replacement)
	require.EqualValues(t, 1, first.exits.Load())
	require.Zero(t, second.exits.Load())
	c.Delete("one")
	require.Nil(t, c.Get("one"))
	require.Same(t, second, c.Get("two"))
	require.Nil(t, c.Get("missing"))
	require.NotPanics(t, func() { c.Stop("missing"); c.Delete("missing") })
	c.StopAll()
	require.EqualValues(t, 1, second.exits.Load())
}

func (h *clientManagerTestService) Run(ctx context.Context) error {
	h.starts.Add(1)
	<-ctx.Done()
	h.exits.Add(1)
	return ctx.Err()
}

func TestFRPClientManagerLifecycle(t *testing.T) {
	c := NewFRPClientManager()
	defer c.DeleteAll()
	for range 30 {
		h := &clientManagerTestService{}
		c.Add("one", h)
		c.Run(context.Background(), "one")
		c.Stop("one")
		state, ok := c.GetRuntimeInfo("one")
		require.True(t, ok)
		require.False(t, state.Running)
		require.Empty(t, state.RunError)
	}
	require.NotPanics(t, func() { c.Run(context.Background(), "missing"); c.Delete("missing") })
}

func TestFRPClientManagerSerializationAndSnapshot(t *testing.T) {
	c := NewFRPClientManager()
	entered, release := make(chan struct{}), make(chan struct{})
	workers := conc.NewWaitGroup()
	workers.Go(func() {
		_ = c.WithClientLock("one", func(i app.FRPClientInstance) error {
			close(entered)
			<-release
			i.RuntimeInfo().AttemptedVersion = 2
			return nil
		})
	})
	<-entered
	other := make(chan struct{})
	workers.Go(func() { c.Add("two", &clientManagerTestService{}); close(other) })
	select {
	case <-other:
	case <-time.After(time.Second):
		t.Fatal("another instance blocked")
	}
	close(release)
	workers.Wait()
	state, ok := c.GetRuntimeInfo("one")
	require.True(t, ok)
	require.EqualValues(t, 2, state.AttemptedVersion)
	state.AttemptedVersion = 99
	again, _ := c.GetRuntimeInfo("one")
	require.EqualValues(t, 2, again.AttemptedVersion)
	require.Error(t, c.WithClientLock("", func(app.FRPClientInstance) error { return nil }))
	expected := errors.New("apply failure")
	require.ErrorIs(t, c.WithClientLock("one", func(app.FRPClientInstance) error { return expected }), expected)
	c.DeleteAll()
	require.Empty(t, c.List())
}

func TestFRPClientManagerConcurrentReplacementAndDeletion(t *testing.T) {
	c := NewFRPClientManager()
	workers := conc.NewWaitGroup()
	for range 20 {
		workers.Go(func() {
			c.Add("one", &clientManagerTestService{})
			c.Run(context.Background(), "one")
			c.Stop("one")
			c.Delete("one")
		})
		workers.Go(func() { c.GetRuntimeInfo("one") })
	}
	workers.Wait()
	c.DeleteAll()
	require.Empty(t, c.List())
}

type delayedExitService struct {
	app.FRPClientService
	entered  chan struct{}
	canceled chan struct{}
	release  chan struct{}
}

func (h *delayedExitService) Run(ctx context.Context) error {
	close(h.entered)
	<-ctx.Done()
	close(h.canceled)
	<-h.release
	return errors.New("old exit")
}

func TestFRPClientManagerWaitsForOldRun(t *testing.T) {
	c := NewFRPClientManager()
	defer c.DeleteAll()
	old := &delayedExitService{entered: make(chan struct{}), canceled: make(chan struct{}), release: make(chan struct{})}
	c.Add("one", old)
	c.Run(context.Background(), "one")
	<-old.entered
	workers := conc.NewWaitGroup()
	replaced := make(chan struct{})
	workers.Go(func() { c.Add("one", &clientManagerTestService{}); c.Run(context.Background(), "one"); close(replaced) })
	<-old.canceled
	select {
	case <-replaced:
		t.Fatal("replaced before old run finished")
	default:
	}
	// 第一个实例等待清理时，另一个实例仍可正常操作。
	c.Add("two", &clientManagerTestService{})
	c.Run(context.Background(), "two")
	close(old.release)
	workers.Wait()
	state, _ := c.GetRuntimeInfo("one")
	require.True(t, state.Running)
	require.Empty(t, state.RunError)
}

func TestFRPClientManagerStartsEachServiceOnce(t *testing.T) {
	c := NewFRPClientManager()
	defer c.DeleteAll()
	h := &clientManagerTestService{}
	c.Add("one", h)
	c.Run(context.Background(), "one")
	c.Run(context.Background(), "one")
	require.NoError(t, c.WithClientLock("one", func(i app.FRPClientInstance) error {
		require.True(t, i.Running())
		// 应用记录不保存运行状态，读取运行状态也不会回写这份记录。
		require.False(t, i.RuntimeInfo().Running)
		require.Empty(t, i.RuntimeInfo().RunError)
		return nil
	}))
	state, ok := c.GetRuntimeInfo("one")
	require.True(t, ok)
	require.True(t, state.Running)
	c.Stop("one")
	c.Stop("one")
	c.Run(context.Background(), "one")
	state, _ = c.GetRuntimeInfo("one")
	require.False(t, state.Running)
	require.Empty(t, state.RunError)
	require.EqualValues(t, 1, h.starts.Load())
	require.EqualValues(t, 1, h.exits.Load())
	replacement := &clientManagerTestService{}
	c.Add("one", replacement)
	c.Run(context.Background(), "one")
	c.Stop("one")
	require.EqualValues(t, 1, replacement.starts.Load())
	require.EqualValues(t, 1, replacement.exits.Load())
}
