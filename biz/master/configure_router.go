package master

import (
	"embed"

	"github.com/VaalaCat/frp-panel/biz/master/agent"
	"github.com/VaalaCat/frp-panel/biz/master/auth"
	frpclient "github.com/VaalaCat/frp-panel/biz/master/frp/client"
	frpproxy "github.com/VaalaCat/frp-panel/biz/master/frp/client/proxy"
	frpvisitor "github.com/VaalaCat/frp-panel/biz/master/frp/client/visitor"
	frpserver "github.com/VaalaCat/frp-panel/biz/master/frp/server"
	"github.com/VaalaCat/frp-panel/biz/master/platform"
	"github.com/VaalaCat/frp-panel/biz/master/shell"
	"github.com/VaalaCat/frp-panel/biz/master/streamlog"
	"github.com/VaalaCat/frp-panel/biz/master/tunnel"
	"github.com/VaalaCat/frp-panel/biz/master/user"
	wgHandler "github.com/VaalaCat/frp-panel/biz/master/wg"
	"github.com/VaalaCat/frp-panel/biz/master/worker"
	"github.com/VaalaCat/frp-panel/middleware"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/cache/apitoken"
	"github.com/gin-gonic/gin"
)

func NewRouter(fs embed.FS, appInstance app.Application) *gin.Engine {
	router := gin.Default()
	HandleStaticFile(fs, router)
	ConfigureRouter(appInstance, router)
	return router
}

