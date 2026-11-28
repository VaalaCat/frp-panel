package agent

import (
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
)

func StartAgent(ctx *app.Context, req *pb.StartAgentRequest) (*pb.StartAgentResponse, error) {
	agent, err := updateAgentState(ctx, req.GetAgentId(), req.GetExpectedVersion(), pb.AgentDesiredState_AGENT_DESIRED_STATE_RUNNING)
	if err != nil {
		return nil, err
	}
	return &pb.StartAgentResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "ok"}, Agent: agent}, nil
}
