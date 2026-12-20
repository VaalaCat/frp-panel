package models

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"time"

	"github.com/VaalaCat/frp-panel/pb"
	"github.com/samber/lo"
	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"
	"gorm.io/datatypes"
	"gorm.io/gorm"
)

type WireGuard struct {
	gorm.Model
	*WireGuardEntity

	Agent   *Agent   `json:"agent,omitempty" gorm:"belongsTo:Agent;foreignKey:AgentID;references:AgentID"`
	Network *Network `json:"network,omitempty" gorm:"foreignKey:NetworkID;references:ID"`

	AdvertisedEndpoints []*Endpoint      `json:"advertised_endpoints,omitempty" gorm:"foreignKey:WireGuardID;constraint:OnUpdate:CASCADE,OnDelete:CASCADE;"`
	WireGuardLinks      []*WireGuardLink `json:"wireguard_links,omitempty" gorm:"foreignKey:FromWireGuardID;references:ID;constraint:OnUpdate:CASCADE,OnDelete:CASCADE;"`
	// AccessPoint 是 external 成员指向其接入点(另一条 managed WireGuard 行)的自引用关联,
	// 只为了让 AutoMigrate 生成 access_point_wg_id -> wireguards.id 外键(D-ap 的 DB 层兜底);
	// 代码里查询接入点仍然走 dao.GetWireGuardByID(AccessPointWGID),不通过这个字段。
	AccessPoint *WireGuard `json:"-" gorm:"foreignKey:AccessPointWGID;references:ID"`
}

type WireGuardEntity struct {
	UUID string `gorm:"type:varchar(36);uniqueIndex"`
	// Name 是宿主机本地的接口设备名(FromPB: Name <- pb interface_name),因此唯一性只在
	// 单个 Agent 内成立——不同机器各自把接口叫 wg0 是最自然的用法,必须允许。这也正是
	// 代码依赖的自然键:AdminGetWireGuardByAgentIDAndInterfaceName 按 (agent_id,
	// interface_name) 取单行,若不在此维度上唯一,该查询就会歧义。与同结构体的
	// idx_agent_id_listen_port / idx_agent_id_ws_listen_port 同族(均为"同 Agent 内
	// 设备级唯一");external 成员 agent_id 为 NULL,与它们一样天然不受此约束。
	Name     string `gorm:"type:varchar(255);uniqueIndex:idx_agent_id_name"`
	UserId   uint32 `gorm:"index"`
	TenantId uint32 `gorm:"index"`

	PrivateKey   string `json:"private_key" gorm:"type:varchar(255)"`
	DisplayName  string `json:"display_name" gorm:"type:varchar(255);not null;default:'';uniqueIndex:idx_network_display_name"`
	LocalAddress string `json:"local_address" gorm:"type:varchar(255);uniqueIndex:idx_network_local_address"`
	ListenPort   uint32 `json:"listen_port" gorm:"uniqueIndex:idx_agent_id_listen_port"`
	InterfaceMtu uint32 `json:"interface_mtu"`

	DnsServers GormArray[string] `json:"dns_servers" gorm:"type:varchar(255)"`
	AgentID    *string           `gorm:"type:varchar(64);uniqueIndex:idx_agent_id_name;uniqueIndex:idx_agent_id_listen_port;uniqueIndex:idx_agent_id_ws_listen_port"`
	NetworkID  uint              `gorm:"index;uniqueIndex:idx_network_display_name,priority:1;uniqueIndex:idx_network_local_address,priority:1"`
	Tags       GormArray[string] `json:"tags" gorm:"type:varchar(255)"`

	WsListenPort uint32 `json:"ws_listen_port" gorm:"uniqueIndex:idx_agent_id_ws_listen_port"`
	UseGvisorNet bool   `json:"use_gvisor_net"`

	// 二期:数据面后端与成员类型(spec §4/§5)
	BackendType string `json:"backend_type" gorm:"type:varchar(16);default:'embedded'"` // "embedded" | "kernel"
	MemberKind  string `json:"member_kind" gorm:"type:varchar(16);default:'managed'"`   // "managed" | "external"
	// PublicKey 仅 external 且用户提交公钥模式时非空;此时 PrivateKey 为空
	PublicKey       string `json:"public_key" gorm:"type:varchar(255)"`
	AccessPointWGID *uint  `json:"access_point_wg_id" gorm:"index"` // external 必填:接入点成员 ID,managed 恒为 NULL
	// AdvertisedRoutes 宣告子网:经该成员可达的、网络 CIDR 之外的子网(spec §6)
	AdvertisedRoutes           GormArray[string] `json:"advertised_routes" gorm:"type:varchar(1024)"`
	AdvertisedRoutesMasquerade bool              `json:"advertised_routes_masquerade"`
	// ConfGeneratedAt 最近一次导出 external conf 的时间,用于"配置已过期"判断(spec §5.3)
	ConfGeneratedAt *time.Time `json:"conf_generated_at"`
}

