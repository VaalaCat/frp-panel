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
	WsGrpcHandler   gin.HandlerFunc      `name:"wsGrpcHandler"`
	MasterService   master.MasterService `name:"wsMasterService"`
	WsListener      *wsgrpc.WSListener
	PermManager     app.PermissionManager
}

func runMaster(param runMasterParam) {

	param.AppInstance.SetAgentLogManager(param.AgentLogManager)
	param.MasterRouter.GET(defs.DefaultRPCWSPath, param.WsGrpcHandler)

	cache.InitCache(param.AppInstance.GetConfig())
	auth.InitAuth(param.AppInstance)

	logger.Logger(param.Ctx).Infof("start to run master")
	var wg conc.WaitGroup

	param.Lc.Append(fx.Hook{
		OnStart: func(ctx context.Context) error {
			wg.Go(func() {
				if err := param.MasterService.GetServer().Serve(param.WsListener); err != nil && !errors.Is(err, grpc.ErrServerStopped) && !errors.Is(err, net.ErrClosed) {
					logger.Logger(param.Ctx).Errorf("gRPC server error: %v", err)
				}
			})
			wg.Go(param.TLSMuxServer.Run)
			wg.Go(param.HTTPMuxServer.Run)
			return nil
		},
		OnStop: func(ctx context.Context) error {
			param.MasterService.GetServer().Stop()
			param.TLSMuxServer.Stop()
			param.HTTPMuxServer.Stop()
			wg.Wait()
			return nil
		},
	})
}
