package server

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

func ReportFRPServerRuntime(ctx *app.Context, req *pb.ReportFRPServerRuntimeRequest) (*pb.ReportFRPServerRuntimeResponse, error) {
	owner, err := agent.ValidateAgentRequest(ctx, req.GetBase())
	if err != nil {
		return nil, err
	}
	runtime := req.GetRuntime()
	if req.GetSessionId() == "" || req.GetSequence() == 0 || runtime.GetFrpServerId() == "" || runtime.GetAttemptedVersion() < 1 || runtime.GetAppliedVersion() < 0 || runtime.GetAppliedVersion() > runtime.GetAttemptedVersion() {
		return nil, status.Error(codes.InvalidArgument, "invalid frp server runtime report")
	}
	if runtime.GetDesiredState() != pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING && runtime.GetDesiredState() != pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED {
		return nil, status.Error(codes.InvalidArgument, "invalid frp server desired state")
	}
	cache := ctx.GetApp().GetFRPServerRuntimeCache()
	if cache == nil {
		return nil, status.Error(codes.Unavailable, "frp server runtime cache unavailable")
	}
	unlock := cache.LockResource(runtime.GetFrpServerId())
	defer unlock()
	server, err := dao.NewQuery(ctx).GetFRPServerForAgent(owner, runtime.GetFrpServerId())
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, status.Error(codes.NotFound, "frp server not found")
	}
	if err != nil {
		if ctx.Err() != nil {
			return nil, status.FromContextError(ctx.Err()).Err()
		}
		return nil, status.Error(codes.Internal, "cannot read frp server")
	}
	if runtime.GetAttemptedVersion() > server.Version {
		return nil, status.Error(codes.InvalidArgument, "frp server runtime exceeds saved version")
	}
	if err := ctx.Err(); err != nil {
		return nil, status.FromContextError(err).Err()
	}
	if err := cache.Save(owner.AgentID, req.GetSessionId(), req.GetSequence(), runtime); err != nil {
		return nil, err
	}
	return &pb.ReportFRPServerRuntimeResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "received"}}, nil
}
