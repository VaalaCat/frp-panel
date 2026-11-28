package app

import (
	"context"
	"time"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/utils"
	"github.com/VaalaCat/frp-panel/utils/logger"
	"github.com/casbin/casbin/v2"

	"github.com/fatedier/frp/client/proxy"
	v1 "github.com/fatedier/frp/pkg/config/v1"
	"gorm.io/gorm"
)

// GeoIPResolver 查询 IP 地址对应的位置。
type GeoIPResolver interface {
	// Lookup 返回 IP 对应的地理位置及来源。
	Lookup(ipStr string) *pb.GeoLocation
}

// biz/common/stream_log.go
type StreamLogHookMgr interface {
	OpenHistory() error
	Start(ctx context.Context, sessionID string, query *logger.LogQuery, send func(string) error, closeStream func()) error
	SetHistory(*logger.LogHistory)
	Stop(sessionID string)
	Close()
}

// utils/sync.go
type SyncMap[K comparable, V any] interface {
	Clone() utils.SyncMap[K, V]
	Delete(key K)
	Grow(size int)
	Keys() []K
	Len() (l int)
	Load(key K) (value V, loaded bool)
	LoadAndDelete(key K) (value V, loaded bool)
	LoadOrStore(key K, value V) (actual V, loaded bool)
	Range(f func(key K, value V) (shouldContinue bool))
	Store(key K, value V)
	Values() []V
}

type GoSyncMap interface {
	Clear()
	CompareAndDelete(key any, old any) (deleted bool)
	CompareAndSwap(key any, old any, new any) (swapped bool)
	Delete(key any)
	Load(key any) (value any, ok bool)
	LoadAndDelete(key any) (value any, loaded bool)
	LoadOrStore(key any, value any) (actual any, loaded bool)
	Range(f func(key any, value any) bool)
	Store(key any, value any)
	Swap(key any, value any) (previous any, loaded bool)
}

// biz/master/shell/mgr.go
type ShellPTYMgr interface {
	Reserve(sessionID, expectedAgentID string) error
	Attach(sessionID, authenticatedAgentID string, stream pb.Master_PTYConnectServer) (<-chan struct{}, error)
	WaitForStream(ctx context.Context, sessionID string) (pb.Master_PTYConnectServer, error)
	Cancel(sessionID string)
}

// biz/master/tunnel/mgr.go
type TunnelMgr interface {
	Reserve(sessionID, expectedAgentID string) error
	Attach(sessionID, authenticatedAgentID string, stream pb.Master_TunnelServer) (<-chan struct{}, error)
	WaitForStream(ctx context.Context, sessionID string) (pb.Master_TunnelServer, error)
	Cancel(sessionID string)
}

type AgentLogSubscription interface {
	Logs() <-chan string
	Received(string)
	Done() <-chan struct{}
	Push(logLine string) bool
}

// biz/master/streamlog/collect_log.go
type AgentLogManager interface {
	Subscribe(agentID, sessionID string) (AgentLogSubscription, error)
	Attach(agentID, sessionID string) (AgentLogSubscription, error)
	StopIfCurrent(agentID string, subscription AgentLogSubscription) bool
}

// models/db.go
type DBManager interface {
	GetDB(dbType string, dbRole string) *gorm.DB
	GetDefaultDB() *gorm.DB
	// GetLogDB 取统计库连接。
	GetLogDB() *gorm.DB
	SetDB(dbType string, dbRole string, db *gorm.DB)
	RemoveDB(dbType string, dbRole string)
	SetDebug(bool)
	Init()
	// InitSplit 分别迁移核心库与统计库。
	InitSplit() error
}

type ControlConnections interface {
	Get(agentID string) *defs.Connector
	Register(connector *defs.Connector, acknowledge func() error) error
	Publish(*defs.Connector)
	RemoveIfCurrent(agentID string, expected *defs.Connector) bool
	AgentAddr(agentID string) string
	ConnectTime(agentID string) (time.Time, bool)
	GetLastSeenAt(agentID string) (time.Time, bool)
	AgentConnection(agentID string) *pb.AgentConnectionInfo
}

