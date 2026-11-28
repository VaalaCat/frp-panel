package wg

import (
	"errors"

	"github.com/VaalaCat/frp-panel/common"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
)

func UpdateWireGuardLink(ctx *app.Context, req *pb.UpdateWireGuardLinkRequest) (*pb.UpdateWireGuardLinkResponse, error) {
	userInfo := common.GetUserInfo(ctx)
	if !userInfo.Valid() {
		return nil, errors.New("invalid user")
	}
	l := req.GetWireguardLink()
	if l == nil || l.GetId() == 0 || l.GetFromWireguardId() == 0 || l.GetToWireguardId() == 0 || l.GetFromWireguardId() == l.GetToWireguardId() {
		return nil, errors.New("invalid link params")
	}
	q := dao.NewQuery(ctx)
	mut := dao.NewMutation(ctx)

	m, err := q.GetWireGuardLinkByID(userInfo, uint(l.GetId()))
	if err != nil {
		return nil, err
	}

	if m.FromWireGuardID != uint(l.GetFromWireguardId()) || m.ToWireGuardID != uint(l.GetToWireguardId()) {
		return nil, errors.New("wireguard link endpoints cannot be changed")
	}
	reverse, err := q.GetWireGuardLinkByWireGuardIDs(userInfo, m.ToWireGuardID, m.FromWireGuardID)
	if err != nil {
		return nil, err
	}
	from, err := q.GetWireGuardByID(userInfo, m.FromWireGuardID)
	if err != nil {
		return nil, err
	}
	to, err := q.GetWireGuardByID(userInfo, m.ToWireGuardID)
	if err != nil {
		return nil, err
	}
	if from.NetworkID == 0 || from.NetworkID != to.NetworkID || from.NetworkID != m.NetworkID {
		return nil, errors.New("wireguard not in same network")
	}
	newEP, err := loadConfiguredLinkEndpoint(q, userInfo, l, from, to)
	if err != nil {
		return nil, err
	}
	pair, err := buildWireGuardLinkPair(l, m.NetworkID, newEP)
	if err != nil {
		return nil, err
	}
	pair.forward.ID, pair.forward.UUID = m.ID, m.UUID
	pair.reverse.ID, pair.reverse.UUID = reverse.ID, reverse.UUID
	if err := mut.UpdateWireGuardLinkPair(userInfo, pair.forward, pair.reverse); err != nil {
		return nil, err
	}

	pair.forward.FromWireGuard, pair.forward.ToWireGuard = from, to
	// Task 14: 防抖会自动合并重复调用，覆盖“未触发重算的操作”场景，简单可靠。
	DefaultNotifier.Notify(ctx, pair.forward.NetworkID)

	return &pb.UpdateWireGuardLinkResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "success"}, WireguardLink: pair.forward.ToPB()}, nil
}
