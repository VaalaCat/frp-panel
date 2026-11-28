package server

import (
	"github.com/VaalaCat/frp-panel/common"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
)

func ListFRPServers(ctx *app.Context, req *pb.ListFRPServersRequest) (*pb.ListFRPServersResponse, error) {
	servers, total, err := dao.NewQuery(ctx).ListFRPServers(common.GetUserInfo(ctx), int(req.GetPage()), int(req.GetPageSize()), req.GetKeyword(), req.GetAgentIds(), req.External, req.GetSort())
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(servers))
	for _, record := range servers {
		ids = append(ids, record.FRPServerID)
	}
	counts, err := dao.NewQuery(ctx).CountFRPServicesByServer(common.GetUserInfo(ctx), ids)
	if err != nil {
		return nil, err
	}
	response := &pb.ListFRPServersResponse{
		Status:        &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "ok"},
		Total:         total,
		ServiceCounts: counts,
		Servers:       make([]*pb.FRPServerInfo, 0, len(servers)),
	}
	for _, server := range servers {
		response.Servers = append(response.Servers, server.ToPB())
	}
	return response, nil
}
