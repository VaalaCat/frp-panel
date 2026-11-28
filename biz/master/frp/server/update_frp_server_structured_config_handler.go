package server

import (
	"github.com/VaalaCat/frp-panel/common"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/VaalaCat/frp-panel/services/frpconfig"
)

func UpdateFRPServerStructuredConfig(ctx *app.Context, req *pb.UpdateFRPServerStructuredConfigRequest) (*pb.UpdateFRPServerStructuredConfigResponse, error) {
	config, err := frpconfig.DecodeServerJSON(req.GetServerConfigJson())
	if err != nil {
		return nil, err
	}
	server, err := dao.NewMutation(ctx).UpdateFRPServerStructuredConfig(common.GetUserInfo(ctx), req.GetFrpServerId(), req.GetExpectedVersion(), config)
	if err != nil {
		return nil, err
	}
	if server.AgentID != nil {
		notifyFRPServerChanged(ctx, *server.AgentID, server.FRPServerID, server.Version)
	}
	return &pb.UpdateFRPServerStructuredConfigResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "ok"}, Version: server.Version}, nil
}
