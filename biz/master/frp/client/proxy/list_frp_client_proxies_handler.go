package proxy

import (
	"github.com/VaalaCat/frp-panel/common"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
)

func ListFRPClientProxies(ctx *app.Context, req *pb.ListFRPClientProxiesRequest) (*pb.ListFRPClientProxiesResponse, error) {
	var proxies []*models.FRPClientProxy
	var total int64
	var err error
	query := dao.NewQuery(ctx)
	if !req.GetServiceOnly() && req.GetFrpServerId() == "" && len(req.GetFrpServerIds()) == 0 && req.GetFrpClientId() != "" && len(req.GetAgentIds()) == 0 && req.GetProxyType() == "" && req.GetKeyword() == "" && req.WorkerId == nil && req.GetPage() == 0 && req.GetPageSize() == 0 {
		// 仅按 FRPClient ID 查询时返回全部代理，供配置构建等调用使用。
		proxies, err = query.ListFRPClientProxies(common.GetUserInfo(ctx), req.GetFrpClientId())
		total = int64(len(proxies))
	} else {
		proxies, total, err = query.SearchFRPClientProxies(common.GetUserInfo(ctx), dao.FRPClientProxyFilter{
			ServiceOnly: req.GetServiceOnly(), ClientID: req.GetFrpClientId(), ServerID: req.GetFrpServerId(), ServerIDs: req.GetFrpServerIds(), AgentIDs: req.GetAgentIds(), ProxyType: req.GetProxyType(), WorkerID: req.GetWorkerId(), Keyword: req.GetKeyword(), Page: int(req.GetPage()), PageSize: int(req.GetPageSize()), Sort: req.GetSort(),
		})
	}
	if err != nil {
		return nil, err
	}
	response := &pb.ListFRPClientProxiesResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "ok"}, Proxies: make([]*pb.FRPClientProxyInfo, 0, len(proxies)), Total: total}
	for _, proxy := range proxies {
		info, err := frpClientProxyInfo(proxy)
		if err != nil {
			return nil, err
		}
		response.Proxies = append(response.Proxies, info)
	}
	return response, nil
}