func (*WireGuard) TableName() string {
	return "wireguards"
}

// AgentIDOrEmpty 返回 AgentID 的字符串值,nil(external/未绑定)时返回空串——供 pb 序列化边界、
// 日志、哈希等只需要"内容"而非"是否绑定"语义的场景使用。判断"是否 external"请用 MemberKind
// (或在已知上下文里判断 == nil),不要用本方法返回值是否为空来做业务分支。
func (w *WireGuardEntity) AgentIDOrEmpty() string {
	if w == nil || w.AgentID == nil {
		return ""
	}
	return *w.AgentID
}

// AccessPointWGIDOrZero 返回 AccessPointWGID 的值,nil(managed 成员,无接入点)时返回 0——
// 供 pb 序列化边界使用。
func (w *WireGuardEntity) AccessPointWGIDOrZero() uint {
	if w == nil || w.AccessPointWGID == nil {
		return 0
	}
	return *w.AccessPointWGID
}

// nilIfEmpty 把 pb 的空串规整成 DB 侧的 NULL(D-nul):FromPB 是 AgentID 唯一的写入口,
// 由它统一做这层翻译,调用方不需要重复判空。
func nilIfEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func (w *WireGuard) GetTags() []string {
	return w.Tags
}

func (w *WireGuard) GetID() uint {
	return uint(w.ID)
}

func ParseIPOrCIDRWithNetip(s string) (netip.Addr, netip.Prefix, error) {
	if prefix, err := netip.ParsePrefix(s); err == nil {
		return prefix.Addr(), prefix, nil
	}

	if addr, err := netip.ParseAddr(s); err == nil {
		return addr, netip.Prefix{}, nil
	}

	return netip.Addr{}, netip.Prefix{}, errors.New("invalid ip or cidr")
}

// DerivePublicKey 返回成员公钥:PublicKey 字段非空时直接解析使用(external 用户提交公钥模式),
// 否则由 PrivateKey 派生;两者皆空报错(spec §5.1)。
func (w *WireGuardEntity) DerivePublicKey() (string, error) {
	if w.PublicKey != "" {
		key, err := wgtypes.ParseKey(w.PublicKey)
		if err != nil {
			return "", fmt.Errorf("parse public key for %q: %w", w.Name, err)
		}
		return key.String(), nil
	}
	if w.PrivateKey == "" {
		return "", fmt.Errorf("wireguard %q has neither public key nor private key", w.Name)
	}
	key, err := wgtypes.ParseKey(w.PrivateKey)
	if err != nil {
		return "", fmt.Errorf("parse private key for %q: %w", w.Name, err)
	}
	return key.PublicKey().String(), nil
}

