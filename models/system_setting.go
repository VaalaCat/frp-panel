package models

import (
	"encoding/json"
	"time"
)

// SystemSetting 保存一项系统设置的 JSON 值。
type SystemSetting struct {
	Key       string `gorm:"primaryKey;size:64"`
	Value     string `gorm:"type:text"`
	UpdatedAt time.Time
}

// TableName 返回系统设置表名。
func (*SystemSetting) TableName() string {
	// 1. 使用核心库中的系统设置表。
	return "system_settings"
}

// RuntimeConfig 保存 Master 可以即时应用的设置。
type RuntimeConfig struct {
	ClientIPHeaders []string `json:"client_ip_headers"`
	AgentReleaseTag string   `json:"agent_release_tag"`
	GeoIPDBURL      string   `json:"geoip_db_url"`
}

// Clone 返回运行时配置的独立副本。
func (c RuntimeConfig) Clone() RuntimeConfig {
	// 1. 以 JSON 往返复制配置及列表。
	data, _ := json.Marshal(c)
	var cloned RuntimeConfig
	_ = json.Unmarshal(data, &cloned)
	return cloned
}
