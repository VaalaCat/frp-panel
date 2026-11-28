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

func PullFRPClientConfig(ctx *app.Context, req *pb.PullFRPClientConfigRequest) (*pb.PullFRPClientConfigResponse, error) {
	owner, err := agent.ValidateAgentRequest(ctx, req.GetBase())
	if err != nil {
		return nil, err
	}
	if req.GetFrpClientId() == "" {
		return nil, status.Error(codes.InvalidArgument, "frp client id required")
	}
	client, proxies, visitors, err := dao.NewQuery(ctx).GetFRPClientTargetSnapshot(owner, req.GetFrpClientId())
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, status.Error(codes.NotFound, "frp client not found")
	}
	if err != nil {
		if ctx.Err() != nil {
			return nil, status.FromContextError(ctx.Err()).Err()
		}
		return nil, status.Error(codes.Internal, "cannot pull frp client config")
	}
	target, err := buildFRPClientTarget(client, proxies, visitors)
	if err != nil {
		if ctx.Err() != nil {
			return nil, status.FromContextError(ctx.Err()).Err()
		}
		return nil, status.Error(codes.Internal, "cannot build frp client config")
	}
	return &pb.PullFRPClientConfigResponse{
		Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "ok"}, Client: target,
	}, nil
}
