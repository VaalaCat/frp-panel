package worker

import (
	"github.com/VaalaCat/frp-panel/biz/master/agent"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func ListWorkerVersions(ctx *app.Context, req *pb.ListWorkerVersionsRequest) (*pb.ListWorkerVersionsResponse, error) {
	owner, err := agent.ValidateAgentRequest(ctx, req.GetBase())
	if err != nil {
		return nil, err
	}
	workers, err := dao.NewQuery(ctx).ListWorkerVersions(owner)
	if err != nil {
		if ctx.Err() != nil {
			return nil, status.FromContextError(ctx.Err()).Err()
		}
		return nil, status.Error(codes.Internal, "cannot list worker versions")
	}
	response := &pb.ListWorkerVersionsResponse{
		Status:  &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "ok"},
		Workers: make([]*pb.WorkerVersion, 0, len(workers)),
	}
	for _, worker := range workers {
		response.Workers = append(response.Workers, &pb.WorkerVersion{WorkerId: worker.ID, Version: worker.Version})
	}
	return response, nil
}
