package server

import (
	"bytes"
	"fmt"

	"github.com/VaalaCat/frp-panel/common"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/VaalaCat/frp-panel/services/frpconfig"
)

func BuildFRPServerConfig(ctx *app.Context, req *pb.BuildFRPServerConfigRequest) (*pb.BuildFRPServerConfigResponse, error) {
	server, err := dao.NewQuery(ctx).GetFRPServer(common.GetUserInfo(ctx), req.GetFrpServerId())
	if err != nil {
		return nil, err
	}
	if server.PlatformAuth {
		return nil, fmt.Errorf("platform authentication runs inside Agent; native FRPS config export is unavailable")
	}
	config, err := buildStoredFRPServerConfig(server)
	if err != nil {
		return nil, err
	}
	return &pb.BuildFRPServerConfigResponse{
		Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "ok"},
		Config: config, ConfigFormat: server.ConfigFormat,
	}, nil
}

func buildStoredFRPServerConfig(server *models.FRPServer) ([]byte, error) {
	switch server.ConfigMode {
	case models.FRPConfigModeRaw:
		return bytes.Clone(server.RawConfig), nil
	case models.FRPConfigModeStructured:
		return frpconfig.BuildServerJSON(server.ServerConfig.Data())
	default:
		return nil, fmt.Errorf("invalid frp server config mode")
	}
}