func ConfigureRouter(appInstance app.Application, router *gin.Engine) {
	router.POST("/auth", auth.MakeGinHandlerFunc(appInstance, auth.HandleLogin))

	api := router.Group("/api", middleware.TraceID())
	api.POST("/v2/agent/cert", app.Wrapper(appInstance, agent.GetAgentCert))
	api.POST("/v2/auth/login", app.Wrapper(appInstance, auth.LoginHandler))
	api.POST("/v2/auth/register", app.Wrapper(appInstance, auth.RegisterHandler))
	api.GET("/v2/auth/logout", auth.RemoveJWTHandler(appInstance))

	apiTokenCache := apitoken.NewAPITokenCache()
	v2 := api.Group("/v2", middleware.JWTAuth(appInstance, apiTokenCache), middleware.AuthCtx(appInstance), middleware.RBAC(appInstance))
	agentRouter := v2.Group("/agent")
	agentRouter.GET("/:agentID/log", streamlog.GetLogHandler(appInstance))
	agentRouter.GET("/:agentID/pty", shell.PTYHandler(appInstance))
	agentRouter.GET("/:agentID/tunnel/dial", tunnel.DialHandler(appInstance))
	agentRouter.POST("/create", app.Wrapper(appInstance, agent.CreateAgent))
	agentRouter.POST("/delete", app.Wrapper(appInstance, agent.DeleteAgent))
	agentRouter.POST("/status", app.Wrapper(appInstance, agent.GetAgentStatus))
	agentRouter.POST("/get", app.Wrapper(appInstance, agent.GetAgent))
	agentRouter.POST("/metrics", app.Wrapper(appInstance, agent.GetAgentMetrics))
	agentRouter.POST("/list", app.Wrapper(appInstance, agent.ListAgents))
	agentRouter.POST("/start", app.Wrapper(appInstance, agent.StartAgent))
	agentRouter.POST("/upgrade", app.Wrapper(appInstance, agent.UpgradeAgent))
	agentRouter.POST("/install_workerd", app.Wrapper(appInstance, agent.InstallAgentWorkerd))
	agentRouter.POST("/stop", app.Wrapper(appInstance, agent.StopAgent))
	v2.POST("/frp/traffic/history", app.Wrapper(appInstance, frpserver.GetFRPTraffic))
	frpClientRouter := v2.Group("/frp/client")
	frpClientRouter.POST("/create", app.Wrapper(appInstance, frpclient.CreateFRPClient))
	frpClientRouter.POST("/get", app.Wrapper(appInstance, frpclient.GetFRPClient))
	frpClientRouter.POST("/validate_raw_config", app.Wrapper(appInstance, frpclient.ValidateFRPClientRawConfig))
	frpClientRouter.POST("/build_config", app.Wrapper(appInstance, frpclient.BuildFRPClientConfig))
	frpClientRouter.POST("/config_conversion/preview", app.Wrapper(appInstance, frpclient.PreviewFRPClientConfigConversion))
	frpClientRouter.POST("/config_conversion/convert", app.Wrapper(appInstance, frpclient.ConvertFRPClientConfigMode))
	frpClientRouter.POST("/common_config/update", app.Wrapper(appInstance, frpclient.UpdateFRPClientCommonConfig))
	frpClientRouter.POST("/proxy/validate_raw_config", app.Wrapper(appInstance, frpproxy.ValidateFRPClientProxyRawConfig))
	frpClientRouter.POST("/proxy/config_conversion/preview", app.Wrapper(appInstance, frpproxy.PreviewFRPClientProxyConfig))
	frpClientRouter.POST("/proxy/create", app.Wrapper(appInstance, frpproxy.CreateFRPClientProxy))
	frpClientRouter.POST("/proxy/get", app.Wrapper(appInstance, frpproxy.GetFRPClientProxy))
	frpClientRouter.POST("/proxy/list", app.Wrapper(appInstance, frpproxy.ListFRPClientProxies))
	frpClientRouter.POST("/proxy/update", app.Wrapper(appInstance, frpproxy.UpdateFRPClientProxy))
	frpClientRouter.POST("/proxy/delete", app.Wrapper(appInstance, frpproxy.DeleteFRPClientProxy))
	frpClientRouter.POST("/visitor/create", app.Wrapper(appInstance, frpvisitor.CreateFRPClientVisitor))
	frpClientRouter.POST("/visitor/get", app.Wrapper(appInstance, frpvisitor.GetFRPClientVisitor))
	frpClientRouter.POST("/visitor/list", app.Wrapper(appInstance, frpvisitor.ListFRPClientVisitors))
	frpClientRouter.POST("/visitor/update", app.Wrapper(appInstance, frpvisitor.UpdateFRPClientVisitor))
	frpClientRouter.POST("/visitor/delete", app.Wrapper(appInstance, frpvisitor.DeleteFRPClientVisitor))
	frpClientRouter.POST("/runtime", app.Wrapper(appInstance, frpclient.GetFRPClientRuntime))
	frpClientRouter.POST("/list", app.Wrapper(appInstance, frpclient.ListFRPClients))
	frpClientRouter.POST("/update", app.Wrapper(appInstance, frpclient.UpdateFRPClient))
	frpClientRouter.POST("/delete", app.Wrapper(appInstance, frpclient.DeleteFRPClient))
	frpServerRouter := v2.Group("/frp/server")
	frpServerRouter.POST("/create", app.Wrapper(appInstance, frpserver.CreateFRPServer))
	frpServerRouter.POST("/get", app.Wrapper(appInstance, frpserver.GetFRPServer))
	frpServerRouter.POST("/validate_raw_config", app.Wrapper(appInstance, frpserver.ValidateFRPServerRawConfig))
	frpServerRouter.POST("/build_config", app.Wrapper(appInstance, frpserver.BuildFRPServerConfig))
	frpServerRouter.POST("/config_conversion/preview", app.Wrapper(appInstance, frpserver.PreviewFRPServerConfigConversion))
	frpServerRouter.POST("/config_conversion/convert", app.Wrapper(appInstance, frpserver.ConvertFRPServerConfigMode))
	frpServerRouter.POST("/structured_config/update", app.Wrapper(appInstance, frpserver.UpdateFRPServerStructuredConfig))
	frpServerRouter.POST("/runtime", app.Wrapper(appInstance, frpserver.GetFRPServerRuntime))
	frpServerRouter.POST("/list", app.Wrapper(appInstance, frpserver.ListFRPServers))
	frpServerRouter.POST("/update", app.Wrapper(appInstance, frpserver.UpdateFRPServer))
	frpServerRouter.POST("/delete", app.Wrapper(appInstance, frpserver.DeleteFRPServer))
	workerRouter := v2.Group("/worker")
	workerRouter.POST("/ingress/create", app.Wrapper(appInstance, frpproxy.CreateWorkerIngress))
	workerRouter.POST("/ingress/list", app.Wrapper(appInstance, frpproxy.ListWorkerIngresses))
	workerRouter.POST("/create", app.Wrapper(appInstance, worker.CreateWorkerV2))
	workerRouter.POST("/get", app.Wrapper(appInstance, worker.GetWorkerV2))
	workerRouter.POST("/runtime/get", app.Wrapper(appInstance, worker.GetWorkerRuntime))
	workerRouter.POST("/list", app.Wrapper(appInstance, worker.ListWorkersV2))
	workerRouter.POST("/update", app.Wrapper(appInstance, worker.UpdateWorkerV2))
	workerRouter.POST("/redeploy", app.Wrapper(appInstance, worker.RedeployWorkerV2))
	workerRouter.POST("/delete", app.Wrapper(appInstance, worker.DeleteWorkerV2))

	wgRouter := v2.Group("/wg")
	{
		// network
		wgRouter.POST("/network/create", app.Wrapper(appInstance, wgHandler.WithResourceUUIDs(wgHandler.CreateNetwork)))
		wgRouter.POST("/network/delete", app.Wrapper(appInstance, wgHandler.WithResourceUUIDs(wgHandler.DeleteNetwork)))
		wgRouter.POST("/network/update", app.Wrapper(appInstance, wgHandler.WithResourceUUIDs(wgHandler.UpdateNetwork)))
		wgRouter.POST("/network/get", app.Wrapper(appInstance, wgHandler.WithResourceUUIDs(wgHandler.GetNetwork)))
		wgRouter.POST("/network/list", app.Wrapper(appInstance, wgHandler.WithResourceUUIDs(wgHandler.ListNetworks)))
		wgRouter.POST("/network/topology", app.Wrapper(appInstance, wgHandler.WithResourceUUIDs(wgHandler.GetNetworkTopology)))
		wgRouter.POST("/route_events", app.Wrapper(appInstance, wgHandler.WithResourceUUIDs(wgHandler.ListRouteEvents)))
		wgRouter.POST("/diagnose", app.Wrapper(appInstance, wgHandler.WithResourceUUIDs(wgHandler.DiagnoseNetwork)))

		// endpoint
		wgRouter.POST("/endpoint/create", app.Wrapper(appInstance, wgHandler.WithResourceUUIDs(wgHandler.CreateEndpoint)))
		wgRouter.POST("/endpoint/delete", app.Wrapper(appInstance, wgHandler.WithResourceUUIDs(wgHandler.DeleteEndpoint)))
		wgRouter.POST("/endpoint/update", app.Wrapper(appInstance, wgHandler.WithResourceUUIDs(wgHandler.UpdateEndpoint)))
		wgRouter.POST("/endpoint/get", app.Wrapper(appInstance, wgHandler.WithResourceUUIDs(wgHandler.GetEndpoint)))
		wgRouter.POST("/endpoint/list", app.Wrapper(appInstance, wgHandler.WithResourceUUIDs(wgHandler.ListEndpoints)))

		// link
		wgRouter.POST("/link/create", app.Wrapper(appInstance, wgHandler.WithResourceUUIDs(wgHandler.CreateWireGuardLink)))
		wgRouter.POST("/link/delete", app.Wrapper(appInstance, wgHandler.WithResourceUUIDs(wgHandler.DeleteWireGuardLink)))
		wgRouter.POST("/link/update", app.Wrapper(appInstance, wgHandler.WithResourceUUIDs(wgHandler.UpdateWireGuardLink)))
		wgRouter.POST("/link/get", app.Wrapper(appInstance, wgHandler.WithResourceUUIDs(wgHandler.GetWireGuardLink)))
		wgRouter.POST("/link/list", app.Wrapper(appInstance, wgHandler.WithResourceUUIDs(wgHandler.ListWireGuardLinks)))

		// wireguard
		wgRouter.POST("/create", app.Wrapper(appInstance, wgHandler.WithResourceUUIDs(wgHandler.CreateWireGuard)))
		wgRouter.POST("/delete", app.Wrapper(appInstance, wgHandler.WithResourceUUIDs(wgHandler.DeleteWireGuard)))
		wgRouter.POST("/update", app.Wrapper(appInstance, wgHandler.WithResourceUUIDs(wgHandler.UpdateWireGuard)))
		wgRouter.POST("/restart", app.Wrapper(appInstance, wgHandler.WithResourceUUIDs(wgHandler.RestartWireGuard)))
		wgRouter.POST("/get", app.Wrapper(appInstance, wgHandler.WithResourceUUIDs(wgHandler.GetWireGuard)))
		wgRouter.POST("/list", app.Wrapper(appInstance, wgHandler.WithResourceUUIDs(wgHandler.ListWireGuards)))
		wgRouter.POST("/runtime/get", app.Wrapper(appInstance, wgHandler.WithResourceUUIDs(wgHandler.GetWireGuardRuntimeInfo)))
		wgRouter.POST("/next_address", app.Wrapper(appInstance, wgHandler.WithResourceUUIDs(wgHandler.GetNextAddress)))
		wgRouter.POST("/external_device_conf", app.Wrapper(appInstance, wgHandler.WithResourceUUIDs(wgHandler.GetExternalDeviceConf)))
		wgRouter.POST("/rotate_key", app.Wrapper(appInstance, wgHandler.WithResourceUUIDs(wgHandler.RotateWireGuardKey)))
	}

	userRouter := v2.Group("/user")
	{
		userRouter.POST("/get", app.Wrapper(appInstance, user.GetUserInfoHandler))
		userRouter.POST("/update", app.Wrapper(appInstance, user.UpdateUserInfoHander))
		userRouter.POST("/sign-token", app.Wrapper(appInstance, user.SignTokenHandler))
		apiTokenHandler := user.APITokenHandler{Cache: apiTokenCache}
		userRouter.POST("/api-token/create", app.Wrapper(appInstance, user.CreateAPIToken))
		userRouter.POST("/api-token/list", app.Wrapper(appInstance, user.ListAPITokens))
		userRouter.POST("/api-token/revoke", app.Wrapper(appInstance, apiTokenHandler.RevokeAPIToken))
	}
	platformRouter := v2.Group("/platform")
	{
		platformRouter.GET("/baseinfo", platform.GetPlatformInfo(appInstance))
		platformRouter.GET("/overview", platform.GetOverview(appInstance))
		platformRouter.GET("/overview/traffic", platform.GetOverviewTraffic(appInstance))
		platformRouter.GET("/runtime-config", middleware.AuthAdmin, platform.GetRuntimeConfig(appInstance))
		platformRouter.PUT("/runtime-config", middleware.AuthAdmin, platform.UpdateRuntimeConfig(appInstance))
	}

}
