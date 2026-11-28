package wg

import (
	"errors"

	"github.com/VaalaCat/frp-panel/common"
	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/VaalaCat/frp-panel/services/rpc"
)

func DeleteNetwork(ctx *app.Context, req *pb.DeleteNetworkRequest) (*pb.DeleteNetworkResponse, error) {
	userInfo := common.GetUserInfo(ctx)
	if !userInfo.Valid() {
		return nil, errors.New("invalid user")
	}
	id := uint(req.GetId())
	if id == 0 {
		return nil, errors.New("invalid id")
	}

	// D-net:级联删除前先给每个 managed 成员发一次 teardown 事件,通知其 frp-panel agent
	// 拆除本地 WG 接口——不然开外键后 networks.WireGuard 的既有 CASCADE 会静默清空这些
	// 成员的 DB 行,主机上真实的 WG 接口无痕残留(真 bug)。external 无 Agent,跳过。
	members, err := dao.NewQuery(ctx).GetWireGuardsByNetworkID(userInfo, id)
	if err != nil {
		return nil, err
	}
	emitNetworkTeardownEvents(ctx, members)

	if err := dao.NewMutation(ctx).DeleteNetwork(userInfo, id); err != nil {
		return nil, err
	}
	return &pb.DeleteNetworkResponse{
		Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "success"},
	}, nil
}

// networkTeardownSender 是 DeleteNetwork 逐成员发 teardown 事件的注入点;生产实现走
// rpc.CallAgentTyped,测试替换成 fake(记录被调用的 agentID 序列)——镜像 diagnose.go 的
// callDiagnose 写法。
var networkTeardownSender = func(ctx *app.Context, agentID, interfaceName string) error {
	resp := &pb.DeleteWireGuardResponse{}
	return rpc.CallAgentTyped(ctx, agentID, pb.Event_EVENT_DELETE_WIREGUARD, &pb.DeleteWireGuardRequest{
		AgentId:       &agentID,
		InterfaceName: &interfaceName,
	}, resp)
}

// emitNetworkTeardownEvents 给每个 managed 成员各发一次 EVENT_DELETE_WIREGUARD。只通知目标
// 自身,不像 emitDeleteWireGuardEvent 那样再给其余 peer 重新 patch 拓扑——整网即将被 CASCADE
// 清空,patch 剩余 peer 没有意义,且会造成 O(members^2) 无谓重算。external 没有 Agent,
// 不跑 frp-panel,跳过。
func emitNetworkTeardownEvents(ctx *app.Context, members []*models.WireGuard) {
	log := ctx.Logger().WithField("op", "emitNetworkTeardownEvents")
	for _, m := range members {
		if m == nil || m.MemberKind == defs.WGMemberExternal || m.AgentID == nil {
			continue
		}
		if err := networkTeardownSender(ctx, *m.AgentID, m.Name); err != nil {
			log.WithError(err).Warnf("network teardown: delete wireguard event send to agent failed, agent id: [%s]", *m.AgentID)
		}
	}
}
