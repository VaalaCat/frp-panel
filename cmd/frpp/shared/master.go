package shared

import (
	"context"
	"errors"
	"net"

	"google.golang.org/grpc"

	"github.com/VaalaCat/frp-panel/biz/master/auth"
	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/cache"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/VaalaCat/frp-panel/services/geoip"
	"github.com/VaalaCat/frp-panel/services/master"
	"github.com/VaalaCat/frp-panel/services/mux"
	"github.com/VaalaCat/frp-panel/utils/logger"
	"github.com/VaalaCat/wsgrpc"
	"github.com/gin-gonic/gin"
	"github.com/sourcegraph/conc"
	"go.uber.org/fx"
)

type runMasterParam struct {
	fx.In

	Lc fx.Lifecycle

	Ctx             *app.Context
	AppInstance     app.Application
	DBManagerMgr    app.DBManager
	HTTPMuxServer   mux.MuxServer `name:"httpMux"`
	TLSMuxServer    mux.MuxServer `name:"tlsMux"`
	MasterRouter    *gin.Engine   `name:"masterRouter"`
	AgentLogManager app.AgentLogManager
	MasterService   master.MasterService `name:"wsMasterService"`
	WsListener      *wsgrpc.WSListener
	PermManager     app.PermissionManager
}

// runMaster 加载运行时配置、注册 WS 路由并启动 Master 监听器。
func runMaster(param runMasterParam) {
	// 1. 从已初始化的核心库装入运行时配置。
	cfg, err := dao.NewQuery(param.Ctx).GetRuntimeConfig(param.Ctx)
	if err != nil {
		logger.Logger(param.Ctx).WithError(err).Warn("cannot load runtime config")
	} else {
		param.AppInstance.SetRuntimeConfig(cfg)
		if resolver, ok := param.AppInstance.GetGeoIPResolver().(*geoip.Resolver); ok {
			resolver.RestorePanelDB(cfg.GeoIPDBURL)
		}
	}

	// 2. 注册 WS 路由并初始化认证。
	param.AppInstance.SetAgentLogManager(param.AgentLogManager)
	param.MasterRouter.GET(defs.DefaultRPCWSPath, NewWSGrpcHandler(param.AppInstance, param.WsListener))

	cache.InitCache(param.AppInstance.GetConfig())
	auth.InitAuth(param.AppInstance)

	logger.Logger(param.Ctx).Infof("start to run master")
	var wg conc.WaitGroup
	cleanerCtx, stopCleaner := param.Ctx.BackgroundWithCancel()

	// 3. 绑定服务监听器的启动和停止。
	param.Lc.Append(fx.Hook{
		OnStart: func(ctx context.Context) error {
			wg.Go(func() {
				if err := param.MasterService.GetServer().Serve(param.WsListener); err != nil && !errors.Is(err, grpc.ErrServerStopped) && !errors.Is(err, net.ErrClosed) {
					logger.Logger(param.Ctx).Errorf("gRPC server error: %v", err)
				}
			})
			wg.Go(param.TLSMuxServer.Run)
			wg.Go(param.HTTPMuxServer.Run)
			wg.Go(func() { master.RunEphemeralAgentCleaner(cleanerCtx) })
			return nil
		},
		OnStop: func(ctx context.Context) error {
			stopCleaner()
			param.MasterService.GetServer().Stop()
			param.TLSMuxServer.Stop()
			param.HTTPMuxServer.Stop()
			wg.Wait()
			return nil
		},
	})
}
