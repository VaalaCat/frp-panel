package client

import (
	"github.com/VaalaCat/frp-panel/biz/master/agent"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func ListFRPClientVersions(ctx *app.Context, req *pb.ListFRPClientVersionsRequest) (*pb.ListFRPClientVersionsResponse, error) {
	owner, err := agent.ValidateAgentRequest(ctx, req.GetBase())
	if err != nil {
		return nil, err
	}
	clients, err := dao.NewQuery(ctx).ListFRPClientVersions(owner)
	if err != nil {
		if ctx.Err() != nil {
			return nil, status.FromContextError(ctx.Err()).Err()
		}
		return nil, status.Error(codes.Internal, "cannot list frp client versions")
	}
	resp := &pb.ListFRPClientVersionsResponse{
		Agent:   owner.ToPB(),
		Status:  &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "ok"},
		Clients: make([]*pb.FRPClientVersion, 0, len(clients)),
	}
	for _, client := range clients {
		resp.Clients = append(resp.Clients, &pb.FRPClientVersion{FrpClientId: client.FRPClientID, Version: client.Version})
	}
	return resp, nil
}
