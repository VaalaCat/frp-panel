package client

import (
	"github.com/VaalaCat/frp-panel/common"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
)

func GetFRPClient(ctx *app.Context, req *pb.GetFRPClientRequest) (*pb.GetFRPClientResponse, error) {
	client, err := dao.NewQuery(ctx).GetFRPClient(common.GetUserInfo(ctx), req.GetFrpClientId())
	if err != nil {
		return nil, err
	}
	return &pb.GetFRPClientResponse{
		Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "ok"},
		Client: client.ToPB(),
	}, nil
}