type Service interface {
	Run()
	Stop()
}

// services/frpc/frpc_service.go
type FRPClientService interface {
	Run(context.Context) error
	Update([]v1.ProxyConfigurer, []v1.VisitorConfigurer) error
	AddProxy(v1.ProxyConfigurer) error
	AddVisitor(v1.VisitorConfigurer) error
	RemoveProxy(v1.ProxyConfigurer) error
	RemoveVisitor(v1.VisitorConfigurer) error
	GetProxyStatus(string) (*proxy.WorkingStatus, bool)
	GetCommonCfg() *v1.ClientCommonConfig
	GetProxyCfgs() map[string]v1.ProxyConfigurer
	GetVisitorCfgs() map[string]v1.VisitorConfigurer
}

// AgentController 独立运行托管业务同步和状态报告；请求方法只合并触发。
type AgentController interface {
	Run(context.Context)
	RequestSync()
	RequestReport()
}

// services/agentrpc/rpc_service.go
type AgentRPCHandler interface {
	GetSessionID() string
	Run()
	Stop()
	GetCli() MasterClient
}

// FRPClientInstance 仅在 WithClientLock 的串行回调内有效。
// 不得在回调外保留实例或 RuntimeInfo 返回的指针，也不得在回调内调用同一实例 ID 的 Manager 方法。
type FRPClientInstance interface {
	Running() bool
	Get() FRPClientService
	Add(FRPClientService)
	Run(context.Context)
	Stop()
	RuntimeInfo() *pb.FRPClientRuntimeInfo
	CurrentConfig() *defs.FRPClientConfig
	SetCurrentConfig(*defs.FRPClientConfig)
}

type FRPClientManager interface {
	TryGetRuntime(frpClientID string) (*pb.FRPClientRuntimeInfo, bool)
	WithClientLock(frpClientID string, fn func(FRPClientInstance) error) error
	GetRuntimeInfo(frpClientID string) (*pb.FRPClientRuntimeInfo, bool)
	Add(frpClientID string, service FRPClientService)
	Get(frpClientID string) FRPClientService
	Delete(frpClientID string)
	Run(context.Context, string) // 不阻塞
	Stop(frpClientID string)
	StopAll()
	DeleteAll()
	RunAll(context.Context)
	List() []string
}

// FRPServerInstance 仅在 WithServerLock 的串行回调内有效。
// 不得在回调外保留实例或 RuntimeInfo 返回的指针，也不得在回调内调用同一实例 ID 的 Manager 方法。
type FRPServerInstance interface {
	Running() bool
	Get() FRPServerService
	Add(FRPServerService)
	Run(context.Context)
	Stop()
	RuntimeInfo() *pb.FRPServerRuntimeInfo
	CurrentConfig() *v1.ServerConfig
	SetCurrentConfig(*v1.ServerConfig)
}

type FRPServerManager interface {
	TryGetRuntime(frpServerID string) (*pb.FRPServerRuntimeInfo, bool)
	WithServerLock(frpServerID string, fn func(FRPServerInstance) error) error
	GetRuntimeInfo(frpServerID string) (*pb.FRPServerRuntimeInfo, bool)
	Add(serverID string, frpServerService FRPServerService)
	Get(serverID string) FRPServerService
	Delete(serverID string)
	Set(serverID string, frpServerService FRPServerService)
	Run(context.Context, string) // 不阻塞
	Stop(serverID string)
	StopAll()
	DeleteAll()
	RunAll(context.Context)
	List() []string
}

type FRPServerService interface {
	Run(context.Context) error
	Stop()
	GetCommonCfg() *v1.ServerConfig
	GetPlatformAuth() *pb.FRPServerAuth
	UpdatePlatformAuth(*pb.FRPServerAuth) error
}

// rpc/master.go
type MasterClient interface {
	Call() pb.MasterClient
}

