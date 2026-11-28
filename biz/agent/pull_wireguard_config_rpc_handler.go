package agent

import (
	"errors"

	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
)

// PullWireGuardConfigEvent 复用 Agent 的完整同步循环，确认收到后异步处理。
func PullWireGuardConfigEvent(ctx *app.Context, req *pb.CommonRequest) (*pb.CommonResponse, error) {
	controller := ctx.GetApp().GetAgentController()
	if controller == nil {
		return nil, errors.New("agent business controller unavailable")
	}
	controller.RequestSync()
	return &pb.CommonResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "received"}}, nil
}
