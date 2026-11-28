package agent

import (
	"context"
	"fmt"
	"time"

	"github.com/VaalaCat/frp-panel/common"
	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/VaalaCat/frp-panel/services/rpc"
	"google.golang.org/protobuf/proto"
)

// UpgradeAgent 先验证整批归属和在线连接，再向捕获的会话下发一次性升级命令。
func UpgradeAgent(ctx *app.Context, req *pb.UpgradeAgentRequest) (*pb.CommonResponse, error) {
	if len(req.GetAgentIds()) == 0 || len(req.GetAgentIds()) > 100 {
		return nil, fmt.Errorf("1 to 100 agent_ids required")
	}
	callCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	connectors := make([]*defs.Connector, 0, len(req.GetAgentIds()))
	seen := map[string]bool{}
	for _, id := range req.GetAgentIds() {
		if seen[id] {
			continue
		}
		seen[id] = true
		if _, err := dao.NewQuery(ctx).GetAgent(common.GetUserInfo(ctx), id); err != nil {
			return nil, err
		}
		connector, err := rpc.GetAgentConnector(ctx.GetApp(), id)
		if err != nil {
			return nil, err
		}
		connectors = append(connectors, connector)
	}
	for _, connector := range connectors {
		command := proto.Clone(req).(*pb.UpgradeAgentRequest)
		command.AgentIds = []string{connector.AgentID}
		reply, err := rpc.CallAgentConnector(app.NewContext(callCtx, ctx.GetApp()), connector, pb.Event_EVENT_UPGRADE_FRPP, command)
		if err != nil {
			return nil, fmt.Errorf("upgrade agent %s: %w", connector.AgentID, err)
		}
		response := &pb.CommonResponse{}
		if err := proto.Unmarshal(reply.GetData(), response); err != nil {
			return nil, err
		}
		if response.GetStatus() == nil || response.GetStatus().GetCode() != pb.RespCode_RESP_CODE_SUCCESS {
			return nil, fmt.Errorf("agent %s rejected upgrade: %s", connector.AgentID, response.GetStatus().GetMessage())
		}
	}
	return &pb.CommonResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "accepted"}}, nil
}
