package shared

import (
	"context"

	"github.com/VaalaCat/frp-panel/conf"
	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/utils"
	"github.com/kardianos/service"
	"go.uber.org/fx"
)

// newAgentApp 使用准备完成的配置组装独立 Application，生命周期由调用方拥有。
func newAgentApp(cfg conf.Config, options ...fx.Option) *fx.App {
	opts := []fx.Option{
		fx.StartTimeout(defs.AppStartTimeout), applicationMod, agentMod,
		fx.Supply(cfg, fx.Annotate(cfg, fx.ResultTags(`name:"originConfig"`))),
		fx.Invoke(runAgent),
	}
	if !cfg.IsDebug {
		opts = append(opts, fx.NopLogger)
	}
	return fx.New(append(opts, options...)...)
}

type applicationProcess struct {
	ctx         context.Context
	application *fx.App
}

func (p *applicationProcess) Start(service.Service) error {
	ctx, cancel := context.WithTimeout(p.ctx, p.application.StartTimeout())
	defer cancel()
	return p.application.Start(ctx)
}

func (p *applicationProcess) Stop(service.Service) error {
	ctx, cancel := context.WithTimeout(context.Background(), p.application.StopTimeout())
	defer cancel()
	return p.application.Stop(ctx)
}

// runAgentProcess 消费入口的取消信号；系统服务则由原生服务管理器驱动 Start/Stop。
func runAgentProcess(ctx context.Context, cfg conf.Config, args []string) error {
	return runApplicationProcess(ctx, newAgentApp(cfg, fx.Invoke(runProfiler)), defs.AgentServiceName, args)
}

func runApplicationProcess(ctx context.Context, application *fx.App, serviceName string, args []string) error {
	program := &applicationProcess{ctx: ctx, application: application}
	if err := program.application.Err(); err != nil {
		return err
	}
	if !service.Interactive() {
		srv, err := utils.CreateSystemServiceWithLifecycle(serviceName, args, program)
		if err != nil {
			return err
		}
		return srv.Run()
	}
	if err := program.Start(nil); err != nil {
		return err
	}
	<-ctx.Done()
	return program.Stop(nil)
}
