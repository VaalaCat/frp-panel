package proxy

import (
	"github.com/VaalaCat/frp-panel/common"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
)

func GetFRPClientProxy(ctx *app.Context, req *pb.GetFRPClientProxyRequest) (*pb.GetFRPClientProxyResponse, error) {
	query, user := dao.NewQuery(ctx), common.GetUserInfo(ctx)
	var proxy *models.FRPClientProxy
	var client *models.FRPClient
	var err error
	if req.GetFrpClientId() == "" {
		proxy, client, err = query.GetFRPService(user, req.GetFrpClientProxyId())
	} else {
		proxy, client, err = query.GetFRPClientProxySnapshot(user, req.GetFrpClientId(), req.GetFrpClientProxyId())
	}
	if err != nil {
		return nil, err
	}
	info, err := frpClientProxyInfo(proxy)
	if err != nil {
		return nil, err
	}
	return &pb.GetFRPClientProxyResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "ok"}, Proxy: info, Client: client.ToPB(), Version: client.Version}, nil
}
