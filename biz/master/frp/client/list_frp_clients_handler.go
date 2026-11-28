package client

import (
	"github.com/VaalaCat/frp-panel/common"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
)

func ListFRPClients(ctx *app.Context, req *pb.ListFRPClientsRequest) (*pb.ListFRPClientsResponse, error) {
	clients, total, err := dao.NewQuery(ctx).ListFRPClients(common.GetUserInfo(ctx), int(req.GetPage()), int(req.GetPageSize()), req.GetKeyword(), req.GetAgentIds(), req.GetFrpServerIds(), req.GetSort())
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(clients))
	for _, record := range clients {
		ids = append(ids, record.FRPClientID)
	}
	counts, err := dao.NewQuery(ctx).CountFRPServicesByClient(common.GetUserInfo(ctx), ids)
	if err != nil {
		return nil, err
	}
	response := &pb.ListFRPClientsResponse{
		Status:        &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "ok"},
		Total:         total,
		ServiceCounts: counts,
		Clients:       make([]*pb.FRPClientInfo, 0, len(clients)),
	}
	for _, client := range clients {
		response.Clients = append(response.Clients, client.ToPB())
	}
	return response, nil
}
