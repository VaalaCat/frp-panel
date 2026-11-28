package client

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

func CreateFRPClient(ctx *app.Context, req *pb.CreateFRPClientRequest) (*pb.CreateFRPClientResponse, error) {
	user := common.GetUserInfo(ctx)
	if user == nil || !user.Valid() {
		return nil, fmt.Errorf("invalid frp client owner")
	}
	client := &models.FRPClient{
		FRPClientID:  uuid.NewString(),
		Name:         strings.TrimSpace(req.GetName()),
		ConfigFormat: req.GetConfigFormat(),
		DesiredState: req.GetDesiredState(),
	}
	switch req.GetConfigMode() {
	case pb.FRPConfigMode_FRP_CONFIG_MODE_RAW:
		if len(req.GetCommonConfigJson()) != 0 {
			return nil, fmt.Errorf("raw frp client cannot contain structured config")
		}
		client.ConfigMode = models.FRPConfigModeRaw
		client.RawConfig = req.GetRawConfig()
	case pb.FRPConfigMode_FRP_CONFIG_MODE_STRUCTURED:
		if len(req.GetRawConfig()) != 0 || req.GetConfigFormat() != pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON {
			return nil, fmt.Errorf("structured frp client must use json without raw config")
		}
		config, err := frpconfig.DecodeClientCommonJSON(req.GetCommonConfigJson())
		if err != nil {
			return nil, err
		}
		config.User = user.GetUserName()
		client.ConfigMode = models.FRPConfigModeStructured
		client.CommonConfig = datatypes.NewJSONType(config)
		if _, err := frpconfig.ClientConfigFromModels(client, nil, nil); err != nil {
			return nil, err
		}
	default:
		return nil, fmt.Errorf("invalid frp client config mode")
	}
	if req != nil {
		client.AgentID = req.AgentId
		if req.ServerConnectUrl != nil && req.GetFrpServerId() == "" {
			return nil, fmt.Errorf("server connection address requires a selected frp server")
		}
	}
	if req.FrpServerId != nil {
		if err := selectFRPClientServer(ctx, client, req.GetFrpServerId(), req.GetServerConnectUrl()); err != nil {
			return nil, err
		}
	}
	if err := dao.NewMutation(ctx).CreateFRPClient(user, client); err != nil {
		return nil, err
	}
	// 保存目标后立即返回，Agent 执行结果由后续同步收敛。
	if client.AgentID != nil {
		NotifyFRPClientChanged(ctx, *client.AgentID, client.FRPClientID, client.Version)
	}
	return &pb.CreateFRPClientResponse{
		Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "ok"},
		Client: client.ToPB(),
	}, nil
}
