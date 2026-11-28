package frpc

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/sourcegraph/conc"
	"github.com/stretchr/testify/require"
)

func TestFRPClientRuntimeSkipsBusyAndMissingInstances(t *testing.T) {
	manager := NewFRPClientManager()
	_, found := manager.TryGetRuntime("missing")
	require.False(t, found)
	require.Empty(t, manager.List())
	entered, release := make(chan struct{}), make(chan struct{})
	var workers conc.WaitGroup
	workers.Go(func() {
		_ = manager.WithClientLock("busy", func(i app.FRPClientInstance) error { close(entered); <-release; return nil })
	})
	<-entered
	defer func() { close(release); workers.Wait() }()
	result := make(chan bool, 1)
	workers.Go(func() { _, ok := manager.TryGetRuntime("busy"); result <- ok })
	select {
	case ok := <-result:
		require.False(t, ok)
	case <-time.After(time.Second):
		t.Fatal("sampling waited for instance lock")
	}
	require.NoError(t, manager.WithClientLock("free", func(i app.FRPClientInstance) error {
		i.RuntimeInfo().AttemptedVersion = 2
		i.RuntimeInfo().AppliedVersion = 1
		i.RuntimeInfo().DesiredState = pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING
		i.RuntimeInfo().ApplyError = "apply failed"
		i.RuntimeInfo().RestoreError = "restore failed"
		return nil
	}))
	info, found := manager.TryGetRuntime("free")
	require.True(t, found)
	require.EqualValues(t, 2, info.AttemptedVersion)
	require.EqualValues(t, 1, info.AppliedVersion)
	require.Equal(t, "apply failed", info.ApplyError)
	require.Equal(t, "restore failed", info.RestoreError)
	require.False(t, info.Running)
	info.AttemptedVersion = 99
	again, _ := manager.TryGetRuntime("free")
	require.EqualValues(t, 2, again.AttemptedVersion)
}

type runtimeExitService struct {
	app.FRPClientService
	release chan struct{}
}

func (h *runtimeExitService) Run(context.Context) error {
	<-h.release
	return errors.New("runtime failed")
}

func TestFRPClientRuntimeObservesRunExitAtSameVersion(t *testing.T) {
	manager := NewFRPClientManager()
	defer manager.DeleteAll()
	service := &runtimeExitService{release: make(chan struct{})}
	manager.Add("one", service)
	require.NoError(t, manager.WithClientLock("one", func(i app.FRPClientInstance) error {
		i.RuntimeInfo().AttemptedVersion = 1
		i.RuntimeInfo().AppliedVersion = 1
		i.RuntimeInfo().DesiredState = pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING
		return nil
	}))
	manager.Run(context.Background(), "one")
	// 测试替身仅控制 Run 的退出；没有配置对象，不应调用代理读取。
	info, found := manager.TryGetRuntime("one")
	require.True(t, found)
	require.True(t, info.Running)
	close(service.release)
	require.Eventually(t, func() bool { state, _ := manager.GetRuntimeInfo("one"); return !state.Running }, time.Second, time.Millisecond)
	info, found = manager.TryGetRuntime("one")
	require.True(t, found)
	require.False(t, info.Running)
	require.Equal(t, "runtime failed", info.RunError)
	require.EqualValues(t, 1, info.AppliedVersion)
}