// AsBasePeerConfig 将 WireGuard 配置转换为 Peer 配置
// specifiedEndpoint: 可选参数，用于指定使用的 Endpoint。如果为 nil，则使用第一个 AdvertisedEndpoint
func (w *WireGuard) AsBasePeerConfig(specifiedEndpoint *Endpoint) (*pb.WireGuardPeerConfig, error) {
	pubKey, err := w.DerivePublicKey()
	if err != nil {
		return nil, errors.Join(errors.New("derive public key error"), err)
	}
	addr, localIPPrefix, err := ParseIPOrCIDRWithNetip(w.LocalAddress)
	if err != nil {
		return nil, errors.Join(errors.New("parse local address error"), err)
	}

	localIPPrefixAllowed := netip.PrefixFrom(localIPPrefix.Addr(), 32)

	resp := &pb.WireGuardPeerConfig{
		Id:                  uint32(w.ID),
		AgentId:             w.AgentIDOrEmpty(),
		UserId:              w.UserId,
		TenantId:            w.TenantId,
		PublicKey:           pubKey,
		AllowedIps:          []string{localIPPrefixAllowed.String()},
		PersistentKeepalive: 20,
		Tags:                w.Tags,
		VirtualIp:           addr.String(),
		ListenPort:          w.ListenPort,
		WsListenPort:        w.WsListenPort,
		UseGvisorNet:        w.UseGvisorNet,
	}

	// 优先使用指定的 Endpoint
	if specifiedEndpoint != nil {
		resp.Endpoint = specifiedEndpoint.ToPB()
	} else if len(w.AdvertisedEndpoints) > 0 {
		// 否则使用第一个 AdvertisedEndpoint
		resp.Endpoint = w.AdvertisedEndpoints[0].ToPB()
	}

	return resp, nil
}

func (w *WireGuard) FromPB(pb *pb.WireGuardConfig) {
	w.Model = gorm.Model{}
	w.WireGuardEntity = &WireGuardEntity{}

	w.Model.ID = uint(pb.GetId())
	w.UUID = pb.GetUuid()

	w.Name = pb.GetInterfaceName()
	w.UserId = pb.GetUserId()
	w.TenantId = pb.GetTenantId()
	w.PrivateKey = pb.GetPrivateKey()
	w.DisplayName = strings.TrimSpace(pb.GetDisplayName())
	w.LocalAddress = pb.GetLocalAddress()
	w.ListenPort = pb.GetListenPort()
	w.InterfaceMtu = pb.GetInterfaceMtu()
	w.DnsServers = GormArray[string](pb.GetDnsServers())
	w.AgentID = nilIfEmpty(pb.GetAgentId())
	w.NetworkID = uint(pb.GetNetworkId())
	w.Tags = GormArray[string](pb.GetTags())
	w.WsListenPort = pb.GetWsListenPort()
	w.UseGvisorNet = pb.GetUseGvisorNet()
	w.AdvertisedEndpoints = make([]*Endpoint, 0, len(pb.GetAdvertisedEndpoints()))
	for _, e := range pb.GetAdvertisedEndpoints() {
		endpointModel := &Endpoint{}
		endpointModel.FromPB(e)
		w.AdvertisedEndpoints = append(w.AdvertisedEndpoints, endpointModel)
	}

	w.BackendType = pb.GetBackendType()
	w.MemberKind = pb.GetMemberKind()
	w.PublicKey = pb.GetPublicKey()
	w.AccessPointWGID = nilUintIfZero(uint(pb.GetAccessPointWgId()))
	w.AdvertisedRoutes = GormArray[string](pb.GetAdvertisedRoutes())
	w.AdvertisedRoutesMasquerade = pb.GetAdvertisedRoutesMasquerade()
}

