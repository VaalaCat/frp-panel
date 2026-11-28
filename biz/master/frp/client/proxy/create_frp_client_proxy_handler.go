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

func CreateFRPClientProxy(ctx *app.Context, req *pb.CreateFRPClientProxyRequest) (*pb.CreateFRPClientProxyResponse, error) {
	if req.WorkerId != nil && req.GetWorkerId() == "" {
		return nil, fmt.Errorf("worker id cannot be empty")
	}
	source, err := proxyRequestSource(req.GetRawConfig(), req.GetTypedConfigJson(), req.GetConfigFormat())
	if err != nil {
		return nil, err
	}
	if req.GetFrpClientId() == "" {
		result, err := dao.NewMutation(ctx).CreateFRPService(common.GetUserInfo(ctx), dao.FRPServicePlacement{
			AgentID: req.GetAgentId(), FRPServerID: req.GetFrpServerId(), ConnectURL: req.ServerConnectUrl,
			WorkerID: req.GetWorkerId(),
		}, source, req.GetPublicUrl())
		if err != nil {
			return nil, err
		}
		info, err := frpClientProxyInfo(result.Proxy)
		if err != nil {
			return nil, err
		}
		notifyFRPServiceChanges(ctx, result.Changes)
		return &pb.CreateFRPClientProxyResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "ok"}, Proxy: info, Version: result.Client.Version}, nil
	}
	if req.WorkerId != nil {
		return nil, fmt.Errorf("worker service requires node and gateway placement")
	}
	if req.GetAgentId() != "" || req.GetFrpServerId() != "" || req.ServerConnectUrl != nil {
		return nil, fmt.Errorf("explicit client cannot include service placement")
	}
	proxy, err := decodeFRPClientProxySource(uuid.NewString(), req.GetFrpClientId(), source)
	if err != nil {
		return nil, err
	}
	proxy.PublicURL = req.GetPublicUrl()
	client, err := dao.NewMutation(ctx).CreateFRPClientProxy(common.GetUserInfo(ctx), req.GetFrpClientId(), req.GetExpectedVersion(), proxy)
	if err != nil {
		return nil, err
	}
	info, err := frpClientProxyInfo(proxy)
	if err != nil {
		return nil, err
	}
	if client.AgentID != nil {
		frpclient.NotifyFRPClientChanged(ctx, *client.AgentID, client.FRPClientID, client.Version)
	}
	return &pb.CreateFRPClientProxyResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "ok"}, Proxy: info, Version: client.Version}, nil
}
