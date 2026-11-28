package worker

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

// RedeployWorkerV2 先验证整批分配和在线会话，再发送一次命令；不修改配置版本，也不换连接重试。
func RedeployWorkerV2(ctx *app.Context, req *pb.RedeployWorkerRequest) (*pb.CommonResponse, error) {
	if req.GetWorkerId() == "" || req.GetExpectedVersion() < 1 {
		return nil, fmt.Errorf("worker id and expected version required")
	}
	query := dao.NewQuery(ctx)
	owner := common.GetUserInfo(ctx)
	worker, err := query.GetWorkerForOwner(owner, req.GetWorkerId())
	if err != nil {
		return nil, err
	}
	if worker.Version != req.GetExpectedVersion() {
		return nil, dao.ErrWorkerVersionConflict
	}
	assigned := make(map[string]bool, len(worker.Agents))
	for _, agent := range worker.Agents {
		assigned[agent.AgentID] = true
	}
	agentIDs := req.GetAgentIds()
	if len(agentIDs) == 0 {
		agentIDs = agentIDsForWorker(worker)
	}
	if len(agentIDs) == 0 {
		return nil, fmt.Errorf("worker has no assigned agents")
	}
	connectors := make([]*defs.Connector, 0, len(agentIDs))
	seen := make(map[string]bool, len(agentIDs))
	for _, agentID := range agentIDs {
		if !assigned[agentID] {
			return nil, fmt.Errorf("worker is not assigned to agent %s", agentID)
		}
		if seen[agentID] {
			continue
		}
		seen[agentID] = true
		agent, err := query.GetAgent(owner, agentID)
		if err != nil {
			return nil, err
		}
		if agent.DesiredState != pb.AgentDesiredState_AGENT_DESIRED_STATE_RUNNING {
			return nil, fmt.Errorf("agent %s is stopped", agentID)
		}
		connector, err := rpc.GetAgentConnector(ctx.GetApp(), agentID)
		if err != nil {
			return nil, err
		}
		select {
		case <-connector.Done():
			return nil, fmt.Errorf("agent %s is offline", agentID)
		default:
		}
		connectors = append(connectors, connector)
	}
	callCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	for _, connector := range connectors {
		command := &pb.RedeployWorkerRequest{
			WorkerId: req.GetWorkerId(), AgentIds: []string{connector.AgentID}, ExpectedVersion: worker.Version,
		}
		reply, err := rpc.CallAgentConnector(app.NewContext(callCtx, ctx.GetApp()), connector, pb.Event_EVENT_REDEPLOY_WORKER, command)
		if err != nil {
			return nil, fmt.Errorf("redeploy worker on agent %s: %w", connector.AgentID, err)
		}
		response := &pb.CommonResponse{}
		if err := proto.Unmarshal(reply.GetData(), response); err != nil {
			return nil, err
		}
		if response.GetStatus().GetCode() != pb.RespCode_RESP_CODE_SUCCESS {
			return nil, fmt.Errorf("agent %s rejected worker redeploy", connector.AgentID)
		}
	}
	return &pb.CommonResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "redeploy requested"}}, nil
}
