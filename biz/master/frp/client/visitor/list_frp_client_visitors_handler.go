package visitor

import (
	"github.com/VaalaCat/frp-panel/common"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
)

func ListFRPClientVisitors(ctx *app.Context, req *pb.ListFRPClientVisitorsRequest) (*pb.ListFRPClientVisitorsResponse, error) {
	visitors, err := dao.NewQuery(ctx).ListFRPClientVisitors(common.GetUserInfo(ctx), req.GetFrpClientId())
	if err != nil {
		return nil, err
	}
	response := &pb.ListFRPClientVisitorsResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "ok"}, Visitors: make([]*pb.FRPClientVisitorInfo, 0, len(visitors))}
	for _, visitor := range visitors {
		info, err := visitor.ToPB()
		if err != nil {
			return nil, err
		}
		response.Visitors = append(response.Visitors, info)
	}
	return response, nil
}
