package app

import (
	"context"
	"sync"
	"sync/atomic"

	"github.com/VaalaCat/frp-panel/conf"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/utils/logger"
	"github.com/casbin/casbin/v2"
	"github.com/sirupsen/logrus"
	"google.golang.org/grpc/credentials"
)

type application struct {
	geoIPResolver         GeoIPResolver
	agentMetricsCache     AgentMetricsCache
	frpClientRuntimeCache FRPClientRuntimeCache
	frpServerRuntimeCache FRPServerRuntimeCache
	workerRuntimeCache    WorkerRuntimeCache

	streamLogHookMgr StreamLogHookMgr
	masterCli        MasterClient

	shellPTYMgr          ShellPTYMgr
	tunnelMgr            TunnelMgr
	agentLogManager      AgentLogManager
	agentController      AgentController
	agentRPCHandler      AgentRPCHandler
	dbManager            DBManager
	frpClientManager     FRPClientManager
	agentRecvMap         *sync.Map
	controlConnections   ControlConnections
	frpServerManager     FRPServerManager
	rpcCred              credentials.TransportCredentials
	conf                 conf.Config
	runtimeConfig        atomic.Pointer[models.RuntimeConfig]
	currentRole          string
	permManager          PermissionManager
	enforcer             *casbin.Enforcer
	workerExecManager    WorkerExecManager
	workersManager       WorkersManager
	wireGuardManager     WireGuardManager
	networkTopologyCache NetworkTopologyCache
	routeStateCache      RouteStateCache

	loggerInstance *logrus.Logger
}

// GetGeoIPResolver 返回当前位置查询器。
func (a *application) GetGeoIPResolver() GeoIPResolver {
	// 1. 返回应用持有的位置查询器。
	return a.geoIPResolver
}

// SetGeoIPResolver 设置位置查询器。
func (a *application) SetGeoIPResolver(r GeoIPResolver) {
	// 1. 保存位置查询器供业务查询。
	a.geoIPResolver = r
}

func (a *application) SetLogger(l *logrus.Logger) {
	a.loggerInstance = l
}

func (a *application) Logger(ctx context.Context) *logrus.Entry {
	if a.loggerInstance == nil {
		return logger.Logger(ctx)
	}
	return a.loggerInstance.WithContext(ctx)
}

// GetWorkersManager implements Application.
func (a *application) GetWorkersManager() WorkersManager {
	return a.workersManager
}

// SetWorkersManager implements Application.
func (a *application) SetWorkersManager(w WorkersManager) {
	a.workersManager = w
}

// GetWorkerExecManager implements Application.
func (a *application) GetWorkerExecManager() WorkerExecManager {
	return a.workerExecManager
}

// SetWorkerExecManager implements Application.
func (a *application) SetWorkerExecManager(w WorkerExecManager) {
	a.workerExecManager = w
}

// GetEnforcer implements Application.
func (a *application) GetEnforcer() *casbin.Enforcer {
	return a.enforcer
}

// SetEnforcer implements Application.
func (a *application) SetEnforcer(c *casbin.Enforcer) {
	a.enforcer = c
}

// GetPermManager implements Application.
func (a *application) GetPermManager() PermissionManager {
	return a.permManager
}

// SetPermManager implements Application.
func (a *application) SetPermManager(p PermissionManager) {
	a.permManager = p
}

// GetCurrentRole implements Application.
func (a *application) GetCurrentRole() string {
	return a.currentRole
}

// SetCurrentRole implements Application.
func (a *application) SetCurrentRole(r string) {
	a.currentRole = r
}

// GetRPCCred 返回 Master 与 Agent 通信使用的 RPC 传输凭据。
func (a *application) GetRPCCred() credentials.TransportCredentials {
	return a.rpcCred
}

// SetRPCCred 设置 Master 与 Agent 通信使用的 RPC 传输凭据。
func (a *application) SetRPCCred(cred credentials.TransportCredentials) {
	a.rpcCred = cred
}

// GetConfig implements Application.
func (a *application) GetConfig() conf.Config {
	return a.conf
}

// SetConfig implements Application.
func (a *application) SetConfig(c conf.Config) {
	a.conf = c
}

// GetRuntimeConfig 返回当前运行时配置的副本。
func (a *application) GetRuntimeConfig() models.RuntimeConfig {
	// 1. 读取已发布的配置，未加载时使用零值。
	if cfg := a.runtimeConfig.Load(); cfg != nil {
		return cfg.Clone()
	}
	return models.RuntimeConfig{}
}

// SetRuntimeConfig 保存并发布一份调用方独立的副本。
func (a *application) SetRuntimeConfig(cfg models.RuntimeConfig) {
	// 1. 深拷贝后发布配置。
	cloned := cfg.Clone()
	a.runtimeConfig.Store(&cloned)
}

// GetFRPServerManager 实现 Application 接口，返回 FRPS 实例管理器。
func (a *application) GetFRPServerManager() FRPServerManager {
	return a.frpServerManager
}

// SetFRPServerManager 实现 Application 接口，设置 FRPS 实例管理器。
func (a *application) SetFRPServerManager(frpServerManager FRPServerManager) {
	a.frpServerManager = frpServerManager
}

// GetFRPClientManager 实现 Application 接口，返回 FRPC 实例管理器。
func (a *application) GetFRPClientManager() FRPClientManager {
	return a.frpClientManager
}

