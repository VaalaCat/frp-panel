package wg

import (
	"errors"
	"fmt"

	"github.com/VaalaCat/frp-panel/common"
	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
)

func CreateEndpoint(ctx *app.Context, req *pb.CreateEndpointRequest) (*pb.CreateEndpointResponse, error) {
	userInfo := common.GetUserInfo(ctx)
	if !userInfo.Valid() {
		return nil, errors.New("invalid user")
	}
	e := req.GetEndpoint()
	if e == nil || len(e.GetHost()) == 0 || e.GetPort() == 0 {
		return nil, errors.New("invalid endpoint params")
	}

	// Endpoint 通过 agent_id 关联 Agent；写入前校验 Agent 存在且属于当前调用者。
	if _, err := dao.NewQuery(ctx).GetAgent(userInfo, e.GetAgentId()); err != nil {
		return nil, fmt.Errorf("invalid client id %q: %w", e.GetAgentId(), err)
	}

	entity := &models.EndpointEntity{Host: e.GetHost(), Port: e.GetPort(), AgentID: e.GetAgentId(), Type: e.GetType(), Uri: e.GetUri()}
	var networkID uint
	if id := uint(e.GetWireguardId()); id != 0 {
		member, err := dao.NewQuery(ctx).GetWireGuardByID(userInfo, id)
		if err != nil {
			return nil, err
		}
		if member.MemberKind == defs.WGMemberExternal || member.AgentIDOrEmpty() != e.GetAgentId() {
			return nil, errors.New("endpoint must belong to a managed interface on the same agent")
		}
		entity.WireGuardID = &id
		networkID = member.NetworkID
	}
	if err := dao.NewMutation(ctx).CreateEndpoint(userInfo, entity); err != nil {
		return nil, err
	}
	if networkID != 0 {
		DefaultNotifier.Notify(ctx, networkID)
	}
	return &pb.CreateEndpointResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "success"}, Endpoint: &pb.Endpoint{Uuid: entity.UUID, Host: entity.Host, Port: entity.Port, AgentId: entity.AgentID, WireguardId: e.GetWireguardId(), WireguardUuid: e.GetWireguardUuid(), Type: entity.Type, Uri: entity.Uri}}, nil
}
