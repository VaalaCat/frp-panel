package defs

import (
	"time"
)

const (
	AuthorizationKey    = "authorization"
	SetAuthorizationKey = "x-set-authorization"
	MsgKey              = "msg"
	UserIDKey           = "x-vaala-userid"
	EndpointKey         = "endpoint"
	IpAddrKey           = "ipaddr"
	HeaderKey           = "header"
	MethodKey           = "method"
	UAKey               = "User-Agent"
	ContentTypeKey      = "Content-Type"
	TraceIDKey          = "TraceID"
	TokenKey            = "token"
	FRPAuthTokenKey     = "token"
	ErrKey              = "err"
	UserInfoKey         = "x-vaala-userinfo"
	FRPClientIDKey      = "x-vaala-frp-client-id"

	TunnelWebSocketCloseWriteControl = "frp-panel.tunnel.close-write.v1"
)

const (
	ErrInvalidRequest   = "invalid request"
	ErrUserInfoNotValid = "user info not valid"
	ErrInternalError    = "internal error"
	ErrParamNotValid    = "param not valid"
	ErrDB               = "database error"
	ErrNotFound         = "data not found"
	ErrCodeNotFound     = "code not found"
	ErrCodeAlreadyUsed  = "code already used"
)

const (
	ReqSuccess = "success"
)

const (
	TimeLayout = time.RFC3339
)

const (
	StatusPending = "pending"
	StatusSuccess = "success"
	StatusFailed  = "failed"
	StatusDone    = "done"
)

const (
	DefaultAdminUserID = 1
	MasterServiceName  = "frpp-master-v02"
	AgentServiceName   = "frpp-agent-v02"
	DefaultRPCWSPath   = "/api/v2/wsgrpc"
)

const (
	LocalHost            = "127.0.0.1"
	FRP_Plugin_Multiuser = "multiuser"
)

const (
	PullConfigDuration = 30 * time.Second

	ReportWireGuardRuntimeInfoDuration = 60 * time.Second

	AppStartTimeout = 5 * time.Minute
)

const (
	CurEnvPath = ".env"
	SysEnvPath = "/etc/frpp-v02/.env"
)

const (
	DBRoleDefault = "default"
	DBRoleLogDB   = "logdb"
)

const (
	DBTypeSQLite3  = "sqlite3"
	DBTypeMysql    = "mysql"
	DBTypePostgres = "postgres"
)

const (
	UserRole_Admin  = "admin"
	UserRole_Normal = "normal"
	CapFileName     = "workerd.capnp"
	WorkerInfoPath  = "workers"
	WorkerCodePath  = "src"
	DBTypeSqlite    = "sqlite"

	DefaultHostName       = "127.0.0.1"
	DefaultNodeName       = "default"
	DefaultExternalPath   = "/"
	DefaultEntry          = "entry.js"
	DefaultSocketTemplate = "unix-abstract:/tmp/frpp-v02-worker-%s.sock"
	DefaultCode           = `export default {
  async fetch(req, env) {
    try {
		let resp = new Response("worker: " + req.url + " is online! -- " + new Date())
		return resp
	} catch(e) {
		return new Response(e.stack, { status: 500 })
	}
  }
};`

	DefaultConfigTemplate = `using Workerd = import "/workerd/workerd.capnp";

const config :Workerd.Config = (
  services = [
    (name = "{{.WorkerId}}", worker = .v{{.WorkerId}}Worker),
  ],

  sockets = [
    (
      name = "{{.WorkerId}}",
      address = "{{.Socket.Address}}",
      http=(),
      service="{{.WorkerId}}"
    ),
  ]
);

const v{{.WorkerId}}Worker :Workerd.Worker = (
  modules = [
    (name = "{{.CodeEntry}}", esModule = embed "src/{{.CodeEntry}}"),
  ],
  compatibilityDate = "2023-04-03",
);`
)

type TokenStatus string

const (
	TokenStatusActive   TokenStatus = "active"
	TokenStatusInactive TokenStatus = "inactive"
	TokenStatusRevoked  TokenStatus = "revoked"
)

const (
	KeyNodeName    = "node_name"
	KeyNodeSecret  = "node_secret"
	KeyNodeProto   = "node_proto"
	KeyWorkerProto = "worker_proto"
)

type WorkerStatus string

const (
	WorkerStatus_Unknown  WorkerStatus = "unknown"
	WorkerStatus_Running  WorkerStatus = "running"
	WorkerStatus_Inactive WorkerStatus = "inactive"
)

const (
	FrpProxyAnnotationsKey_Ingress           = "ingress"
	FrpProxyAnnotationsKey_WorkerId          = "worker_id"
	FrpProxyAnnotationsKey_LoadBalancerGroup = "load_balancer_group"
)

const (
	PlaceholderPrivateKey         = "<REPLACE_WITH_YOUR_PRIVATE_KEY>"
	PlaceholderPeerVPNAddressCIDR = "<PEER_VPN_IP_ADDRESS/PREFIX>"
)

const (
	DefaultDeviceMTU           uint32 = 1400
	DefaultPersistentKeepalive uint32 = 25
)

var VaalaMagicBytes = []byte("vaala-ping")

const VaalaMagicBytesCookie = uint32(1630367849)

const (
	DefaultWSHandlerPath = "/api/x-vaala-transport/ws"
)

const (
	// WireGuard 后端类型与成员类型(spec §3 两个正交维度)
	WGBackendEmbedded = "embedded"
	WGBackendKernel   = "kernel"
	WGMemberManaged   = "managed"
	WGMemberExternal  = "external"
	// 传输能力名(与 multibind.TransportNameForEndpoint 的返回值、TransportStats key 一致)
	TransportUDP = "udp"
	TransportWS  = "ws"
)
