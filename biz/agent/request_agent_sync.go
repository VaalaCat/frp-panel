package agent

import (
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/proto"
)

// requestAgentSync 先记录触发再确认收到，真实拉取和应用在业务循环中执行。
func requestAgentSync(instance app.Application, message *pb.MasterMessage) *pb.AgentMessage {
	controller := instance.GetAgentController()
	if controller == nil {
		return app.AgentErrorResponse(message, codes.Unavailable, "agent business controller unavailable")
	}
	// 确认收到之前先交给业务循环，不等待配置执行。
	controller.RequestSync()
	data, err := proto.Marshal(&pb.CommonResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "received"}})
	if err != nil {
		return app.AgentErrorResponse(message, codes.Internal, err.Error())
	}
	return &pb.AgentMessage{Event: message.GetEvent(), Data: data}
}
