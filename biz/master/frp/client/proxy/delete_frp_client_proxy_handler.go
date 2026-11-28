package proxy

import (
	"errors"
	frpclient "github.com/VaalaCat/frp-panel/biz/master/frp/client"
	"github.com/VaalaCat/frp-panel/common"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	"gorm.io/gorm"
)

func DeleteFRPClientProxy(ctx *app.Context, req *pb.DeleteFRPClientProxyRequest) (*pb.DeleteFRPClientProxyResponse, error) {
	user := common.GetUserInfo(ctx)
	_, _, serviceErr := dao.NewQuery(ctx).GetFRPService(user, req.GetFrpClientProxyId())
	if serviceErr == nil {
		result, err := dao.NewMutation(ctx).DeleteFRPService(user, req.GetFrpClientId(), req.GetFrpClientProxyId(), req.GetExpectedVersion())
		if err != nil {
			return nil, err
		}
		notifyFRPServiceChanges(ctx, result.Changes)
		reclaimed := false
		for _, change := range result.Changes {
			if change.ClientID == result.Client.FRPClientID && change.Deleted {
				reclaimed = true
			}
		}
		return &pb.DeleteFRPClientProxyResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "ok"}, Version: result.Client.Version, ClientReclaimed: reclaimed}, nil
	}
	if !errors.Is(serviceErr, gorm.ErrRecordNotFound) {
		return nil, serviceErr
	}
	client, err := dao.NewMutation(ctx).DeleteFRPClientProxy(common.GetUserInfo(ctx), req.GetFrpClientId(), req.GetFrpClientProxyId(), req.GetExpectedVersion())
	if err != nil {
		return nil, err
	}
	if client.AgentID != nil {
		frpclient.NotifyFRPClientChanged(ctx, *client.AgentID, client.FRPClientID, client.Version)
	}
	return &pb.DeleteFRPClientProxyResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "ok"}, Version: client.Version}, nil
}
