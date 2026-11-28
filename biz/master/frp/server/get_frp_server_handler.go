package server

import (
	"github.com/VaalaCat/frp-panel/common"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
)

func GetFRPServer(ctx *app.Context, req *pb.GetFRPServerRequest) (*pb.GetFRPServerResponse, error) {
	server, err := dao.NewQuery(ctx).GetFRPServer(common.GetUserInfo(ctx), req.GetFrpServerId())
	if err != nil {
		return nil, err
	}
	return &pb.GetFRPServerResponse{
		Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "ok"},
		Server: server.ToPB(),
	}, nil
}
