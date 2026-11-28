package server

import (
	"fmt"
	"strings"

	"github.com/VaalaCat/frp-panel/common"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/VaalaCat/frp-panel/services/frpconfig"
	v1 "github.com/fatedier/frp/pkg/config/v1"
	"github.com/samber/lo"
	"gorm.io/datatypes"
)

func UpdateFRPServer(ctx *app.Context, req *pb.UpdateFRPServerRequest) (*pb.UpdateFRPServerResponse, error) {
	if req == nil || req.GetExpectedVersion() < 1 || (req.Name == nil && req.RawConfig == nil && req.ConfigFormat == nil && req.DesiredState == nil && req.AgentId == nil && req.ConnectUrls == nil && req.AccessHosts == nil && req.PlatformAuth == nil && req.ServerConfigJson == nil && req.ConfigMode == nil) {
		return nil, fmt.Errorf("invalid frp server update")
	}
	cache := ctx.GetApp().GetFRPServerRuntimeCache()
	if cache != nil {
		unlock := cache.LockResource(req.GetFrpServerId())
		defer unlock()
	}
	user := common.GetUserInfo(ctx)
	server, err := dao.NewQuery(ctx).GetFRPServer(user, req.GetFrpServerId())
	if err != nil {
		return nil, err
	}
	if server.Version != req.GetExpectedVersion() {
		return nil, dao.ErrFRPServerVersionConflict
	}
	oldAgentID := ""
	if server.AgentID != nil {
		oldAgentID = *server.AgentID
	}
	if req.ConnectUrls != nil {
		if len(req.ConnectUrls.Values) == 0 {
			return nil, fmt.Errorf("at least one connection address is required")
		}
		server.ConnectURLs = req.ConnectUrls.Values
	}
	if req.AccessHosts != nil {
		server.AccessHosts = req.AccessHosts.Values
	}
	if req.PlatformAuth != nil {
		server.PlatformAuth = req.GetPlatformAuth()
	}
	if req.Name != nil {
		server.Name = strings.TrimSpace(req.GetName())
	}
	// 模式与最终配置在同一次版本更新中应用，不留下半转换状态。
	if req.ConfigMode != nil {
		switch req.GetConfigMode() {
		case pb.FRPConfigMode_FRP_CONFIG_MODE_RAW:
			if req.RawConfig == nil || req.ConfigFormat == nil || req.ServerConfigJson != nil {
				return nil, fmt.Errorf("raw mode requires raw config and format without structured config")
			}
			server.ConfigMode = models.FRPConfigModeRaw
			server.ServerConfig = datatypes.NewJSONType(v1.ServerConfig{})
		case pb.FRPConfigMode_FRP_CONFIG_MODE_STRUCTURED:
			if req.ServerConfigJson == nil || req.RawConfig != nil || (req.ConfigFormat != nil && req.GetConfigFormat() != pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON) {
				return nil, fmt.Errorf("structured mode requires json config without raw config")
			}
			server.ConfigMode = models.FRPConfigModeStructured
			server.RawConfig = nil
			server.ConfigFormat = pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON
		default:
			return nil, fmt.Errorf("invalid frp server config mode")
		}
	}
	if req.RawConfig != nil {
		if server.ConfigMode != models.FRPConfigModeRaw {
			return nil, fmt.Errorf("raw config requires raw mode")
		}
		if blocking := frpconfig.CheckServerRawBlocking(req.GetRawConfig()); len(blocking) > 0 {
			return nil, fmt.Errorf("invalid frp server config: %v", blocking)
		}
		server.RawConfig = req.GetRawConfig()
	}
	if req.ServerConfigJson != nil {
		if server.ConfigMode != models.FRPConfigModeStructured || req.RawConfig != nil {
			return nil, fmt.Errorf("structured config requires a structured frp server without raw config")
		}
		config, err := frpconfig.DecodeServerJSON(req.GetServerConfigJson())
		if err != nil {
			return nil, err
		}
		result := frpconfig.ValidateServer(config)
		if !result.Valid {
			return nil, fmt.Errorf("invalid frp server config: %v", result.Errors)
		}
		server.ServerConfig = datatypes.NewJSONType(config)
	}
	if req.ConfigFormat != nil {
		server.ConfigFormat = req.GetConfigFormat()
	}
	if req.DesiredState != nil {
		server.DesiredState = req.GetDesiredState()
	}
	if req.AgentId != nil {
		server.AgentID = nil
		if req.GetAgentId() != "" {
			server.AgentID = lo.ToPtr(req.GetAgentId())
		}
	}
	if err := dao.NewMutation(ctx).UpdateFRPServer(user, req.GetExpectedVersion(), server); err != nil {
		return nil, err
	}
	newAgentID := ""
	if server.AgentID != nil {
		newAgentID = *server.AgentID
	}
	if oldAgentID != newAgentID {
		if cache != nil {
			cache.Delete(oldAgentID, server.FRPServerID)
			cache.Delete(newAgentID, server.FRPServerID)
		}
	}
	// 重新分配时同时通知新旧 Agent 拉取各自完整清单。
	notifyFRPServerChanged(ctx, newAgentID, server.FRPServerID, server.Version)
	if oldAgentID != newAgentID {
		notifyFRPServerChanged(ctx, oldAgentID, server.FRPServerID, server.Version)
	}
	return &pb.UpdateFRPServerResponse{
		Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "ok"},
		Server: server.ToPB(),
	}, nil
}
