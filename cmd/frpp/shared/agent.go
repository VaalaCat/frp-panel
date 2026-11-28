package shared

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"

	bizagent "github.com/VaalaCat/frp-panel/biz/agent"
	"github.com/VaalaCat/frp-panel/conf"
	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/services/agentrpc"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/frpc"
	"github.com/VaalaCat/frp-panel/services/frps"
	"github.com/VaalaCat/frp-panel/services/rpc"
	"github.com/VaalaCat/frp-panel/services/watcher"
	"github.com/VaalaCat/frp-panel/utils/logger"
	"github.com/sourcegraph/conc"
	"go.uber.org/fx"
	"google.golang.org/grpc/credentials"
)

func agentCredentials(ctx context.Context, cfg conf.Config) (credentials.TransportCredentials, error) {
	info, err := conf.ParseRPCConnInfo(cfg.Agent.RPCURL)
	if err != nil {
		return nil, err
	}
	if info.Scheme != conf.GRPC || !cfg.Agent.TLSRPC {
		return nil, nil
	}
	cert, err := rpc.GetAgentCert(ctx, cfg)
	if err != nil {
		return nil, err
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(cert) {
		return nil, fmt.Errorf("invalid master certificate")
	}
	return credentials.NewTLS(&tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12,
		InsecureSkipVerify: cfg.Agent.TLSInsecureSkipVerify}), nil
}

type runAgentParam struct {
	fx.In

	Lc               fx.Lifecycle
	AppInstance      app.Application
	Cfg              conf.Config
	TaskManager      watcher.Client `name:"agentTaskManager"`
	WorkersManager   app.WorkersManager
	WireGuardManager app.WireGuardManager
}

func runAgent(param runAgentParam) {
	appInstance := param.AppInstance
	cfg := param.Cfg
	var rpcCli *rpc.MasterClient
	root, cancel := context.WithCancel(context.Background())
	var wg conc.WaitGroup
	param.Lc.Append(fx.Hook{
		OnStart: func(ctx context.Context) (startErr error) {
			// 当前 hook 启动失败时 Fx 不会调用它的 OnStop，需清理已经创建的资源。
			defer func() {
				if startErr != nil {
					cancel()
					param.TaskManager.Stop()
					if rpcCli != nil {
						_ = rpcCli.Close()
					}
				}
			}()
			cred, err := agentCredentials(ctx, cfg)
			if err != nil {
				return err
			}
			info, err := conf.ParseRPCConnInfo(cfg.Agent.RPCURL)
			if err != nil {
				return err
			}
			rpcCli, err = rpc.NewMasterCli(info, cred, cfg.Agent.TLSInsecureSkipVerify)
			if err != nil {
				return err
			}
			appInstance.SetRPCCred(cred)
			appInstance.SetMasterCli(rpcCli)
			appInstance.SetFRPClientManager(frpc.NewFRPClientManager())
			appInstance.SetFRPServerManager(frps.NewFRPServerManager())
			appInstance.SetWireGuardManager(param.WireGuardManager)
			controller := bizagent.NewAgentController(appInstance)
			appInstance.SetAgentController(controller)
			if err := param.TaskManager.AddDurationTask(defs.PullConfigDuration, controller.RequestSync); err != nil {
				return err
			}
			if err := param.TaskManager.AddDurationTask(defs.FRPClientRuntimeReportInterval, controller.RequestReport); err != nil {
				return err
			}
			if err := param.TaskManager.AddDurationTask(defs.ReportWireGuardRuntimeInfoDuration,
				bizagent.ReportWireGuardRuntimeInfo, app.NewContext(root, appInstance), cfg.Agent.ID, cfg.Agent.Secret); err != nil {
				return err
			}
			cliRpcHandler := agentrpc.NewAgentRPCHandler(
				appInstance,
				cfg.Agent.ID,
				cfg.Agent.Secret,
				bizagent.HandleMasterMessage,
			)
			appInstance.SetAgentRPCHandler(cliRpcHandler)
			logger.Logger(ctx).Infof("start agent %s, RPC %s, API %s", cfg.Agent.ID, cfg.Agent.RPCURL, cfg.Agent.APIURL)
			wg.Go(cliRpcHandler.Run)
			wg.Go(func() { controller.Run(root) })
			param.TaskManager.Run()
			controller.RequestSync()
			return nil
		},
		OnStop: func(ctx context.Context) error {
			cancel()
			param.TaskManager.Stop()
			appInstance.GetAgentRPCHandler().Stop()
			wg.Wait()
			appInstance.GetStreamLogHookMgr().Close()
			appInstance.GetFRPClientManager().DeleteAll()
			appInstance.GetFRPServerManager().DeleteAll()
			param.WorkersManager.DeleteAllWorkers(app.NewContext(ctx, appInstance))
			for name, err := range param.WireGuardManager.StopAllServices() {
				logger.Logger(ctx).WithError(err).Errorf("stop wireguard %s failed", name)
			}
			return rpcCli.Close()
		},
	})
}
