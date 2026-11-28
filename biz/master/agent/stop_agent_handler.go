package agent

import (
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
)

func StopAgent(ctx *app.Context, req *pb.StopAgentRequest) (*pb.StopAgentResponse, error) {
	agent, err := updateAgentState(ctx, req.GetAgentId(), req.GetExpectedVersion(), pb.AgentDesiredState_AGENT_DESIRED_STATE_STOPPED)
	if err != nil {
		return nil, err
	}
	return &pb.StopAgentResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "ok"}, Agent: agent}, nil
}
