package worker

import (
	"fmt"

	"github.com/VaalaCat/frp-panel/common"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
)

func ListWorkersV2(ctx *app.Context, req *pb.ListWorkersRequest) (*pb.ListWorkersResponse, error) {
	if req == nil {
		return nil, fmt.Errorf("invalid worker list request")
	}
	page := int(req.GetPage())
	if page == 0 {
		page = 1
	}
	pageSize := int(req.GetPageSize())
	if pageSize == 0 {
		pageSize = 20
	}
	workers, total, err := dao.NewQuery(ctx).ListWorkersForOwner(common.GetUserInfo(ctx), page, pageSize, req.GetKeyword(), req.GetSort())
	if err != nil {
		return nil, err
	}
	totalWorkers := int32(total)
	response := &pb.ListWorkersResponse{
		Status:  &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "ok"},
		Total:   &totalWorkers,
		Workers: make([]*pb.Worker, 0, len(workers)),
	}
	for _, worker := range workers {
		item := worker.ToPB()
		item.Code = nil
		item.ConfigTemplate = nil
		response.Workers = append(response.Workers, item)
	}
	return response, nil
}