// SetFRPClientManager 实现 Application 接口，设置 FRPC 实例管理器。
func (a *application) SetFRPClientManager(frpClientManager FRPClientManager) {
	a.frpClientManager = frpClientManager
}

// GetAgentRPCHandler 实现 Application 接口。
func (a *application) GetAgentRPCHandler() AgentRPCHandler {
	return a.agentRPCHandler
}

// SetAgentRPCHandler 实现 Application 接口。
func (a *application) SetAgentRPCHandler(agentRPCHandler AgentRPCHandler) {
	a.agentRPCHandler = agentRPCHandler
}

// GetMasterCli implements Application.
func (a *application) GetMasterCli() MasterClient {
	return a.masterCli
}

// SetMasterCli implements Application.
func (a *application) SetMasterCli(masterCli MasterClient) {
	a.masterCli = masterCli
}

// GetAgentRecvMap 实现 Application 接口。
func (a *application) GetAgentRecvMap() *sync.Map {
	return a.agentRecvMap
}

// SetAgentRecvMap 实现 Application 接口。
func (a *application) SetAgentRecvMap(agentRecvMap *sync.Map) {
	a.agentRecvMap = agentRecvMap
}

// GetDBManager implements Application.
func (a *application) GetDBManager() DBManager {
	return a.dbManager
}

// SetDBManager implements Application.
func (a *application) SetDBManager(dbManager DBManager) {
	a.dbManager = dbManager
}

// GetAgentLogManager implements Application.
func (a *application) GetAgentLogManager() AgentLogManager {
	return a.agentLogManager
}

// SetAgentLogManager implements Application.
func (a *application) SetAgentLogManager(agentLogManager AgentLogManager) {
	a.agentLogManager = agentLogManager
}

// GetShellPTYMgr implements Application.
func (a *application) GetShellPTYMgr() ShellPTYMgr {
	return a.shellPTYMgr
}

// GetTunnelMgr implements Application.
func (a *application) GetTunnelMgr() TunnelMgr {
	return a.tunnelMgr
}

// GetStreamLogHookMgr implements Application.
func (a *application) GetStreamLogHookMgr() StreamLogHookMgr {
	return a.streamLogHookMgr
}

// GetWireGuardManager implements Application.
func (a *application) GetWireGuardManager() WireGuardManager {
	return a.wireGuardManager
}

// SetWireGuardManager implements Application.
func (a *application) SetWireGuardManager(wireGuardManager WireGuardManager) {
	a.wireGuardManager = wireGuardManager
}

// SetShellPTYMgr implements Application.
func (a *application) SetShellPTYMgr(shellPTYMgr ShellPTYMgr) {
	a.shellPTYMgr = shellPTYMgr
}

// SetTunnelMgr implements Application.
func (a *application) SetTunnelMgr(tunnelMgr TunnelMgr) {
	a.tunnelMgr = tunnelMgr
}

// SetStreamLogHookMgr implements Application.
func (a *application) SetStreamLogHookMgr(streamLogHookMgr StreamLogHookMgr) {
	a.streamLogHookMgr = streamLogHookMgr
}

// GetNetworkTopologyCache implements Application.
func (a *application) GetNetworkTopologyCache() NetworkTopologyCache {
	return a.networkTopologyCache
}

// SetNetworkTopologyCache implements Application.
func (a *application) SetNetworkTopologyCache(networkTopologyCache NetworkTopologyCache) {
	a.networkTopologyCache = networkTopologyCache
}

// GetRouteStateCache implements Application.
func (a *application) GetRouteStateCache() RouteStateCache {
	return a.routeStateCache
}

// SetRouteStateCache implements Application.
func (a *application) SetRouteStateCache(routeStateCache RouteStateCache) {
	a.routeStateCache = routeStateCache
}

func (a *application) GetControlConnections() ControlConnections { return a.controlConnections }
func (a *application) SetControlConnections(connections ControlConnections) {
	a.controlConnections = connections
}

func (a *application) GetAgentController() AgentController { return a.agentController }

func (a *application) SetAgentController(controller AgentController) { a.agentController = controller }

// GetAgentMetricsCache 返回 Master 注入的节点指标缓存。
func (a *application) GetAgentMetricsCache() AgentMetricsCache { return a.agentMetricsCache }

// SetAgentMetricsCache 在应用启动时注入节点指标缓存。
func (a *application) SetAgentMetricsCache(cache AgentMetricsCache) { a.agentMetricsCache = cache }

func (a *application) GetFRPClientRuntimeCache() FRPClientRuntimeCache {
	return a.frpClientRuntimeCache
}

func (a *application) SetFRPClientRuntimeCache(cache FRPClientRuntimeCache) {
	a.frpClientRuntimeCache = cache
}

func (a *application) GetFRPServerRuntimeCache() FRPServerRuntimeCache {
	return a.frpServerRuntimeCache
}

func (a *application) SetFRPServerRuntimeCache(cache FRPServerRuntimeCache) {
	a.frpServerRuntimeCache = cache
}

func (a *application) GetWorkerRuntimeCache() WorkerRuntimeCache { return a.workerRuntimeCache }

func (a *application) SetWorkerRuntimeCache(cache WorkerRuntimeCache) { a.workerRuntimeCache = cache }
