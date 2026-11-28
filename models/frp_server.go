package models

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/VaalaCat/frp-panel/pb"
	v1 "github.com/fatedier/frp/pkg/config/v1"
	"github.com/samber/lo"
	"gorm.io/datatypes"
)

// FRPServer 描述一个 FRPS 实例，其 Agent 负责控制连接。
type FRPServer struct {
	ConnectURLs  datatypes.JSONSlice[string] `gorm:"type:text"`
	AccessHosts  datatypes.JSONSlice[string] `gorm:"type:text"`
	PlatformAuth bool                        `gorm:"not null;default:false"`
	FRPServerID  string                      `gorm:"column:frp_server_id;type:varchar(36);primaryKey"`
	Name         string                      `gorm:"type:varchar(255);not null"`
	TenantID     int                         `gorm:"not null;index:idx_frp_server_owner"`
	OwnerUserID  int                         `gorm:"not null;index:idx_frp_server_owner"`
	AgentID      *string                     `gorm:"type:varchar(36);index"`
	Agent        *Agent                      `gorm:"belongsTo:Agent;foreignKey:AgentID;references:AgentID;constraint:OnUpdate:CASCADE,OnDelete:RESTRICT"`
	RawConfig    []byte
	ConfigMode   FRPConfigMode                       `gorm:"type:varchar(16);not null"`
	ServerConfig datatypes.JSONType[v1.ServerConfig] `gorm:"type:text"`
	ConfigFormat pb.FRPConfigFormat                  `gorm:"not null"`
	DesiredState pb.FRPDesiredState                  `gorm:"not null"`
	Version      int64                               `gorm:"not null"`
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

func (*FRPServer) TableName() string { return "frp_servers" }

// Validate 检查可编辑的元数据；即使 FRP 当前不能运行，原文配置也会被保留。
func (s *FRPServer) Validate() error {
	if s != nil {
		if s.PlatformAuth && (s.AgentID == nil || *s.AgentID == "") {
			return fmt.Errorf("platform auth requires a node-run frp server")
		}
		for i, address := range s.ConnectURLs {
			if address == "" {
				return fmt.Errorf("connection address cannot be empty")
			}
			if slices.Contains(s.ConnectURLs[:i], address) {
				return fmt.Errorf("duplicate frp server connection address")
			}
			if _, err := s.ConnectionURL(address); err != nil {
				return err
			}
		}
		for i, host := range s.AccessHosts {
			if slices.Contains(s.AccessHosts[:i], host) {
				return fmt.Errorf("duplicate frp server access host")
			}
			if err := ValidateAccessHost(host); err != nil {
				return err
			}
		}
	}
	if s == nil || s.FRPServerID == "" || strings.TrimSpace(s.Name) == "" || utf8.RuneCountInString(s.Name) > 255 {
		return fmt.Errorf("invalid frp server identity or name")
	}
	if s.ConfigFormat != pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON && s.ConfigFormat != pb.FRPConfigFormat_FRP_CONFIG_FORMAT_TOML && s.ConfigFormat != pb.FRPConfigFormat_FRP_CONFIG_FORMAT_YAML {
		return fmt.Errorf("invalid frp config format")
	}
	if s.ConfigMode != FRPConfigModeRaw && s.ConfigMode != FRPConfigModeStructured {
		return fmt.Errorf("invalid frp config mode")
	}
	if s.ConfigMode == FRPConfigModeStructured && (s.ConfigFormat != pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON || len(s.RawConfig) != 0) {
		return fmt.Errorf("structured frp server config must use json without raw config")
	}
	if s.DesiredState != pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING && s.DesiredState != pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED {
		return fmt.Errorf("invalid frp desired state")
	}
	return nil
}

func (s *FRPServer) FromPB(info *pb.FRPServerInfo) *FRPServer {
	s.FRPServerID = info.GetFrpServerId()
	s.ConnectURLs = slices.Clone(info.GetConnectUrls())
	s.AccessHosts = slices.Clone(info.GetAccessHosts())
	s.PlatformAuth = info.GetPlatformAuth()
	s.Name = info.GetName()
	s.TenantID = int(info.GetTenantId())
	s.OwnerUserID = int(info.GetOwnerUserId())
	s.AgentID = nil
	if info != nil && info.AgentId != nil {
		s.AgentID = lo.ToPtr(info.GetAgentId())
	}
	s.RawConfig = bytes.Clone(info.GetRawConfig())
	s.ConfigMode = frpConfigModeFromPB(info.GetConfigMode())
	s.ServerConfig = datatypes.NewJSONType(v1.ServerConfig{})
	if s.ConfigMode == FRPConfigModeStructured {
		var config v1.ServerConfig
		if json.Unmarshal(info.GetServerConfigJson(), &config) == nil {
			s.ServerConfig = datatypes.NewJSONType(config)
		}
	}
	s.ConfigFormat = info.GetConfigFormat()
	s.DesiredState = info.GetDesiredState()
	s.Version = info.GetVersion()
	return s
}

func (s *FRPServer) ToPB() *pb.FRPServerInfo {
	info := &pb.FRPServerInfo{
		FrpServerId:  s.FRPServerID,
		ConnectUrls:  slices.Clone(s.ConnectURLs),
		AccessHosts:  slices.Clone(s.AccessHosts),
		PlatformAuth: s.PlatformAuth,
		Name:         s.Name,
		TenantId:     int64(s.TenantID),
		OwnerUserId:  int64(s.OwnerUserID),
		RawConfig:    bytes.Clone(s.RawConfig),
		ConfigMode:   s.ConfigMode.toPB(),
		ConfigFormat: s.ConfigFormat,
		DesiredState: s.DesiredState,
		Version:      s.Version,
	}
	if s.ConfigMode == FRPConfigModeStructured {
		info.ServerConfigJson, _ = json.Marshal(s.ServerConfig.Data())
	}
	if s.AgentID != nil {
		info.AgentId = lo.ToPtr(*s.AgentID)
	}
	return info
}

// ConnectionURL 是提供给 FRPC 的公布地址，不能从 bindAddr 推测 NAT/公网入口。
func (s *FRPServer) ConnectionURL(connectURL string) (*url.URL, error) {
	if connectURL == "" && len(s.ConnectURLs) > 0 {
		connectURL = s.ConnectURLs[0]
	}
	if connectURL == "" || !slices.Contains(s.ConnectURLs, connectURL) {
		return nil, fmt.Errorf("select a current frp server connection address")
	}
	u, err := url.Parse(connectURL)
	if err != nil {
		return nil, fmt.Errorf("invalid frp server connect_url")
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil || port < 1 || port > 65535 || u.Hostname() == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.ForceQuery {
		return nil, fmt.Errorf("connect_url requires a host and port without credentials, path, query or fragment")
	}
	switch u.Scheme {
	case "tcp", "kcp", "quic", "websocket", "wss":
	default:
		return nil, fmt.Errorf("unsupported frp connect_url protocol")
	}
	return u, nil
}

// 访问主机仅登记域名或 IP，不包含端口、路径或监听通配地址。
func ValidateAccessHost(host string) error {
	if ip, err := netip.ParseAddr(host); err == nil {
		if !ip.IsUnspecified() {
			return nil
		}
		return fmt.Errorf("access host cannot be a wildcard listener")
	}
	u, err := url.Parse("tcp://" + net.JoinHostPort(host, "1"))
	if err != nil || host == "" || strings.TrimSpace(host) != host || strings.ContainsAny(host, ":/*?#@[]\\") || u.Hostname() != host || u.Path != "" {
		return fmt.Errorf("access host must be a domain or IP without port or path")
	}
	return nil
}
