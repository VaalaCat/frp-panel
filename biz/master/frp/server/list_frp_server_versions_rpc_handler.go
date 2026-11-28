package server

import (
	"github.com/VaalaCat/frp-panel/biz/master/agent"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func ListFRPServerVersions(ctx *app.Context, req *pb.ListFRPServerVersionsRequest) (*pb.ListFRPServerVersionsResponse, error) {
	owner, err := agent.ValidateAgentRequest(ctx, req.GetBase())
	if err != nil {
		return nil, err
	}
	servers, err := dao.NewQuery(ctx).ListFRPServerVersions(owner)
	if err != nil {
		if ctx.Err() != nil {
			return nil, status.FromContextError(ctx.Err()).Err()
		}
		return nil, status.Error(codes.Internal, "cannot list frp server versions")
	}
	resp := &pb.ListFRPServerVersionsResponse{
		Status:  &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "ok"},
		Servers: make([]*pb.FRPServerVersion, 0, len(servers)),
	}
	var auth *pb.FRPServerAuth
	for _, server := range servers {
		version := &pb.FRPServerVersion{FrpServerId: server.FRPServerID, Version: server.Version}
		if server.PlatformAuth {
			if auth == nil {
				auth, err = loadFRPServerAuth(ctx, owner.OwnerUserID, owner.TenantID)
				if err != nil {
					return nil, err
				}
			}
			version.PlatformAuth = auth
		}
		resp.Servers = append(resp.Servers, version)
	}
	return resp, nil
}
