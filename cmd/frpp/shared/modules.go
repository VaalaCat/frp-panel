package shared

import (
	bizmaster "github.com/VaalaCat/frp-panel/biz/master"
	"github.com/VaalaCat/frp-panel/biz/master/shell"
	"github.com/VaalaCat/frp-panel/biz/master/streamlog"
	"github.com/VaalaCat/frp-panel/biz/master/tunnel"
	"github.com/VaalaCat/frp-panel/conf"
	"github.com/VaalaCat/frp-panel/services/rpc"
	"github.com/VaalaCat/frp-panel/utils/logger"
	"go.uber.org/fx"
)

var (
	agentMod = fx.Module("cmd.agent", fx.Provide(
		NewWireGuardManager,
		NewWorkerExecManager,
		NewWorkersManager,
		fx.Annotate(NewWatcher, fx.ResultTags(`name:"agentTaskManager"`)),
	))

	masterMod = fx.Module("cmd.master", fx.Provide(
		rpc.NewControlConnections,
		fx.Annotate(NewGeoIPResolver, fx.ParamTags("", `name:"originConfig"`)),
		NewPermissionManager,
		NewEnforcer,
		conf.GetListener,
		NewDBManager,
		NewWSListener,
		NewMasterTLSConfig,
		NewWSUpgrader,
		streamlog.NewAgentLogManager,
		fx.Annotate(bizmaster.NewRouter, fx.ResultTags(`name:"masterRouter"`)),
		fx.Annotate(NewHTTPMasterService, fx.ResultTags(`name:"httpMasterService"`)),
		fx.Annotate(NewHTTPMasterService, fx.ResultTags(`name:"wsMasterService"`)),
		fx.Annotate(NewTLSMasterService, fx.ResultTags(`name:"tlsMasterService"`)),
		fx.Annotate(NewMux, fx.ResultTags(`name:"tlsMux"`)),
		fx.Annotate(NewHTTPMux, fx.ResultTags(`name:"httpMux"`)),
		fx.Annotate(NewWSGrpcHandler, fx.ResultTags(`name:"wsGrpcHandler"`)),
	))

	applicationMod = fx.Module("application", fx.Provide(
		logger.Logger,
		logger.Instance,
		NewLogHookManager,
		shell.NewPTYMgr,
		tunnel.NewTunnelMgr,
		NewBaseApp,
		NewContext,
		NewAndFinishNormalContext,
	))
)
