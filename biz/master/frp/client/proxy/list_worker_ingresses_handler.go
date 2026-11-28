package proxy

import (
	"github.com/VaalaCat/frp-panel/common"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
)

func ListWorkerIngresses(ctx *app.Context, req *pb.ListWorkerIngressesRequest) (*pb.ListWorkerIngressesResponse, error) {
	proxies, err := dao.NewQuery(ctx).ListWorkerIngresses(common.GetUserInfo(ctx), req.GetWorkerId())
	if err != nil {
		return nil, err
	}
	response := &pb.ListWorkerIngressesResponse{
		Status:  &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "ok"},
		Proxies: make([]*pb.FRPClientProxyInfo, 0, len(proxies)),
	}
	for _, proxy := range proxies {
		// 和服务列表、详情一样带原文的结构化投影，控制台才能读出访问地址。
		info, err := frpClientProxyInfo(proxy)
		if err != nil {
			return nil, err
		}
		response.Proxies = append(response.Proxies, info)
	}
	return response, nil
}
