package server

import (
	"github.com/VaalaCat/frp-panel/biz/master/agent"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func ReportFRPTraffic(ctx *app.Context, req *pb.ReportFRPTrafficRequest) (*pb.CommonResponse, error) {
	owner, err := agent.ValidateAgentRequest(ctx, req.GetBase())
	if err != nil {
		return nil, err
	}
	cache := ctx.GetApp().GetFRPServerRuntimeCache()
	if cache == nil || ctx.GetApp().GetControlConnections() == nil {
		return nil, status.Error(codes.Unavailable, "agent control unavailable")
	}
	unlock := cache.LockResource(req.GetFrpServerId())
	defer unlock()
	connection := ctx.GetApp().GetControlConnections().AgentConnection(owner.AgentID)
	if req.GetSessionId() == "" || !connection.GetOnline() || connection.GetSessionId() != req.GetSessionId() {
		return nil, status.Error(codes.FailedPrecondition, "agent control session changed")
	}
	server, err := dao.NewQuery(ctx).GetFRPServerForAgent(owner, req.GetFrpServerId())
	if err != nil {
		return nil, err
	}
	if err := dao.NewMutation(ctx).SaveFRPTraffic(server, req); err != nil {
		return nil, err
	}
	return &pb.CommonResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "received"}}, nil
}
