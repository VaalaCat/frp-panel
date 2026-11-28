package models

import "time"

// FRPTraffic 保存一个 Agent 进程的每日累计快照，重连重报覆盖同一行，进程重启另计。
type FRPTraffic struct {
	FRPServerID    string `gorm:"type:varchar(36);primaryKey"`
	ProcessID      string `gorm:"type:varchar(36);primaryKey"`
	ProxyName      string `gorm:"type:varchar(255);primaryKey"`
	ProxyType      string `gorm:"type:varchar(16);primaryKey"`
	Day            string `gorm:"type:varchar(10);primaryKey"`
	TenantID       int    `gorm:"not null;index:idx_frp_traffic_owner"`
	OwnerUserID    int    `gorm:"not null;index:idx_frp_traffic_owner"`
	LastTrafficIn  int64
	LastTrafficOut int64
	Sequence       uint64
	TrafficIn      int64
	TrafficOut     int64
	UpdatedAt      time.Time
}

func (*FRPTraffic) TableName() string { return "frp_traffic" }
