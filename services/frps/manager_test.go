package frps

import (
	"context"
	"errors"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/VaalaCat/frp-panel/services/app"
	v1 "github.com/fatedier/frp/pkg/config/v1"
	"github.com/sourcegraph/conc"
	"github.com/stretchr/testify/require"
)

type serverManagerTestService struct {
	app.FRPServerService
	starts            atomic.Int32
	exits             atomic.Int32
	err               error
	returnImmediately bool
}

func (h *serverManagerTestService) Run(ctx context.Context) error {
	h.starts.Add(1)
	if h.returnImmediately {
		h.exits.Add(1)
		return h.err
	}
	<-ctx.Done()
	h.exits.Add(1)
	return h.err
}

func (h *serverManagerTestService) Stop() {}

type listenerServerManagerService struct {
	app.FRPServerService
	listener net.Listener
	stopOnce sync.Once
}

func (h *listenerServerManagerService) Run(context.Context) error { return nil }

func (h *listenerServerManagerService) Stop() {
	h.stopOnce.Do(func() { _ = h.listener.Close() })
}

func TestFRPServerManagerExistingManagement(t *testing.T) {
	m := NewFRPServerManager()
	defer m.DeleteAll()
	first, second := &serverManagerTestService{}, &serverManagerTestService{}
	m.Add("one", first)
	m.Add("two", second)
	m.Run(context.Background(), "one")
	m.Run(context.Background(), "two")
	require.Eventually(t, func() bool { return first.starts.Load() == 1 && second.starts.Load() == 1 }, time.Second, time.Millisecond)
	require.Same(t, first, m.Get("one"))
	require.Same(t, second, m.Get("two"))

	replacement := &serverManagerTestService{}
	m.Add("one", replacement)
	require.EqualValues(t, 1, first.exits.Load())
	require.Zero(t, second.exits.Load())
	m.Run(context.Background(), "one")
	m.Delete("one")
	require.EqualValues(t, 1, replacement.exits.Load())
	require.Nil(t, m.Get("one"))
	require.Same(t, second, m.Get("two"))
	m.StopAll()
	require.EqualValues(t, 1, second.exits.Load())
	require.Equal(t, []string{"two"}, m.List())
}

func TestFRPServerManagerSerializationAndSnapshot(t *testing.T) {
	m := NewFRPServerManager()
	defer m.DeleteAll()
	entered, release := make(chan struct{}), make(chan struct{})
	wg := conc.NewWaitGroup()
	wg.Go(func() {
		_ = m.WithServerLock("one", func(i app.FRPServerInstance) error {
			close(entered)
			<-release
			i.RuntimeInfo().AttemptedVersion = 2
			i.SetCurrentConfig(&v1.ServerConfig{BindPort: 17000})
			return nil
		})
	})
	<-entered
	other := make(chan struct{})
	wg.Go(func() { m.Add("two", &serverManagerTestService{}); close(other) })
	select {
	case <-other:
	case <-time.After(time.Second):
		t.Fatal("another instance blocked")
	}
	close(release)
	wg.Wait()

	runtimeInfo, ok := m.GetRuntimeInfo("one")
	require.True(t, ok)
	require.EqualValues(t, 2, runtimeInfo.AttemptedVersion)
	require.NoError(t, m.WithServerLock("one", func(instance app.FRPServerInstance) error {
		config := instance.CurrentConfig()
		config.BindPort = 18000
		require.Equal(t, 17000, instance.CurrentConfig().BindPort)
		return nil
	}))
	require.Error(t, m.WithServerLock("", func(app.FRPServerInstance) error { return nil }))
	expected := errors.New("apply failure")
	require.ErrorIs(t, m.WithServerLock("one", func(app.FRPServerInstance) error { return expected }), expected)
}

func TestFRPServerManagerRecordsRunExitAndHandlesMissing(t *testing.T) {
	m := NewFRPServerManager()
	defer m.DeleteAll()
	require.NotPanics(t, func() {
		m.Run(context.Background(), "missing")
		m.Stop("missing")
		m.Delete("missing")
	})
	expected := errors.New("run failed")
	h := &serverManagerTestService{err: expected, returnImmediately: true}
	m.Add("one", h)
	m.Run(context.Background(), "one")
	require.Eventually(t, func() bool { state, _ := m.GetRuntimeInfo("one"); return !state.Running }, time.Second, time.Millisecond)
	state, ok := m.GetRuntimeInfo("one")
	require.True(t, ok)
	require.False(t, state.Running)
	require.Equal(t, expected.Error(), state.RunError)
	m.Run(context.Background(), "one")
	require.EqualValues(t, 1, h.starts.Load(), "one service only starts once")
}

func TestFRPServerManagerConcurrentReplacementAndDeletion(t *testing.T) {
	m := NewFRPServerManager()
	wg := conc.NewWaitGroup()
	for range 20 {
		wg.Go(func() {
			m.Add("one", &serverManagerTestService{})
			m.Run(context.Background(), "one")
			m.Stop("one")
			m.Delete("one")
		})
		wg.Go(func() { m.GetRuntimeInfo("one") })
	}
	wg.Wait()
	m.DeleteAll()
	require.Empty(t, m.List())
}

func TestFRPServerManagerDeleteCleansServiceThatWasNotStarted(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	address := listener.Addr().String()
	m := NewFRPServerManager()
	m.Add("one", &listenerServerManagerService{listener: listener})
	m.Delete("one")

	rebound, err := net.Listen("tcp", address)
	require.NoError(t, err)
	require.NoError(t, rebound.Close())
}

func TestFRPServerManagerDeleteCleansServiceAfterExit(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	address := listener.Addr().String()
	m := NewFRPServerManager()
	m.Add("one", &listenerServerManagerService{listener: listener})
	m.Run(context.Background(), "one")
	require.Eventually(t, func() bool {
		state, found := m.GetRuntimeInfo("one")
		return found && !state.Running
	}, time.Second, time.Millisecond)
	m.Delete("one")

	rebound, err := net.Listen("tcp", address)
	require.NoError(t, err)
	require.NoError(t, rebound.Close())
}
