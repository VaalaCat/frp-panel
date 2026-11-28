package wg

import (
	"errors"

	"github.com/VaalaCat/frp-panel/biz/master/agent"
	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
)

func ReportWireGuardRuntimeInfo(ctx *app.Context, req *pb.ReportWireGuardRuntimeInfoReq) (*pb.ReportWireGuardRuntimeInfoResp, error) {
	owner, err := agent.ValidateAgentRequest(ctx, req.GetBase())
	if err != nil {
		return nil, err
	}
	if req.GetRuntimeInfo() == nil || req.GetInterfaceName() == "" {
		return nil, errors.New("invalid wireguard runtime report")
	}
	var (
		interfaceName = req.GetInterfaceName()
		agentID       = req.GetBase().GetAgentId()
		log           = ctx.Logger().WithField("op", "ReportWireGuardRuntimeInfo")
	)

	wgIfce, err := dao.NewQuery(ctx).AdminGetWireGuardByAgentIDAndInterfaceName(agentID, interfaceName)
	if err != nil {
		log.WithError(err).Errorf("failed to get wireguard by agent id and interface name, agentID: [%s], interfaceName: [%s]", agentID, interfaceName)
		return nil, errors.New("failed to get wireguard by agent id and interface name")
	}

	if wgIfce.UserId != uint32(owner.OwnerUserID) || wgIfce.TenantId != uint32(owner.TenantID) || wgIfce.MemberKind == defs.WGMemberExternal {
		return nil, errors.New("wireguard does not belong to agent")
	}
	if req.GetRuntimeInfo().GetAgentId() != owner.AgentID || req.GetRuntimeInfo().GetInterfaceName() != interfaceName {
		return nil, errors.New("wireguard runtime identity mismatch")
	}
	networkTopologyCache := ctx.GetApp().GetNetworkTopologyCache()
	networkTopologyCache.SetRuntimeInfo(uint(wgIfce.ID), req.GetRuntimeInfo())

	return &pb.ReportWireGuardRuntimeInfoResp{
		Status: &pb.Status{
			Code:    pb.RespCode_RESP_CODE_SUCCESS,
			Message: "success",
		},
	}, nil
}
