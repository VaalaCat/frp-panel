package client

import (
	"fmt"

	"github.com/VaalaCat/frp-panel/common"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/VaalaCat/frp-panel/services/frpconfig"
)

func UpdateFRPClientCommonConfig(ctx *app.Context, req *pb.UpdateFRPClientCommonConfigRequest) (*pb.UpdateFRPClientCommonConfigResponse, error) {
	user := common.GetUserInfo(ctx)
	if user == nil || !user.Valid() {
		return nil, fmt.Errorf("invalid frp client owner")
	}
	config, err := frpconfig.DecodeClientCommonJSON(req.GetCommonConfigJson())
	if err != nil {
		return nil, err
	}
	config.User = user.GetUserName()
	client, err := dao.NewMutation(ctx).UpdateFRPClientCommonConfig(user, req.GetFrpClientId(), req.GetExpectedVersion(), config)
	if err != nil {
		return nil, err
	}
	if client.AgentID != nil {
		NotifyFRPClientChanged(ctx, *client.AgentID, client.FRPClientID, client.Version)
	}
	return &pb.UpdateFRPClientCommonConfigResponse{
		Status:  &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "ok"},
		Version: client.Version,
	}, nil
}
