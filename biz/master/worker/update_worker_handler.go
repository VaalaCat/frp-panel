package worker

import (
	"fmt"

	frpclient "github.com/VaalaCat/frp-panel/biz/master/frp/client"
	"github.com/VaalaCat/frp-panel/common"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/samber/lo"
	"google.golang.org/protobuf/proto"
)

func UpdateWorkerV2(ctx *app.Context, req *pb.UpdateWorkerRequest) (*pb.UpdateWorkerResponse, error) {
	if req == nil || req.GetWorker() == nil || req.GetWorker().GetWorkerId() == "" || req.GetExpectedVersion() < 1 {
		return nil, fmt.Errorf("invalid worker update")
	}
	cache := ctx.GetApp().GetWorkerRuntimeCache()
	if cache != nil {
		unlock := cache.LockResource(req.GetWorker().GetWorkerId())
		defer unlock()
	}
	userInfo := common.GetUserInfo(ctx)
	worker, err := dao.NewQuery(ctx).GetWorkerForOwner(userInfo, req.GetWorker().GetWorkerId())
	if err != nil {
		return nil, err
	}
	oldAgentIDs := agentIDsForWorker(worker)
	if req.GetWorker().GetName() != "" {
		worker.Name = req.GetWorker().GetName()
	}
	if req.GetWorker().GetCode() != "" {
		worker.Code = req.GetWorker().GetCode()
	}
	if req.GetWorker().GetConfigTemplate() != "" {
		worker.ConfigTemplate = req.GetWorker().GetConfigTemplate()
	}
	if req.GetWorker().GetSocket() != nil {
		worker.Socket = models.JSON[*pb.Socket]{Data: proto.Clone(req.GetWorker().GetSocket()).(*pb.Socket)}
	}
	worker.Agents = workerAgents(req.GetAgentIds())
	clients, err := dao.NewMutation(ctx).UpdateWorkerForAgents(userInfo, req.GetExpectedVersion(), worker)
	if err != nil {
		return nil, err
	}
	newAgentIDs := agentIDsForWorker(worker)
	removedAgentIDs, addedAgentIDs := lo.Difference(oldAgentIDs, newAgentIDs)
	if cache != nil && (len(removedAgentIDs) != 0 || len(addedAgentIDs) != 0) {
		for _, agentID := range lo.Uniq(append(oldAgentIDs, newAgentIDs...)) {
			cache.Delete(agentID, worker.ID)
		}
	}
	notifyWorkerChanged(ctx, append(oldAgentIDs, newAgentIDs...), worker.ID, worker.Version)
	for _, client := range clients {
		if client.AgentID != nil {
			frpclient.NotifyFRPClientChanged(ctx, *client.AgentID, client.FRPClientID, client.Version)
		}
	}

	return &pb.UpdateWorkerResponse{
		Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "ok"},
		Worker: worker.ToPB(),
	}, nil
}
