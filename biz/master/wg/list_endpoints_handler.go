package wg

import (
	"errors"

	"github.com/VaalaCat/frp-panel/common"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/samber/lo"
)

func ListEndpoints(ctx *app.Context, req *pb.ListEndpointsRequest) (*pb.ListEndpointsResponse, error) {
	userInfo := common.GetUserInfo(ctx)
	if !userInfo.Valid() {
		return nil, errors.New("invalid user")
	}
	page, pageSize := int(req.GetPage()), int(req.GetPageSize())
	keyword := req.GetKeyword()
	agentID := req.GetAgentId()
	wireguardID := uint(req.GetWireguardId())
	list, err := dao.NewQuery(ctx).ListEndpointsWithFilters(userInfo, page, pageSize, agentID, wireguardID, keyword)
	if err != nil {
		return nil, err
	}
	count, err := dao.NewQuery(ctx).CountEndpointsWithFilters(userInfo, agentID, wireguardID, keyword)
	if err != nil {
		return nil, err
	}
	resp := lo.Map(list, func(item *models.Endpoint, _ int) *pb.Endpoint {
		return item.ToPB()
	})
	return &pb.ListEndpointsResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "success"}, Endpoints: resp, Total: lo.ToPtr(int32(count))}, nil
}
