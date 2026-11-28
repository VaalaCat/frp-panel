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
	"github.com/google/uuid"
	"gorm.io/datatypes"
)

func CreateFRPServer(ctx *app.Context, req *pb.CreateFRPServerRequest) (*pb.CreateFRPServerResponse, error) {
	if len(req.GetConnectUrls()) == 0 {
		return nil, fmt.Errorf("at least one connection address is required")
	}
	server := &models.FRPServer{
		FRPServerID: uuid.NewString(),
		Name:        strings.TrimSpace(req.GetName()),
		ConnectURLs: req.GetConnectUrls(), AccessHosts: req.GetAccessHosts(), PlatformAuth: req.GetPlatformAuth(),
		ConfigFormat: req.GetConfigFormat(),
		DesiredState: req.GetDesiredState(),
	}
	switch req.GetConfigMode() {
	case pb.FRPConfigMode_FRP_CONFIG_MODE_RAW:
		if len(req.GetServerConfigJson()) != 0 {
			return nil, fmt.Errorf("raw frp server cannot contain structured config")
		}
		server.ConfigMode = models.FRPConfigModeRaw
		if blocking := frpconfig.CheckServerRawBlocking(req.GetRawConfig()); len(blocking) > 0 {
			return nil, fmt.Errorf("invalid frp server config: %v", blocking)
		}
		server.RawConfig = req.GetRawConfig()
	case pb.FRPConfigMode_FRP_CONFIG_MODE_STRUCTURED:
		if len(req.GetRawConfig()) != 0 || req.GetConfigFormat() != pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON {
			return nil, fmt.Errorf("structured frp server must use json without raw config")
		}
		config, err := frpconfig.DecodeServerJSON(req.GetServerConfigJson())
		if err != nil {
			return nil, err
		}
		result := frpconfig.ValidateServer(config)
		if !result.Valid {
			return nil, fmt.Errorf("invalid frp server config: %v", result.Errors)
		}
		server.ConfigMode = models.FRPConfigModeStructured
		server.ServerConfig = datatypes.NewJSONType(config)
	default:
		return nil, fmt.Errorf("invalid frp server config mode")
	}
	if req != nil {
		server.AgentID = req.AgentId
	}
	if err := dao.NewMutation(ctx).CreateFRPServer(common.GetUserInfo(ctx), server); err != nil {
		return nil, err
	}
	// 保存目标后立即返回，Agent 执行结果由后续同步收敛。
	if server.AgentID != nil {
		notifyFRPServerChanged(ctx, *server.AgentID, server.FRPServerID, server.Version)
	}
	return &pb.CreateFRPServerResponse{
		Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "ok"},
		Server: server.ToPB(),
	}, nil
}
