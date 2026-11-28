package wg

import (
	"errors"

	"github.com/VaalaCat/frp-panel/common"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
)

func CreateWireGuardLink(ctx *app.Context, req *pb.CreateWireGuardLinkRequest) (*pb.CreateWireGuardLinkResponse, error) {
	userInfo := common.GetUserInfo(ctx)
	if !userInfo.Valid() {
		return nil, errors.New("invalid user")
	}
	l := req.GetWireguardLink()
	if l == nil || l.GetFromWireguardId() == 0 || l.GetToWireguardId() == 0 || l.GetFromWireguardId() == l.GetToWireguardId() {
		return nil, errors.New("invalid link params")
	}
	// 校验两端属于同一 network
	q := dao.NewQuery(ctx)
	mut := dao.NewMutation(ctx)

	from, err := q.GetWireGuardByID(userInfo, uint(l.GetFromWireguardId()))
	if err != nil {
		return nil, err
	}
	to, err := q.GetWireGuardByID(userInfo, uint(l.GetToWireguardId()))
	if err != nil {
		return nil, err
	}
	if from.NetworkID == 0 || from.NetworkID != to.NetworkID {
		return nil, errors.New("wireguard not in same network")
	}

	toEP, err := loadConfiguredLinkEndpoint(q, userInfo, l, from, to)
	if err != nil {
		return nil, err
	}
	pair, err := buildWireGuardLinkPair(l, from.NetworkID, toEP)
	if err != nil {
		return nil, err
	}
	if err := mut.CreateWireGuardLinkPair(userInfo, pair.forward, pair.reverse); err != nil {
		return nil, err
	}

	pair.forward.FromWireGuard, pair.forward.ToWireGuard = from, to
	// Task 14: 防抖会自动合并重复调用，覆盖“未触发重算的操作”场景，简单可靠。
	DefaultNotifier.Notify(ctx, pair.forward.NetworkID)

	return &pb.CreateWireGuardLinkResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "success"}, WireguardLink: pair.forward.ToPB()}, nil
}
