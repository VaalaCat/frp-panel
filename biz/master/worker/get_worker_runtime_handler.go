package worker

import (
	"fmt"
	"time"

	"github.com/VaalaCat/frp-panel/common"
	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/samber/lo"
)

// GetWorkerRuntime 校验账户归属和部署关系，再读取当前报告。
func GetWorkerRuntime(ctx *app.Context, req *pb.GetWorkerRuntimeRequest) (*pb.GetWorkerRuntimeResponse, error) {
	// 1. 确认请求指向该账户的一个有效部署。
	if req == nil || req.GetWorkerId() == "" || req.GetAgentId() == "" {
		return nil, fmt.Errorf("invalid worker runtime query")
	}
	worker, err := dao.NewQuery(ctx).GetWorkerForOwner(common.GetUserInfo(ctx), req.GetWorkerId())
	if err != nil {
		return nil, err
	}
	if !lo.Contains(agentIDsForWorker(worker), req.GetAgentId()) {
		return nil, fmt.Errorf("worker is not assigned to agent")
	}

	// 2. 组装部署报告并返回标准状态。
	response := BuildRuntimeResponse(ctx, req.GetAgentId(), worker.ID, worker.Version)
	response.Status = &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "ok"}
	return response, nil
}

// BuildRuntimeResponse 为已确认归属的部署组装报告，并核对当前控制会话。
func BuildRuntimeResponse(ctx *app.Context, agentID, workerID string, targetVersion int64) *pb.GetWorkerRuntimeResponse {
	// 1. 先取缓存副本，再核对连接及会话，避免锁等待期间的会话变更。
	response := &pb.GetWorkerRuntimeResponse{TargetVersion: targetVersion}
	var record *defs.WorkerRuntimeRecord
	if cache := ctx.GetApp().GetWorkerRuntimeCache(); cache != nil {
		record = cache.Get(agentID, workerID)
	}
	if connections := ctx.GetApp().GetControlConnections(); connections != nil {
		response.AgentConnection = connections.AgentConnection(agentID)
	}
	if record == nil {
		return response
	}
	// 2. 按现有 Worker 运行规则标记报告是否为当前事实。
	response.Runtime = record.Runtime
	response.ReceivedAtMs = record.ReceivedAt.UnixMilli()
	response.Freshness = pb.WorkerRuntimeFreshness_WORKER_RUNTIME_FRESHNESS_STALE
	if response.AgentConnection.GetOnline() && response.AgentConnection.GetSessionId() == record.SessionID && time.Since(record.ReceivedAt) < defs.WorkerRuntimeStaleAfter {
		response.Freshness = pb.WorkerRuntimeFreshness_WORKER_RUNTIME_FRESHNESS_FRESH
	}
	return response
}
