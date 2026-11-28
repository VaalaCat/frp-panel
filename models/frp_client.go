package models

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/VaalaCat/frp-panel/pb"
	v1 "github.com/fatedier/frp/pkg/config/v1"
	"github.com/samber/lo"
	"gorm.io/datatypes"
)

// FRPClient 描述一个 FRPC 实例，其 Agent 负责控制连接。
type FRPClient struct {
	CreatedByService bool       `gorm:"not null;default:false"`
	FRPServerID      *string    `gorm:"type:varchar(36);index"`
	FRPServer        *FRPServer `gorm:"belongsTo:FRPServer;foreignKey:FRPServerID;references:FRPServerID;constraint:OnUpdate:CASCADE,OnDelete:RESTRICT"`
	FRPClientID      string     `gorm:"column:frp_client_id;type:varchar(36);primaryKey"`
	Name             string     `gorm:"type:varchar(255);not null"`
	TenantID         int        `gorm:"not null;index:idx_frp_client_owner"`
	OwnerUserID      int        `gorm:"not null;index:idx_frp_client_owner"`
	AgentID          *string    `gorm:"type:varchar(36);index"`
	Agent            *Agent     `gorm:"belongsTo:Agent;foreignKey:AgentID;references:AgentID;constraint:OnUpdate:CASCADE,OnDelete:RESTRICT"`
	RawConfig        []byte
	ConfigMode       FRPConfigMode                             `gorm:"type:varchar(16);not null"`
	CommonConfig     datatypes.JSONType[v1.ClientCommonConfig] `gorm:"type:text"`
	ConfigFormat     pb.FRPConfigFormat                        `gorm:"not null"`
	DesiredState     pb.FRPDesiredState                        `gorm:"not null"`
	Version          int64                                     `gorm:"not null"`
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

func (*FRPClient) TableName() string { return "frp_clients" }

// Validate 检查可编辑的元数据；即使 FRP 当前不能运行，原文配置也会被保留。
func (c *FRPClient) Validate() error {
	if c != nil && c.FRPServerID != nil && (*c.FRPServerID == "" || c.ConfigMode != FRPConfigModeStructured) {
		return fmt.Errorf("server selection requires a structured frp client and nonempty server id")
	}
	if c == nil || c.FRPClientID == "" || strings.TrimSpace(c.Name) == "" || utf8.RuneCountInString(c.Name) > 255 {
		return fmt.Errorf("invalid frp client identity or name")
	}
	if c.ConfigFormat != pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON && c.ConfigFormat != pb.FRPConfigFormat_FRP_CONFIG_FORMAT_TOML && c.ConfigFormat != pb.FRPConfigFormat_FRP_CONFIG_FORMAT_YAML {
		return fmt.Errorf("invalid frp config format")
	}
	if c.ConfigMode != FRPConfigModeRaw && c.ConfigMode != FRPConfigModeStructured {
		return fmt.Errorf("invalid frp config mode")
	}
	if c.ConfigMode == FRPConfigModeStructured && (c.ConfigFormat != pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON || len(c.RawConfig) != 0) {
		return fmt.Errorf("structured frp client config must use json without raw config")
	}
	if c.DesiredState != pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING && c.DesiredState != pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED {
		return fmt.Errorf("invalid frp desired state")
	}
	return nil
}

func (c *FRPClient) FromPB(info *pb.FRPClientInfo) *FRPClient {
	c.FRPClientID = info.GetFrpClientId()
	c.FRPServerID = nil
	if info != nil && info.FrpServerId != nil {
		c.FRPServerID = lo.ToPtr(info.GetFrpServerId())
	}
	c.Name = info.GetName()
	c.TenantID = int(info.GetTenantId())
	c.OwnerUserID = int(info.GetOwnerUserId())
	c.AgentID = nil
	if info != nil && info.AgentId != nil {
		c.AgentID = lo.ToPtr(info.GetAgentId())
	}
	c.RawConfig = bytes.Clone(info.GetRawConfig())
	c.ConfigMode = frpConfigModeFromPB(info.GetConfigMode())
	c.CommonConfig = datatypes.NewJSONType(v1.ClientCommonConfig{})
	if c.ConfigMode == FRPConfigModeStructured {
		var config v1.ClientCommonConfig
		if json.Unmarshal(info.GetCommonConfigJson(), &config) == nil {
			c.CommonConfig = datatypes.NewJSONType(config)
		}
	}
	c.ConfigFormat = info.GetConfigFormat()
	c.DesiredState = info.GetDesiredState()
	c.Version = info.GetVersion()
	return c
}

func (c *FRPClient) ToPB() *pb.FRPClientInfo {
	info := &pb.FRPClientInfo{
		FrpClientId:      c.FRPClientID,
		FrpServerId:      c.FRPServerID,
		Name:             c.Name,
		TenantId:         int64(c.TenantID),
		OwnerUserId:      int64(c.OwnerUserID),
		RawConfig:        bytes.Clone(c.RawConfig),
		ConfigMode:       c.ConfigMode.toPB(),
		ConfigFormat:     c.ConfigFormat,
		DesiredState:     c.DesiredState,
		Version:          c.Version,
		CreatedByService: c.CreatedByService,
	}
	if c.ConfigMode == FRPConfigModeStructured {
		info.CommonConfigJson, _ = json.Marshal(c.CommonConfig.Data())
	}
	if c.AgentID != nil {
		info.AgentId = lo.ToPtr(*c.AgentID)
	}
	return info
}
