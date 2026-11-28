package agent

import (
	"github.com/VaalaCat/frp-panel/conf"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"google.golang.org/protobuf/proto"
)

func handlePing(_ *app.Context, _ *pb.MasterMessage) *pb.AgentMessage {
	data, _ := proto.Marshal(conf.GetVersion().ToProto())
	return &pb.AgentMessage{Event: pb.Event_EVENT_PONG, Data: data}
}
