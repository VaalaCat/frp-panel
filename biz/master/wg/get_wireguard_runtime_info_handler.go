package wg

import (
	"errors"

	"github.com/VaalaCat/frp-panel/common"
	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/VaalaCat/frp-panel/services/rpc"
)

var callGetWireGuardRuntimeInfo = func(ctx *app.Context, agentID, interfaceName string, resp *pb.GetWireGuardRuntimeInfoResponse) error {
	return rpc.CallAgentTyped(ctx, agentID, pb.Event_EVENT_GET_WIREGUARD_RUNTIME_INFO, &pb.GetWireGuardRuntimeInfoRequest{
		InterfaceName: &interfaceName,
	}, resp)
}

func GetWireGuardRuntimeInfo(ctx *app.Context, req *pb.GetWireGuardRuntimeInfoRequest) (*pb.GetWireGuardRuntimeInfoResponse, error) {
	log := ctx.Logger().WithField("op", "GetWireGuardRuntimeInfo")

	userInfo := common.GetUserInfo(ctx)
	if !userInfo.Valid() {
		log.Errorf("invalid user")
		return nil, errors.New("invalid user")
	}

	wgRecord, err := dao.NewQuery(ctx).GetWireGuardByID(userInfo, uint(req.GetId()))
	if err != nil {
		log.WithError(err).Errorf("get wireguard by id failed, agentID: [%s], id: [%d]", req.GetAgentId(), req.GetId())
		return nil, errors.New("get wireguard by id failed")
	}
	members, err := dao.NewQuery(ctx).GetWireGuardsByNetworkID(userInfo, wgRecord.NetworkID)
	if err != nil {
		return nil, errors.New("get network wireguards failed")
	}
	names, labelErr := buildWireGuardDisplayNames(members)
	if labelErr != nil {
		// behavior change: display labels are best effort and must not fail runtime reads.
		log.WithError(labelErr).WithField("network_id", wgRecord.NetworkID).WithField("wireguard_id", wgRecord.ID).
			Warn("build wireguard runtime display names partially failed")
	}

	if wgRecord.MemberKind == defs.WGMemberExternal {
		return externalRuntimeInfo(ctx, wgRecord, names)
	}

	resp := &pb.GetWireGuardRuntimeInfoResponse{}
	if err := callGetWireGuardRuntimeInfo(ctx, wgRecord.AgentIDOrEmpty(), wgRecord.Name, resp); err != nil {
		log.WithError(err).Errorf("failed to call get wireguard runtime info with agentID: [%s], id: [%d]", wgRecord.AgentIDOrEmpty(), req.GetId())
		return nil, errors.New("failed to call get wireguard runtime info")
	}
	if info := resp.GetWgDeviceRuntimeInfo(); info != nil {
		info.AgentId = wgRecord.AgentIDOrEmpty()
		info.VirtualIp = wgRecord.LocalAddress
		// behavior change: runtime labels resolve current persisted display_name.
		fillRuntimeDisplayNames(info, uint32(wgRecord.ID), names)
	}

	log.Debugf("get wireguard runtime info success with agentID: [%s], interfaceName: [%s], runtimeInfo: [%s]",
		wgRecord.AgentIDOrEmpty(), wgRecord.Name, resp.GetWgDeviceRuntimeInfo().String())

	return resp, nil
}