func (w *WireGuard) ToPB() *pb.WireGuardConfig {
	if w == nil || w.WireGuardEntity == nil {
		return nil
	}
	out := &pb.WireGuardConfig{
		Id:            uint32(w.ID),
		Uuid:          w.UUID,
		AgentId:       w.AgentIDOrEmpty(),
		UserId:        uint32(w.UserId),
		TenantId:      uint32(w.TenantId),
		InterfaceName: w.Name,
		PrivateKey:    w.PrivateKey,
		DisplayName:   w.DisplayName,
		LocalAddress:  w.LocalAddress,
		ListenPort:    w.ListenPort,
		InterfaceMtu:  w.InterfaceMtu,
		DnsServers:    w.DnsServers,
		NetworkId:     uint32(w.NetworkID),
		Tags:          w.Tags,
		AdvertisedEndpoints: lo.Map(w.AdvertisedEndpoints, func(e *Endpoint, _ int) *pb.Endpoint {
			return e.ToPB()
		}),
		WsListenPort:               w.WsListenPort,
		UseGvisorNet:               w.UseGvisorNet,
		BackendType:                w.BackendType,
		MemberKind:                 w.MemberKind,
		PublicKey:                  w.PublicKey,
		AccessPointWgId:            uint32(w.AccessPointWGIDOrZero()),
		AdvertisedRoutes:           w.AdvertisedRoutes,
		AdvertisedRoutesMasquerade: w.AdvertisedRoutesMasquerade,
	}
	if w.Network != nil && w.Network.NetworkEntity != nil {
		out.NetworkName = w.Network.Name
		out.NetworkUuid = w.Network.UUID
	}
	if w.AccessPoint != nil && w.AccessPoint.WireGuardEntity != nil {
		out.AccessPointDisplayName = w.AccessPoint.DisplayName
		out.AccessPointUuid = w.AccessPoint.UUID
	}
	return out
}

type Network struct {
	gorm.Model
	*NetworkEntity

	WireGuard []*WireGuard `json:"wireguard,omitempty" gorm:"foreignKey:NetworkID;constraint:OnUpdate:CASCADE,OnDelete:CASCADE;"`
}

func (n *Network) FromPB(pbData *pb.Network) {
	n.Model = gorm.Model{}
	n.NetworkEntity = &NetworkEntity{}

	n.Model.ID = uint(pbData.GetId())
	n.UUID = pbData.GetUuid()
	n.Name = pbData.GetName()
	n.UserId = pbData.GetUserId()
	n.TenantId = pbData.GetTenantId()
	n.CIDR = pbData.GetCidr()
	n.ACL = JSON[*pb.AclConfig]{Data: pbData.GetAcl()}

	n.RoutingPolicyOverride = ParseRoutingPolicyOverride(pbData.GetRoutingPolicyOverride())
}

// ParseRoutingPolicyOverride 解析 proto 传输的 JSON 字符串；空串/非法 JSON 返回零值（= 使用默认参数）。
func ParseRoutingPolicyOverride(raw string) datatypes.JSONType[RoutingPolicyParams] {
	if raw == "" {
		return datatypes.JSONType[RoutingPolicyParams]{}
	}
	var params RoutingPolicyParams
	if err := json.Unmarshal([]byte(raw), &params); err != nil {
		return datatypes.JSONType[RoutingPolicyParams]{}
	}
	return datatypes.NewJSONType(params)
}

func (n *Network) ToPB() *pb.Network {
	var routingPolicyOverride string
	if raw, err := json.Marshal(n.RoutingPolicyOverride.Data()); err == nil {
		routingPolicyOverride = string(raw)
	}

	return &pb.Network{
		Id:                    uint32(n.ID),
		Uuid:                  n.UUID,
		UserId:                n.UserId,
		TenantId:              n.TenantId,
		Name:                  n.Name,
		Cidr:                  n.CIDR,
		Acl:                   n.ACL.Data,
		RoutingPolicyOverride: routingPolicyOverride,
	}
}

func (*Network) TableName() string {
	return "networks"
}

type NetworkEntity struct {
	UUID     string `gorm:"type:varchar(36);uniqueIndex"`
	Name     string `gorm:"type:varchar(255);index"`
	UserId   uint32 `gorm:"index"`
	TenantId uint32 `gorm:"index"`

	CIDR string              `gorm:"type:varchar(255);index"`
	ACL  JSON[*pb.AclConfig] `gorm:"type:text"`

	// RoutingPolicyOverride 允许按 Network 覆盖默认选路参数（PinnedEdgeDiscount 等），
	// 零值字段不生效，详见 services/wg.ApplyPolicyOverride。
	RoutingPolicyOverride datatypes.JSONType[RoutingPolicyParams] `gorm:"type:text"`
}

