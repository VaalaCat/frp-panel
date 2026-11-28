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

func PullFRPServerConfig(ctx *app.Context, req *pb.PullFRPServerConfigRequest) (*pb.PullFRPServerConfigResponse, error) {
	owner, err := agent.ValidateAgentRequest(ctx, req.GetBase())
	if err != nil {
		return nil, err
	}
	if req.GetFrpServerId() == "" {
		return nil, status.Error(codes.InvalidArgument, "frp server id required")
	}
	server, err := dao.NewQuery(ctx).GetFRPServerForAgent(owner, req.GetFrpServerId())
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, status.Error(codes.NotFound, "frp server not found")
	}
	if err != nil {
		if ctx.Err() != nil {
			return nil, status.FromContextError(ctx.Err()).Err()
		}
		return nil, status.Error(codes.Internal, "cannot pull frp server config")
	}
	rawConfig, err := buildStoredFRPServerConfig(server)
	if err != nil {
		return nil, status.Error(codes.Internal, "cannot build frp server config")
	}
	target := server.ToPB()
	target.RawConfig = rawConfig
	var auth *pb.FRPServerAuth
	if server.PlatformAuth {
		auth, err = loadFRPServerAuth(ctx, server.OwnerUserID, server.TenantID)
		if err != nil {
			return nil, err
		}
	}
	return &pb.PullFRPServerConfigResponse{
		Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "ok"}, Server: target, PlatformAuth: auth,
	}, nil
}
