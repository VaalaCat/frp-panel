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

func ReportWorkerRuntime(ctx *app.Context, req *pb.ReportWorkerRuntimeRequest) (*pb.ReportWorkerRuntimeResponse, error) {
	owner, err := agent.ValidateAgentRequest(ctx, req.GetBase())
	if err != nil {
		return nil, err
	}
	runtimeInfo := req.GetRuntime()
	if req.GetSessionId() == "" || req.GetSequence() == 0 || runtimeInfo.GetWorkerId() == "" || runtimeInfo.GetAttemptedVersion() < 0 || runtimeInfo.GetAppliedVersion() < 0 || runtimeInfo.GetAppliedVersion() > runtimeInfo.GetAttemptedVersion() {
		return nil, status.Error(codes.InvalidArgument, "invalid worker runtime report")
	}
	cache := ctx.GetApp().GetWorkerRuntimeCache()
	if cache == nil {
		return nil, status.Error(codes.Unavailable, "worker runtime cache unavailable")
	}
	unlock := cache.LockResource(runtimeInfo.GetWorkerId())
	defer unlock()
	worker, err := dao.NewQuery(ctx).GetWorkerForAgent(owner, runtimeInfo.GetWorkerId())
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, status.Error(codes.NotFound, "worker not found")
	}
	if err != nil {
		if ctx.Err() != nil {
			return nil, status.FromContextError(ctx.Err()).Err()
		}
		return nil, status.Error(codes.Internal, "cannot read worker")
	}
	if runtimeInfo.GetAttemptedVersion() > worker.Version {
		return nil, status.Error(codes.InvalidArgument, "worker runtime exceeds saved version")
	}
	if err := ctx.Err(); err != nil {
		return nil, status.FromContextError(err).Err()
	}
	if err := cache.Save(owner.AgentID, req.GetSessionId(), req.GetSequence(), runtimeInfo); err != nil {
		return nil, err
	}
	return &pb.ReportWorkerRuntimeResponse{
		Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "received"},
	}, nil
}
