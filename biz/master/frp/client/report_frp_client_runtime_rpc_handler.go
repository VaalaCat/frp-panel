package client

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

func ReportFRPClientRuntime(ctx *app.Context, req *pb.ReportFRPClientRuntimeRequest) (*pb.ReportFRPClientRuntimeResponse, error) {
	owner, err := agent.ValidateAgentRequest(ctx, req.GetBase())
	if err != nil {
		return nil, err
	}
	runtime := req.GetRuntime()
	if req.GetSessionId() == "" || req.GetSequence() == 0 || runtime.GetFrpClientId() == "" || runtime.GetAttemptedVersion() < 1 || runtime.GetAppliedVersion() < 0 || runtime.GetAppliedVersion() > runtime.GetAttemptedVersion() {
		return nil, status.Error(codes.InvalidArgument, "invalid frp client runtime report")
	}
	if runtime.GetDesiredState() != pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING && runtime.GetDesiredState() != pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED {
		return nil, status.Error(codes.InvalidArgument, "invalid frp client desired state")
	}
	cache := ctx.GetApp().GetFRPClientRuntimeCache()
	if cache == nil {
		return nil, status.Error(codes.Unavailable, "frp client runtime cache unavailable")
	}
	unlock := cache.LockResource(runtime.GetFrpClientId())
	defer unlock()
	client, err := dao.NewQuery(ctx).GetFRPClientForAgent(owner, runtime.GetFrpClientId())
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, status.Error(codes.NotFound, "frp client not found")
	}
	if err != nil {
		if ctx.Err() != nil {
			return nil, status.FromContextError(ctx.Err()).Err()
		}
		return nil, status.Error(codes.Internal, "cannot read frp client")
	}
	if runtime.GetAttemptedVersion() > client.Version {
		return nil, status.Error(codes.InvalidArgument, "frp client runtime exceeds saved version")
	}
	if err := ctx.Err(); err != nil {
		return nil, status.FromContextError(err).Err()
	}
	if err := cache.Save(owner.AgentID, req.GetSessionId(), req.GetSequence(), runtime); err != nil {
		return nil, err
	}
	return &pb.ReportFRPClientRuntimeResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "received"}}, nil
}
