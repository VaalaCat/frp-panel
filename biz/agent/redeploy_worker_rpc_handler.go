package agent

import (
	"context"
	"fmt"
	"slices"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
)

func RedeployWorker(ctx *app.Context, req *pb.RedeployWorkerRequest) (*pb.CommonResponse, error) {
	cfg := ctx.GetApp().GetConfig()
	if req.GetWorkerId() == "" || req.GetExpectedVersion() < 1 || len(req.GetAgentIds()) != 1 || req.GetAgentIds()[0] != cfg.Agent.ID {
		return nil, fmt.Errorf("invalid worker redeploy target")
	}
	// 重新读取当前分配与版本，迟到命令不能重启已解绑或已经更新的配置。
	pullCtx, cancel := context.WithTimeout(ctx, defs.PullConfigDuration)
	defer cancel()
	response, err := ctx.GetApp().GetMasterCli().Call().PullWorkerConfig(pullCtx, &pb.PullWorkerConfigRequest{
		Base: &pb.AgentBase{AgentId: cfg.Agent.ID, Secret: cfg.Agent.Secret}, WorkerId: req.GetWorkerId(),
	})
	if err != nil {
		return nil, err
	}
	worker := response.GetWorker()
	if response.GetStatus().GetCode() != pb.RespCode_RESP_CODE_SUCCESS || worker.GetWorkerId() != req.GetWorkerId() ||
		worker.GetVersion() != req.GetExpectedVersion() || !slices.Contains(worker.GetAgentIds(), cfg.Agent.ID) {
		return nil, fmt.Errorf("worker redeploy assignment or version changed")
	}
	err = ctx.GetApp().GetWorkersManager().RedeployWorker(ctx, worker)
	if controller := ctx.GetApp().GetAgentController(); controller != nil {
		controller.RequestReport()
	}
	if err != nil {
		return nil, err
	}
	return &pb.CommonResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "redeploy requested"}}, nil
}
