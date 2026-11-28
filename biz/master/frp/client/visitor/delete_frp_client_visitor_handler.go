package visitor

import (
	frpclient "github.com/VaalaCat/frp-panel/biz/master/frp/client"
	"github.com/VaalaCat/frp-panel/common"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
)

func DeleteFRPClientVisitor(ctx *app.Context, req *pb.DeleteFRPClientVisitorRequest) (*pb.DeleteFRPClientVisitorResponse, error) {
	client, err := dao.NewMutation(ctx).DeleteFRPClientVisitor(common.GetUserInfo(ctx), req.GetFrpClientId(), req.GetFrpClientVisitorId(), req.GetExpectedVersion())
	if err != nil {
		return nil, err
	}
	if client.AgentID != nil {
		frpclient.NotifyFRPClientChanged(ctx, *client.AgentID, client.FRPClientID, client.Version)
	}
	return &pb.DeleteFRPClientVisitorResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "ok"}, Version: client.Version}, nil
}
