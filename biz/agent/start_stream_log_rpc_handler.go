package agent

import (
	"context"
	"fmt"

	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/utils/logger"
)

func StartStreamLog(ctx *app.Context, req *pb.StartSteamLogRequest) (*pb.CommonResponse, error) {
	if req.GetSessionId() == "" {
		return nil, fmt.Errorf("log session id is required")
	}
	streamCtx, cancel := context.WithCancel(ctx)
	stream, err := ctx.GetApp().GetMasterCli().Call().PushAgentStreamLog(streamCtx)
	if err != nil {
		cancel()
		return nil, err
	}
	cfg := ctx.GetApp().GetConfig()
	if err := stream.Send(&pb.PushAgentStreamLogReq{SessionId: req.GetSessionId(), Base: &pb.AgentBase{AgentId: cfg.Agent.ID, Secret: cfg.Agent.Secret}}); err != nil {
		cancel()
		return nil, err
	}
	// 取消 RPC 解除阻塞的 Send；不与发送循环并发调用 CloseSend。
	query := &logger.LogQuery{
		Packages:    req.GetPkgs(),
		Before:      req.GetBefore(),
		Limit:       int(req.GetLimit()),
		HistoryOnly: req.GetHistoryOnly(),
	}
	err = ctx.GetApp().GetStreamLogHookMgr().Start(streamCtx, req.GetSessionId(), query,
		func(line string) error {
			return stream.Send(&pb.PushAgentStreamLogReq{Log: []byte(line)})
		}, cancel)
	if err != nil {
		cancel()
		return nil, err
	}
	// 上传端也观察 Master 提前结束或拒绝配对，空闲时无需等下一条日志。
	go func() { defer cancel(); _ = stream.RecvMsg(&pb.PushStreamLogResp{}) }()
	return &pb.CommonResponse{}, nil
}
