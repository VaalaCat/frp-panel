package worker

import (
	"fmt"

	"github.com/VaalaCat/frp-panel/common"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/VaalaCat/frp-panel/services/workerd"
	"google.golang.org/protobuf/proto"
)

func CreateWorkerV2(ctx *app.Context, req *pb.CreateWorkerRequest) (*pb.CreateWorkerResponse, error) {
	if req == nil || req.GetWorker() == nil || len(req.GetAgentIds()) == 0 {
		return nil, fmt.Errorf("invalid worker creation")
	}
	userInfo := common.GetUserInfo(ctx)
	workerConfig := proto.Clone(req.GetWorker()).(*pb.Worker)
	workerd.FillWorkerValue(workerConfig, uint(userInfo.GetUserID()))
	worker := (&models.Worker{}).FromPB(workerConfig)
	worker.Agents = workerAgents(req.GetAgentIds())
	if err := dao.NewMutation(ctx).CreateWorkerForAgents(userInfo, worker); err != nil {
		return nil, err
	}
	notifyWorkerChanged(ctx, agentIDsForWorker(worker), worker.ID, worker.Version)
	return &pb.CreateWorkerResponse{
		Status:   &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "ok"},
		WorkerId: &worker.ID,
		Worker:   worker.ToPB(),
	}, nil
}

func workerAgents(agentIDs []string) []models.Agent {
	agents := make([]models.Agent, 0, len(agentIDs))
	for _, agentID := range agentIDs {
		agents = append(agents, models.Agent{AgentID: agentID})
	}
	return agents
}
