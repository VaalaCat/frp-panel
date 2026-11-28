package agent

import (
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/proto"
)

func handleWorkerChanged(ctx *app.Context, message *pb.MasterMessage) *pb.AgentMessage {
	change := &pb.WorkerChanged{}
	if err := proto.Unmarshal(message.GetData(), change); err != nil || change.GetWorkerId() == "" || change.GetVersion() < 1 {
		return app.AgentErrorResponse(message, codes.InvalidArgument, "invalid worker change")
	}
	return requestAgentSync(ctx.GetApp(), message)
}
