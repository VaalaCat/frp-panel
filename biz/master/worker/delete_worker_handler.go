package worker

import (
	"fmt"

	frpclient "github.com/VaalaCat/frp-panel/biz/master/frp/client"
	"github.com/VaalaCat/frp-panel/common"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
)

func DeleteWorkerV2(ctx *app.Context, req *pb.RemoveWorkerRequest) (*pb.RemoveWorkerResponse, error) {
	if req == nil || req.GetWorkerId() == "" || req.GetExpectedVersion() < 1 {
		return nil, fmt.Errorf("invalid worker deletion")
	}
	cache := ctx.GetApp().GetWorkerRuntimeCache()
	if cache != nil {
		unlock := cache.LockResource(req.GetWorkerId())
		defer unlock()
	}
	userInfo := common.GetUserInfo(ctx)
	worker, err := dao.NewQuery(ctx).GetWorkerForOwner(userInfo, req.GetWorkerId())
	if err != nil {
		return nil, err
	}
	clients, err := dao.NewMutation(ctx).DeleteWorkerForAgents(userInfo, req.GetWorkerId(), req.GetExpectedVersion())
	if err != nil {
		return nil, err
	}
	agentIDs := agentIDsForWorker(worker)
	if cache != nil {
		for _, agentID := range agentIDs {
			cache.Delete(agentID, worker.ID)
		}
	}
	notifyWorkerChanged(ctx, agentIDs, worker.ID, req.GetExpectedVersion()+1)
	for _, client := range clients {
		if client.AgentID != nil {
			frpclient.NotifyFRPClientChanged(ctx, *client.AgentID, client.FRPClientID, client.Version)
		}
	}

	return &pb.RemoveWorkerResponse{
		Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "ok"},
	}, nil
}
