package master

import (
	"context"

	"github.com/VaalaCat/frp-panel/biz/master/agent"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// ReportAgentMetrics 校验节点凭据并将主机资源报告交给内存缓存。
func (s *server) ReportAgentMetrics(ctx context.Context, req *pb.ReportAgentMetricsRequest) (*pb.CommonResponse, error) {
	// 1. 使用节点身份凭据认证报告来源。
	owner, err := agent.ValidateAgentRequest(app.NewContext(ctx, s.appInstance), req.GetBase())
	if err != nil {
		return nil, err
	}

	// 2. 检查会话和序号后写入该节点的窗口。
	cache := s.appInstance.GetAgentMetricsCache()
	if cache == nil {
		return nil, status.Error(codes.Unavailable, "agent metrics cache unavailable")
	}
	if err := cache.Save(owner.AgentID, req.GetSessionId(), req.GetSequence(), req.GetMetrics()); err != nil {
		return nil, err
	}
	return &pb.CommonResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "received"}}, nil
}
