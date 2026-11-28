package proxy

import (
	"fmt"

	frpclient "github.com/VaalaCat/frp-panel/biz/master/frp/client"
	"github.com/VaalaCat/frp-panel/common"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/google/uuid"
)

func CreateWorkerIngress(ctx *app.Context, req *pb.CreateWorkerIngressV2Request) (*pb.CreateWorkerIngressV2Response, error) {
	if req.GetWorkerId() == "" || req.GetFrpClientId() == "" || req.GetExpectedVersion() < 1 {
		return nil, fmt.Errorf("invalid worker ingress creation")
	}
	proxy, err := decodeFRPClientProxy(uuid.NewString(), req.GetFrpClientId(), req.GetTypedConfigJson())
	if err != nil {
		return nil, err
	}
	client, err := dao.NewMutation(ctx).CreateWorkerIngress(common.GetUserInfo(ctx), req.GetWorkerId(), req.GetFrpClientId(), req.GetExpectedVersion(), proxy)
	if err != nil {
		return nil, err
	}
	info, err := proxy.ToPB()
	if err != nil {
		return nil, err
	}
	if client.AgentID != nil {
		frpclient.NotifyFRPClientChanged(ctx, *client.AgentID, client.FRPClientID, client.Version)
	}
	return &pb.CreateWorkerIngressV2Response{
		Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "ok"}, Proxy: info, Version: client.Version,
	}, nil
}
