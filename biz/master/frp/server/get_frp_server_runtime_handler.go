package server

import (
	"time"

	"github.com/VaalaCat/frp-panel/common"
	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/samber/lo"
)

// GetFRPServerRuntime 校验资源归属并返回运行报告。
func GetFRPServerRuntime(ctx *app.Context, req *pb.GetFRPServerRuntimeRequest) (*pb.GetFRPServerRuntimeResponse, error) {
	// 1. 查询当前账户的资源配置。
	server, err := dao.NewQuery(ctx).GetFRPServer(common.GetUserInfo(ctx), req.GetFrpServerId())
	if err != nil {
		return nil, err
	}
	// 2. 组装运行报告。
	return BuildRuntimeResponse(ctx, lo.FromPtr(server.AgentID), server.FRPServerID, server.Version), nil
}

// BuildRuntimeResponse 从 Master 缓存组装运行报告和当前连接信息。
func BuildRuntimeResponse(ctx *app.Context, agentID, serverID string, version int64) *pb.GetFRPServerRuntimeResponse {
	// 1. 初始化响应并读取已绑定资源的缓存。
	response := &pb.GetFRPServerRuntimeResponse{
		Status:        &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "ok"},
		TargetVersion: version,
	}
	if agentID == "" {
		return response
	}
	var record *defs.FRPServerRuntimeRecord
	if cache := ctx.GetApp().GetFRPServerRuntimeCache(); cache != nil {
		record = cache.Get(agentID, serverID)
	}
	// 2. 读取当前连接并核对缓存报告的新鲜度。
	if connections := ctx.GetApp().GetControlConnections(); connections != nil {
		response.AgentConnection = connections.AgentConnection(agentID)
	}
	if record == nil {
		return response
	}
	response.Runtime = record.Runtime
	response.ReceivedAtMs = record.ReceivedAt.UnixMilli()
	response.Freshness = pb.FRPRuntimeFreshness_FRP_RUNTIME_FRESHNESS_STALE
	if response.AgentConnection.GetOnline() && response.AgentConnection.GetSessionId() == record.SessionID && time.Since(record.ReceivedAt) < defs.FRPServerRuntimeStaleAfter {
		response.Freshness = pb.FRPRuntimeFreshness_FRP_RUNTIME_FRESHNESS_FRESH
	}
	return response
}
