package agent

import (
	"fmt"
	"os"

	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/utils/logger"
)

func InstallWorkerd(ctx *app.Context, req *pb.InstallAgentWorkerdRequest) (*pb.CommonResponse, error) {
	if req.GetAgentId() != ctx.GetApp().GetConfig().Agent.ID {
		return nil, fmt.Errorf("install workerd agent identity mismatch")
	}
	if !ctx.GetApp().GetConfig().Agent.Features.EnableFunctions {
		logger.Logger(ctx).Errorf("function features are not enabled")
		return nil, fmt.Errorf("function features are not enabled")
	}

	workersMgr := ctx.GetApp().GetWorkersManager()

	cwd, err := os.Getwd()
	if err != nil {
		return nil, fmt.Errorf("get workerd installation directory: %w", err)
	}

	binPath, err := workersMgr.InstallWorkerd(ctx, req.GetDownloadUrl(), cwd)
	if err != nil {
		logger.Logger(ctx).Errorf("failed to install workerd: %v", err)
		return nil, fmt.Errorf("failed to install workerd: %v", err)
	}

	execMgr := ctx.GetApp().GetWorkerExecManager()
	execMgr.UpdateBinaryPath(binPath)

	return &pb.CommonResponse{
		Status: &pb.Status{
			Code:    pb.RespCode_RESP_CODE_SUCCESS,
			Message: "ok",
		},
	}, nil
}
