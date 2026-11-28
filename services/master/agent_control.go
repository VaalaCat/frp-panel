package master

import (
	"github.com/VaalaCat/frp-panel/biz/master/agent"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
)

const agentProtocolVersion = 1

func (s *server) authenticateAgent(ctx *app.Context, request *pb.AgentMessage) (*pb.AgentRegistration, error) {
	// 首包必须注册 Agent，不再接受旧角色事件。
	if request.GetEvent() != pb.Event_EVENT_REGISTER_AGENT || request.GetKind() != pb.MessageKind_MESSAGE_KIND_REQUEST || request.GetRequestId() == "" || request.GetSessionId() != "" {
		return nil, status.Error(codes.InvalidArgument, "first frame must register an agent")
	}
	registration := &pb.AgentRegistration{}
	if err := proto.Unmarshal(request.GetData(), registration); err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid agent registration")
	}
	if registration.GetProtocolVersion() != agentProtocolVersion {
		return nil, status.Error(codes.FailedPrecondition, "unsupported agent protocol version")
	}
	if _, err := agent.ValidateAgentRequest(ctx, &pb.AgentBase{AgentId: request.GetAgentId(), Secret: request.GetSecret()}); err != nil {
		return nil, err
	}
	return registration, nil
}
