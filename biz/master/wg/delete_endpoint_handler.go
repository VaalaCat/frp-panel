package wg

import (
	"errors"

	"github.com/VaalaCat/frp-panel/common"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
)

func DeleteEndpoint(ctx *app.Context, req *pb.DeleteEndpointRequest) (*pb.DeleteEndpointResponse, error) {
	userInfo := common.GetUserInfo(ctx)
	if !userInfo.Valid() {
		return nil, errors.New("invalid user")
	}
	id := uint(req.GetId())
	if id == 0 {
		return nil, errors.New("invalid id")
	}
	endpoint, err := dao.NewQuery(ctx).GetEndpointByID(userInfo, id)
	if err != nil {
		return nil, err
	}
	if err := dao.NewMutation(ctx).DeleteEndpoint(userInfo, id); err != nil {
		return nil, err
	}
	if endpoint.WireGuard != nil {
		DefaultNotifier.Notify(ctx, endpoint.WireGuard.NetworkID)
	}
	return &pb.DeleteEndpointResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "success"}}, nil
}