// services/rbac/perm_manager.go
type PermissionManager interface {
	AddUserToGroup(userID int, groupID string, tenantID int) (bool, error)
	CheckPermission(userID int, objType defs.RBACObj, objID string, action defs.RBACAction, tenantID int) (bool, error)
	Enforcer() *casbin.Enforcer
	GrantGroupPermission(groupID string, objType defs.RBACObj, objID string, action defs.RBACAction, tenantID int) (bool, error)
	GrantUserPermission(userID int, objType defs.RBACObj, objID string, action defs.RBACAction, tenantID int) (bool, error)
	RemoveUserFromGroup(userID int, groupID string, tenantID int) (bool, error)
	RevokeGroupPermission(groupID string, objType defs.RBACObj, objID string, action defs.RBACAction, tenantID int) (bool, error)
	RevokeUserPermission(userID int, objType defs.RBACObj, objID string, action defs.RBACAction, tenantID int) (bool, error)
}

// services/workerd/exec_manager.go
type WorkerExecManager interface {
	RunCmd(workerId string, cwd string, argv []string)
	ExitCmd(workerId string)
	ExitAllCmd()
	UpdateBinaryPath(path string)
}

// services/workerd/workerd.go
type WorkerController interface {
	RunWorker(c *Context)
	StopWorker(c *Context)
	// GetWorkerStatus(c *Context) defs.WorkerStatus
	GarbageCollect()
	Init(c *Context) error
}

// services/workerd/workers_manager.go
type WorkersManager interface {
	ApplyWorker(ctx *Context, worker *pb.Worker) error
	RedeployWorker(ctx *Context, worker *pb.Worker) error
	RecordWorkerApplyError(ctx *Context, workerID string, attemptedVersion int64, applyErr error)
	DeleteWorker(ctx *Context, workerID string) error
	StopAllWorkers(ctx *Context)
	DeleteAllWorkers(ctx *Context)
	ListWorkers() []string
	GetWorkerRuntime(ctx *Context, workerID string) (*pb.WorkerRuntimeInfo, bool)
	GetWorker(ctx *Context, id string) (WorkerController, bool)
	RunWorker(ctx *Context, id string, worker WorkerController) error
	StopWorker(ctx *Context, id string) error
	GetWorkerStatus(ctx *Context, id string) (defs.WorkerStatus, error)
	// install workerd bin to workerd bin path, if not specified, use default path /usr/local/bin/workerd
	InstallWorkerd(ctx *Context, url string, path string) (string, error)
}

// services/wg/wireguard_manager.go
type WireGuardManager interface {
	// CreateService 使用给定的配置初始化一个新的 WireGuard 并记录
	// 服务创建后不会自动启动
	CreateService(cfg *defs.WireGuardConfig) (WireGuard, error)

	// StartService 启动之前添加的 WireGuard
	StartService(interfaceName string) error

	GetService(interfaceName string) (WireGuard, bool)

	StopService(interfaceName string) error

	GetAllServices() []WireGuard

	// RemoveService 停止并移除一个 WireGuard
	RemoveService(interfaceName string) error

	// StopAllServices 停止所有 WireGuard
	// 返回一个 interfaceName 到 error 的映射，记录停止失败的服务
	StopAllServices() map[string]error

	RestartService(interfaceName string) error

	// Start 启动 WireGuardManager 本身
	Start()
	Stop()
}

type WireGuardDiffPeersResponse struct {
	AddPeers    []*defs.WireGuardPeerConfig
	RemovePeers []*defs.WireGuardPeerConfig
}

// services/wg/wireguard.go
type WireGuard interface {
	Start() error
	Stop() error

	// Peer相关
	AddPeer(peer *defs.WireGuardPeerConfig) error
	RemovePeer(peerNameOrPk string) error
	GetPeer(peerNameOrPk string) (*defs.WireGuardPeerConfig, error)
	UpdatePeer(peer *defs.WireGuardPeerConfig) error
	ListPeers() ([]*defs.WireGuardPeerConfig, error)
	PatchPeers(newPeers []*defs.WireGuardPeerConfig) (*WireGuardDiffPeersResponse, error)

	// Interface相关
	GetIfceConfig() (*defs.WireGuardConfig, error)
	GetBaseIfceConfig() *defs.WireGuardConfig
	NeedRecreate(newCfg *defs.WireGuardConfig) bool

	// Config相关
	GenWGConfig() (string, error) // unimplemented
	GetWGRuntimeInfo() (*pb.WGDeviceRuntimeInfo, error)
	UpdateAdjs(adjs map[uint32]*pb.WireGuardLinks) error
}

