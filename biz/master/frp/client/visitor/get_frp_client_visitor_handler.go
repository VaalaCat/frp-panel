package visitor

import (
	"github.com/VaalaCat/frp-panel/common"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
)

func GetFRPClientVisitor(ctx *app.Context, req *pb.GetFRPClientVisitorRequest) (*pb.GetFRPClientVisitorResponse, error) {
	visitor, err := dao.NewQuery(ctx).GetFRPClientVisitor(common.GetUserInfo(ctx), req.GetFrpClientId(), req.GetFrpClientVisitorId())
	if err != nil {
		return nil, err
	}
	info, err := visitor.ToPB()
	if err != nil {
		return nil, err
	}
	return &pb.GetFRPClientVisitorResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "ok"}, Visitor: info}, nil
}
