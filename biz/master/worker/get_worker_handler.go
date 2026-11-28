package worker

import (
	"fmt"

	"github.com/VaalaCat/frp-panel/common"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
)

func GetWorkerV2(ctx *app.Context, req *pb.GetWorkerRequest) (*pb.GetWorkerResponse, error) {
	if req == nil || req.GetWorkerId() == "" {
		return nil, fmt.Errorf("invalid worker query")
	}
	worker, err := dao.NewQuery(ctx).GetWorkerForOwner(common.GetUserInfo(ctx), req.GetWorkerId())
	if err != nil {
		return nil, err
	}
	return &pb.GetWorkerResponse{
		Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "ok"},
		Worker: worker.ToPB(),
	}, nil
}
