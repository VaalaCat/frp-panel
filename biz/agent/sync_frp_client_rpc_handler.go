package agent

import (
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/proto"
)

func handleFRPClientChanged(ctx *app.Context, message *pb.MasterMessage) *pb.AgentMessage {
	change := &pb.FRPClientChanged{}
	if err := proto.Unmarshal(message.GetData(), change); err != nil || change.GetFrpClientId() == "" || change.GetVersion() < 1 {
		return app.AgentErrorResponse(message, codes.InvalidArgument, "invalid frp client change")
	}
	return requestAgentSync(ctx.GetApp(), message)
}
