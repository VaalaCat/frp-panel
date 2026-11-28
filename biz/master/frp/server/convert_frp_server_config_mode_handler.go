package server

import (
	"github.com/VaalaCat/frp-panel/biz/master/frp"
	"github.com/VaalaCat/frp-panel/common"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
)

func ConvertFRPServerConfigMode(ctx *app.Context, req *pb.ConvertFRPServerConfigModeRequest) (*pb.ConvertFRPServerConfigModeResponse, error) {
	targetMode, err := frp.ConversionTargetMode(req.GetTargetMode())
	if err != nil {
		return nil, err
	}
	server, err := dao.NewMutation(ctx).ConvertFRPServerConfigMode(common.GetUserInfo(ctx), req.GetFrpServerId(), req.GetExpectedVersion(), targetMode)
	if err != nil {
		return nil, err
	}
	if server.AgentID != nil {
		notifyFRPServerChanged(ctx, *server.AgentID, server.FRPServerID, server.Version)
	}
	return &pb.ConvertFRPServerConfigModeResponse{
		Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "ok"}, Version: server.Version,
	}, nil
}
