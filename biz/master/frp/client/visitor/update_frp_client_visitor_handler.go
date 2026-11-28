package visitor

import (
	frpclient "github.com/VaalaCat/frp-panel/biz/master/frp/client"
	"github.com/VaalaCat/frp-panel/common"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
)

func UpdateFRPClientVisitor(ctx *app.Context, req *pb.UpdateFRPClientVisitorRequest) (*pb.UpdateFRPClientVisitorResponse, error) {
	visitor, err := decodeFRPClientVisitor(req.GetFrpClientVisitorId(), req.GetFrpClientId(), req.GetTypedConfigJson())
	if err != nil {
		return nil, err
	}
	client, err := dao.NewMutation(ctx).UpdateFRPClientVisitor(common.GetUserInfo(ctx), req.GetFrpClientId(), req.GetExpectedVersion(), visitor)
	if err != nil {
		return nil, err
	}
	info, err := visitor.ToPB()
	if err != nil {
		return nil, err
	}
	if client.AgentID != nil {
		frpclient.NotifyFRPClientChanged(ctx, *client.AgentID, client.FRPClientID, client.Version)
	}
	return &pb.UpdateFRPClientVisitorResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "ok"}, Visitor: info, Version: client.Version}, nil
}
