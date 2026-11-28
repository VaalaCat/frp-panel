package wg

import (
	"errors"

	"github.com/VaalaCat/frp-panel/common"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
)

func DeleteWireGuardLink(ctx *app.Context, req *pb.DeleteWireGuardLinkRequest) (*pb.DeleteWireGuardLinkResponse, error) {
	userInfo := common.GetUserInfo(ctx)
	if !userInfo.Valid() {
		return nil, errors.New("invalid user")
	}
	id := uint(req.GetId())
	if id == 0 {
		return nil, errors.New("invalid id")
	}

	q := dao.NewQuery(ctx)
	m := dao.NewMutation(ctx)

	link, err := q.GetWireGuardLinkByID(userInfo, id)
	if err != nil {
		return nil, err
	}

	rev, err := q.GetWireGuardLinkByWireGuardIDs(userInfo, link.ToWireGuardID, link.FromWireGuardID)
	if err != nil {
		return nil, err
	}

	if err := m.DeleteWireGuardLinkPair(userInfo, link.ID, rev.ID); err != nil {
		return nil, err
	}

	// Task 14: 防抖会自动合并重复调用，覆盖“未触发重算的操作”场景，简单可靠。
	DefaultNotifier.Notify(ctx, link.NetworkID)

	return &pb.DeleteWireGuardLinkResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "success"}}, nil
}
