package worker

import (
	"errors"

	"github.com/VaalaCat/frp-panel/biz/master/agent"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gorm.io/gorm"
)

func PullWorkerConfig(ctx *app.Context, req *pb.PullWorkerConfigRequest) (*pb.PullWorkerConfigResponse, error) {
	owner, err := agent.ValidateAgentRequest(ctx, req.GetBase())
	if err != nil {
		return nil, err
	}
	if owner.DesiredState != pb.AgentDesiredState_AGENT_DESIRED_STATE_RUNNING {
		return nil, status.Error(codes.FailedPrecondition, "agent is stopped")
	}
	if req.GetWorkerId() == "" {
		return nil, status.Error(codes.InvalidArgument, "worker id required")
	}
	worker, err := dao.NewQuery(ctx).GetWorkerForAgent(owner, req.GetWorkerId())
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, status.Error(codes.NotFound, "worker not found")
	}
	if err != nil {
		if ctx.Err() != nil {
			return nil, status.FromContextError(ctx.Err()).Err()
		}
		return nil, status.Error(codes.Internal, "cannot pull worker config")
	}
	return &pb.PullWorkerConfigResponse{
		Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "ok"},
		Worker: worker.ToPB(),
	}, nil
}
