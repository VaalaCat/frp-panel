package models

import (
	"time"

	"github.com/VaalaCat/frp-panel/pb"
)

type Agent struct {
	AgentID     string `gorm:"type:varchar(36);primaryKey"`
	Name        string `gorm:"type:varchar(255);not null"`
	TenantID    int    `gorm:"not null;index:idx_agent_owner"`
	OwnerUserID int    `gorm:"not null;index:idx_agent_owner"`
	// 保留完整凭据，所有者可以重复复制。
	Secret       string               `json:"-" gorm:"type:varchar(64);not null"`
	DesiredState pb.AgentDesiredState `gorm:"not null;default:1"`
	Version      int64                `gorm:"not null;default:1"`
	Ephemeral    bool                 `gorm:"not null;default:false"`
	LastSeenAt   time.Time
	LastRemoteIP string `gorm:"type:varchar(64);not null;default:''"`
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

func (*Agent) TableName() string { return "agents" }

// FromPB 更新身份和期望状态，保留凭据及 Master 记录的连接信息。
func (a *Agent) FromPB(info *pb.AgentInfo) *Agent {
	// 1. 更新协议中可写的身份和配置字段。
	a.AgentID = info.GetAgentId()
	a.Name = info.GetName()
	a.DesiredState = info.GetDesiredState()
	a.Version = info.GetVersion()
	a.Ephemeral = info.GetEphemeral()
	a.TenantID = int(info.GetTenantId())
	a.OwnerUserID = int(info.GetOwnerUserId())
	return a
}

// ToPB 转换节点配置和最近一次控制连接记录。
func (a *Agent) ToPB() *pb.AgentInfo {
	// 1. 输出配置字段和 Master 记录的控制 IP。
	info := &pb.AgentInfo{
		AgentId:      a.AgentID,
		Name:         a.Name,
		DesiredState: a.DesiredState,
		Version:      a.Version,
		Ephemeral:    a.Ephemeral,
		TenantId:     int64(a.TenantID),
		OwnerUserId:  int64(a.OwnerUserID),
		RemoteIp:     a.LastRemoteIP,
	}
	// 2. 输出已记录的活跃时间。
	if !a.LastSeenAt.IsZero() {
		info.LastSeenAtMs = a.LastSeenAt.UnixMilli()
	}
	return info
}