// RoutingPolicyParams 是 Network 级选路参数覆盖；json tag 全小写下划线，
// 与 idl/types_wg.proto 里 Network.routing_policy_override（JSON 字符串透传）保持一致。
type RoutingPolicyParams struct {
	PinnedEdgeDiscount     float64 `json:"pinned_edge_discount"`
	RouteSwitchCooldownSec uint32  `json:"route_switch_cooldown_sec"`
	LatencyBucketMs        uint32  `json:"latency_bucket_ms"`
	InverseBandwidthWeight float64 `json:"inverse_bandwidth_weight"`
}

type Endpoint struct {
	gorm.Model
	*EndpointEntity

	WireGuard *WireGuard `json:"wireguard,omitempty" gorm:"foreignKey:WireGuardID;references:ID"`
	Agent     *Agent     `json:"agent,omitempty" gorm:"belongsTo:Agent;foreignKey:AgentID;references:AgentID"`
}

type EndpointEntity struct {
	UUID string `gorm:"type:varchar(36);uniqueIndex"`
	Host string `gorm:"type:varchar(255);uniqueIndex:idx_agent_id_host_port_type"`
	Port uint32 `gorm:"uniqueIndex:idx_agent_id_host_port_type"`
	Uri  string
	Type string `gorm:"type:varchar(255);index;uniqueIndex:idx_agent_id_host_port_type"`

	WireGuardID *uint  `gorm:"index"`
	AgentID     string `gorm:"type:varchar(255);uniqueIndex:idx_agent_id_host_port_type"`

	TenantID int `json:"tenant_id" gorm:"not null;index;default:0"`
	UserID   int `json:"user_id" gorm:"not null;index;default:0"`
}

func (*Endpoint) TableName() string {
	return "endpoints"
}

// nilUintIfZero 把 pb 的 0 值规整成 DB 侧的 NULL(D-nul 对 uint 哨兵字段的统一处理):
// Endpoint.WireGuardID / WireGuardLink.ToEndpointID / WireGuardEntity.AccessPointWGID 共用。
func nilUintIfZero(v uint) *uint {
	if v == 0 {
		return nil
	}
	return &v
}

// WireGuardIDOrZero 返回 WireGuardID 的值,nil(未绑定)时返回 0——供 pb 序列化边界使用。
func (e *EndpointEntity) WireGuardIDOrZero() uint {
	if e == nil || e.WireGuardID == nil {
		return 0
	}
	return *e.WireGuardID
}

func (e *Endpoint) ToPB() *pb.Endpoint {
	if e == nil || e.EndpointEntity == nil {
		return nil
	}

	out := &pb.Endpoint{
		Id:          uint32(e.ID),
		Uuid:        e.UUID,
		Host:        e.Host,
		Port:        e.Port,
		AgentId:     e.AgentID,
		WireguardId: uint32(e.WireGuardIDOrZero()),
		Uri:         e.Uri,
		Type:        e.Type,
	}
	if e.WireGuard != nil && e.WireGuard.WireGuardEntity != nil {
		out.WireguardDisplayName = e.WireGuard.DisplayName
		out.WireguardUuid = e.WireGuard.UUID
	}
	return out
}

func (e *Endpoint) FromPB(pbData *pb.Endpoint) {
	e.Model = gorm.Model{}
	e.EndpointEntity = &EndpointEntity{}

	e.Model.ID = uint(pbData.GetId())
	e.UUID = pbData.GetUuid()
	e.Host = pbData.GetHost()
	e.Port = pbData.GetPort()
	e.AgentID = pbData.GetAgentId()
	e.WireGuardID = nilUintIfZero(uint(pbData.GetWireguardId()))
	e.Uri = pbData.GetUri()
	e.Type = pbData.GetType()
}
