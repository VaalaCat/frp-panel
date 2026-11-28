package agent

import (
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/proto"
)

func handleAgentStateChanged(ctx *app.Context, message *pb.MasterMessage) *pb.AgentMessage {
	info := &pb.AgentInfo{}
	if err := proto.Unmarshal(message.GetData(), info); err != nil || info.GetAgentId() != ctx.GetApp().GetConfig().Agent.ID || info.GetAgentId() == "" || info.GetVersion() < 1 {
		return app.AgentErrorResponse(message, codes.InvalidArgument, "invalid agent state change")
	}
	desired := pb.AgentDesiredState_AGENT_DESIRED_STATE_RUNNING
	if message.GetEvent() == pb.Event_EVENT_STOP_AGENT {
		desired = pb.AgentDesiredState_AGENT_DESIRED_STATE_STOPPED
	}
	if info.GetDesiredState() != desired {
		return app.AgentErrorResponse(message, codes.InvalidArgument, "agent state does not match event")
	}
	return requestAgentSync(ctx.GetApp(), message)
}