type NetworkTopologyCache interface {
	GetRuntimeInfo(wireguardId uint) (*pb.WGDeviceRuntimeInfo, bool)
	GetRuntimeSummary(wireguardId uint) *pb.WireGuardRuntimeSummary
	SetRuntimeInfo(wireguardId uint, runtimeInfo *pb.WGDeviceRuntimeInfo)
	DeleteRuntimeInfo(wireguardId uint)
	GetLatencyMs(fromWGID, toWGID uint) (uint32, bool)
	GetRelayCapable(wireguardId uint) bool
	GetPeerRates(wireguardId uint) map[string]RateInfo
}

// RouteStateCache 存 per-network 的路由状态（冷却复用 + 变更检测），实现见 services/wg.
// 定义在 app 包（存 any）而非 services/wg，是为了避免 wg → app 的 import 环：
// app 不能 import services/wg，但 services/wg 需要把这个接口挂到 Application 上。
// wg 侧对 WithLock/OnChange 收发的 any 做类型断言为 *wg.RouteState / *wg.RouteChange。
type RouteStateCache interface {
	// WithLock 对 networkID 串行执行 fn；fn 收到上次状态（可能 nil）并返回新状态用于存储。
	WithLock(networkID uint, fn func(prev any) (next any, err error)) (any, error)
	// GetNetworkSnapshot 返回已发布的只读快照及其是否存在。
	GetNetworkSnapshot(networkID uint) (any, bool)
	// OnChange 注册变更回调（payload 为 *wg.RouteChange）。
	OnChange(cb func(payload any))
	// EmitChange 由 wg 包在检测到 PlanHash 变化时调用。
	EmitChange(payload any)
}

// RateInfo 是某个 peer 在最近两次采样之间的速率快照。
// 定义在 app 包而非 services/wg，是为了避免 wg → app 的 import 环
// （app 不能 import services/wg，但 services/wg 需要引用这个类型作为接口方法签名）。
type RateInfo struct {
	TxBps, RxBps float64
	SampledAt    time.Time
}

// AgentMetricsCache 保存各节点最近的主机资源样本。
type AgentMetricsCache interface {
	Save(agentID, sessionID string, seq uint64, metrics *pb.AgentMetrics) error
	Latest(agentID string) *pb.AgentMetricsSample
	Samples(agentID string) []*pb.AgentMetricsSample
	Delete(agentID string)
}

// FRPClientRuntimeCache 保存 Master 最近收到的 FRPC 运行快照。
type FRPClientRuntimeCache interface {
	LockResource(frpClientID string) func()
	Save(agentID, sessionID string, sequence uint64, runtime *pb.FRPClientRuntimeInfo) error
	Get(agentID, frpClientID string) *defs.FRPClientRuntimeRecord
	Delete(agentID, frpClientID string)
}

// FRPServerRuntimeCache 保存 Master 最近收到的 FRPS 运行快照。
type FRPServerRuntimeCache interface {
	LockResource(frpServerID string) func()
	Save(agentID, sessionID string, sequence uint64, runtime *pb.FRPServerRuntimeInfo) error
	Get(agentID, frpServerID string) *defs.FRPServerRuntimeRecord
	Delete(agentID, frpServerID string)
}

// WorkerRuntimeCache 保存 Master 最近收到的 Worker 运行信息。
type WorkerRuntimeCache interface {
	LockResource(workerID string) func()
	Save(agentID, sessionID string, sequence uint64, runtimeInfo *pb.WorkerRuntimeInfo) error
	Get(agentID, workerID string) *defs.WorkerRuntimeRecord
	Delete(agentID, workerID string)
}
