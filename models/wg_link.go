package models

import (
	"github.com/VaalaCat/frp-panel/pb"
	"gorm.io/gorm"
)

// WireGuardLink 描述同一 Network 下两个 WireGuard 节点之间的有向链路与其指标。
// 语义：从 FromWireGuardID 指向 ToWireGuardID 的传输路径，
// UpBandwidthMbps 表示从 From -> To 的可用上行带宽；LatencyMs 为单向时延。
// 如需双向链路，请创建两条对向记录。
type WireGuardLink struct {
	gorm.Model
	*WireGuardLinkEntity

	FromWireGuard *WireGuard `json:"from_wireguard,omitempty" gorm:"foreignKey:FromWireGuardID;references:ID;constraint:OnUpdate:CASCADE,OnDelete:CASCADE;"`
	ToWireGuard   *WireGuard `json:"to_wireguard,omitempty" gorm:"foreignKey:ToWireGuardID;references:ID;constraint:OnUpdate:CASCADE,OnDelete:CASCADE;"`
	ToEndpoint    *Endpoint  `json:"to_endpoint,omitempty" gorm:"foreignKey:ToEndpointID;references:ID;constraint:OnUpdate:CASCADE,OnDelete:CASCADE;"`
}

type WireGuardLinkEntity struct {
	UUID string `gorm:"type:varchar(36);uniqueIndex"`
	// 多租户
	UserId   uint32 `gorm:"index;uniqueIndex:idx_wireguard_links_owned_direction,priority:1"`
	TenantId uint32 `gorm:"index;uniqueIndex:idx_wireguard_links_owned_direction,priority:2"`

	// 归属网络
	NetworkID uint `gorm:"index;uniqueIndex:idx_wireguard_links_owned_direction,priority:3"`

	// 有向边两端
	FromWireGuardID uint `gorm:"index;uniqueIndex:idx_wireguard_links_owned_direction,priority:4"`
	ToWireGuardID   uint `gorm:"index;uniqueIndex:idx_wireguard_links_owned_direction,priority:5"`

	ToEndpointID *uint `gorm:"index"`

	// 链路指标
	UpBandwidthMbps   uint32
	DownBandwidthMbps uint32
	LatencyMs         uint32

	// 状态
	Active   bool                     `gorm:"index"`
	DialMode pb.WireGuardLinkDialMode `gorm:"not null;default:0;index"`
}

// ToEndpointIDOrZero 返回 ToEndpointID 的值，nil（未指定，交给自动选路）时返回 0——
// 供哈希/日志等只需要“内容”的场景使用。
func (w *WireGuardLinkEntity) ToEndpointIDOrZero() uint {
	if w == nil || w.ToEndpointID == nil {
		return 0
	}
	return *w.ToEndpointID
}

func (*WireGuardLink) TableName() string {
	return "wireguard_links"
}

func (w *WireGuardLink) FromPB(pbData *pb.WireGuardLink) {
	w.Model = gorm.Model{}
	w.WireGuardLinkEntity = &WireGuardLinkEntity{}

	w.Model.ID = uint(pbData.GetId())
	w.UUID = pbData.GetUuid()
	w.FromWireGuardID = uint(pbData.GetFromWireguardId())
	w.ToWireGuardID = uint(pbData.GetToWireguardId())
	w.UpBandwidthMbps = pbData.GetUpBandwidthMbps()
	w.DownBandwidthMbps = pbData.GetDownBandwidthMbps()
	w.LatencyMs = pbData.GetLatencyMs()
	w.Active = pbData.GetActive()
	w.DialMode = pbData.GetDialMode()
	w.ToEndpointID = nilUintIfZero(uint(pbData.GetToEndpoint().GetId()))
}

func (w *WireGuardLink) ToPB() *pb.WireGuardLink {
	if w == nil || w.WireGuardLinkEntity == nil {
		return nil
	}
	out := &pb.WireGuardLink{
		Id:                uint32(w.ID),
		Uuid:              w.UUID,
		FromWireguardId:   uint32(w.FromWireGuardID),
		ToWireguardId:     uint32(w.ToWireGuardID),
		UpBandwidthMbps:   w.UpBandwidthMbps,
		DownBandwidthMbps: w.DownBandwidthMbps,
		LatencyMs:         w.LatencyMs,
		Active:            w.Active,
		DialMode:          w.DialMode,
		ToEndpoint:        w.ToEndpoint.ToPB(),
	}
	if w.FromWireGuard != nil && w.FromWireGuard.WireGuardEntity != nil {
		out.FromDisplayName = w.FromWireGuard.DisplayName
		out.FromWireguardUuid = w.FromWireGuard.UUID
		out.FromMemberExists = true
	}
	if w.ToWireGuard != nil && w.ToWireGuard.WireGuardEntity != nil {
		out.ToDisplayName = w.ToWireGuard.DisplayName
		out.ToWireguardUuid = w.ToWireGuard.UUID
		out.ToMemberExists = true
	}
	return out
}
