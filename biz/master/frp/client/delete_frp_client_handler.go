package client

import (
	"fmt"

	"github.com/VaalaCat/frp-panel/common"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
)

func DeleteFRPClient(ctx *app.Context, req *pb.DeleteFRPClientRequest) (*pb.DeleteFRPClientResponse, error) {
	if req.GetFrpClientId() == "" || req.GetExpectedVersion() < 1 {
		return nil, fmt.Errorf("invalid frp client deletion")
	}
	cache := ctx.GetApp().GetFRPClientRuntimeCache()
	if cache != nil {
		unlock := cache.LockResource(req.GetFrpClientId())
		defer unlock()
	}
	user := common.GetUserInfo(ctx)
	client, err := dao.NewQuery(ctx).GetFRPClient(user, req.GetFrpClientId())
	if err != nil {
		return nil, err
	}
	if client.Version != req.GetExpectedVersion() {
		return nil, dao.ErrFRPClientVersionConflict
	}
	oldAgentID := ""
	if client.AgentID != nil {
		oldAgentID = *client.AgentID
	}
	if err := dao.NewMutation(ctx).DeleteFRPClient(user, client.FRPClientID, req.GetExpectedVersion()); err != nil {
		return nil, err
	}
	if cache != nil {
		cache.Delete(oldAgentID, client.FRPClientID)
	}
	// Master 硬删除后通知原 Agent 重新拉取完整清单。
	NotifyFRPClientChanged(ctx, oldAgentID, client.FRPClientID, req.GetExpectedVersion()+1)
	return &pb.DeleteFRPClientResponse{
		Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "ok"},
	}, nil
}
