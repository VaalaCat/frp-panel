package visitor

import (
	frpclient "github.com/VaalaCat/frp-panel/biz/master/frp/client"
	"github.com/VaalaCat/frp-panel/common"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/google/uuid"
)

func CreateFRPClientVisitor(ctx *app.Context, req *pb.CreateFRPClientVisitorRequest) (*pb.CreateFRPClientVisitorResponse, error) {
	visitor, err := decodeFRPClientVisitor(uuid.NewString(), req.GetFrpClientId(), req.GetTypedConfigJson())
	if err != nil {
		return nil, err
	}
	client, err := dao.NewMutation(ctx).CreateFRPClientVisitor(common.GetUserInfo(ctx), req.GetFrpClientId(), req.GetExpectedVersion(), visitor)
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
	return &pb.CreateFRPClientVisitorResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "ok"}, Visitor: info, Version: client.Version}, nil
}
