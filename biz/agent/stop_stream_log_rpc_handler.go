package agent

import (
	"fmt"

	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
)

func StopStreamLog(ctx *app.Context, req *pb.StopStreamLogRequest) (*pb.CommonResponse, error) {
	if req.GetSessionId() == "" {
		return nil, fmt.Errorf("log session id is required")
	}
	ctx.GetApp().GetStreamLogHookMgr().Stop(req.GetSessionId())
	return &pb.CommonResponse{}, nil
}
