package wg

import (
	"errors"

	"github.com/VaalaCat/frp-panel/common"
	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
)

func GetWireGuard(ctx *app.Context, req *pb.GetWireGuardRequest) (*pb.GetWireGuardResponse, error) {
	userInfo := common.GetUserInfo(ctx)
	if !userInfo.Valid() {
		return nil, errors.New("invalid user")
	}
	id := uint(req.GetId())
	if id == 0 {
		return nil, errors.New("invalid id")
	}
	wg, err := dao.NewQuery(ctx).GetWireGuardByID(userInfo, id)
	if err != nil {
		return nil, err
	}
	resp := wg.ToPB()
	if wg.MemberKind == defs.WGMemberExternal {
		// 单条 GET,额外一次网络成员查询不构成 N+1(Step 3a)。
		members, err := dao.NewQuery(ctx).GetWireGuardsByNetworkID(userInfo, wg.NetworkID)
		if err == nil {
			resp.ConfStale = externalConfStale(wg, members)
		}
	}
	return &pb.GetWireGuardResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "success"}, WireguardConfig: resp}, nil
}
