package client

import (
	"github.com/VaalaCat/frp-panel/biz/master/frp"
	"github.com/VaalaCat/frp-panel/common"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
)

func ConvertFRPClientConfigMode(ctx *app.Context, req *pb.ConvertFRPClientConfigModeRequest) (*pb.ConvertFRPClientConfigModeResponse, error) {
	targetMode, err := frp.ConversionTargetMode(req.GetTargetMode())
	if err != nil {
		return nil, err
	}
	client, err := dao.NewMutation(ctx).ConvertFRPClientConfigMode(common.GetUserInfo(ctx), req.GetFrpClientId(), req.GetExpectedVersion(), targetMode)
	if err != nil {
		return nil, err
	}
	if client.AgentID != nil {
		NotifyFRPClientChanged(ctx, *client.AgentID, client.FRPClientID, client.Version)
	}
	return &pb.ConvertFRPClientConfigModeResponse{
		Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "ok"}, Version: client.Version,
	}, nil
}
