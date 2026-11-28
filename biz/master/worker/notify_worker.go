package worker

import (
	"context"
	"sort"
	"time"

	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/rpc"
	"github.com/VaalaCat/frp-panel/utils/logger"
)

// notifyWorkerChanged 在数据提交后尽力通知一次，重试由 Agent 同步负责。
func notifyWorkerChanged(ctx *app.Context, agentIDs []string, workerID string, version int64) {
	unique := make(map[string]struct{}, len(agentIDs))
	for _, agentID := range agentIDs {
		if agentID != "" {
			unique[agentID] = struct{}{}
		}
	}
	sortedAgentIDs := make([]string, 0, len(unique))
	for agentID := range unique {
		sortedAgentIDs = append(sortedAgentIDs, agentID)
	}
	sort.Strings(sortedAgentIDs)

	background := ctx.Background()
	instance := ctx.GetApp()
	for _, agentID := range sortedAgentIDs {
		sendCtx, cancel := context.WithTimeout(background, 5*time.Second)
		callCtx := app.NewContext(sendCtx, instance)
		go func() {
			defer cancel()
			response := &pb.CommonResponse{}
			err := rpc.CallAgentTyped(callCtx, agentID, pb.Event_EVENT_WORKER_CHANGED,
				&pb.WorkerChanged{WorkerId: workerID, Version: version}, response)
			if err != nil {
				logger.Logger(sendCtx).WithError(err).Warn("cannot notify worker change")
				return
			}
			if response.GetStatus().GetCode() != pb.RespCode_RESP_CODE_SUCCESS {
				logger.Logger(sendCtx).Warn("agent did not acknowledge worker change")
			}
		}()
	}
}

func agentIDsForWorker(worker *models.Worker) []string {
	agentIDs := make([]string, 0, len(worker.Agents))
	for _, agent := range worker.Agents {
		agentIDs = append(agentIDs, agent.AgentID)
	}
	return agentIDs
}
