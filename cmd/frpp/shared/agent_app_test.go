package shared

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/VaalaCat/frp-panel/conf"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/stretchr/testify/require"
	"go.uber.org/fx"
)

func TestAgentApplicationUsesPreparedConfig(t *testing.T) {
	var instances [2]app.Application
	for i := range instances {
		cfg := conf.Config{}
		cfg.Agent.ID, cfg.Agent.Secret = []string{"first", "second"}[i], "secret"
		cfg.Agent.Worker.WorkerdWorkDir = t.TempDir()
		cfg.Debug.ProfilerEnabled = true // 可复用装配不应启动进程级 profiler。
		container := newAgentApp(cfg, fx.Populate(&instances[i]))
		require.NoError(t, container.Err())
		require.Equal(t, cfg, instances[i].GetConfig())
	}
	require.NotSame(t, instances[0], instances[1])
	require.NotSame(t, instances[0].GetShellPTYMgr(), instances[1].GetShellPTYMgr())
	require.NotSame(t, instances[0].GetWorkersManager(), instances[1].GetWorkersManager())
	path := filepath.Join(t.TempDir(), "file")
	require.NoError(t, os.WriteFile(path, nil, 0600))
	cfg := conf.Config{}
	cfg.Agent.Worker.WorkerdWorkDir = filepath.Join(path, "workerd")
	require.Error(t, newAgentApp(cfg).Err())
}

func TestAgentProcessReturnsStartAndStopErrors(t *testing.T) {
	startErr, stopErr := errors.New("start failed"), errors.New("stop failed")
	failed := &applicationProcess{ctx: context.Background(), application: fx.New(fx.NopLogger, fx.Invoke(func(lc fx.Lifecycle) {
		lc.Append(fx.Hook{OnStart: func(context.Context) error { return startErr }})
	}))}
	require.ErrorIs(t, failed.Start(nil), startErr)
	var events []string
	running := &applicationProcess{ctx: context.Background(), application: fx.New(fx.NopLogger, fx.Invoke(func(lc fx.Lifecycle) {
		lc.Append(fx.Hook{
			OnStart: func(context.Context) error { events = append(events, "start"); return nil },
			OnStop: func(ctx context.Context) error {
				require.NoError(t, ctx.Err())
				events = append(events, "stop-complete")
				return stopErr
			},
		})
	}))}
	require.NoError(t, running.Start(nil))
	require.ErrorIs(t, running.Stop(nil), stopErr)
	require.Equal(t, []string{"start", "stop-complete"}, events)
}
