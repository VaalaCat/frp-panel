package server

import (
	"fmt"

	"github.com/VaalaCat/frp-panel/common"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
)

func DeleteFRPServer(ctx *app.Context, req *pb.DeleteFRPServerRequest) (*pb.DeleteFRPServerResponse, error) {
	if req.GetFrpServerId() == "" || req.GetExpectedVersion() < 1 {
		return nil, fmt.Errorf("invalid frp server deletion")
	}
	cache := ctx.GetApp().GetFRPServerRuntimeCache()
	if cache != nil {
		unlock := cache.LockResource(req.GetFrpServerId())
		defer unlock()
	}
	user := common.GetUserInfo(ctx)
	server, err := dao.NewQuery(ctx).GetFRPServer(user, req.GetFrpServerId())
	if err != nil {
		return nil, err
	}
	if server.Version != req.GetExpectedVersion() {
		return nil, dao.ErrFRPServerVersionConflict
	}
	oldAgentID := ""
	if server.AgentID != nil {
		oldAgentID = *server.AgentID
	}
	if err := dao.NewMutation(ctx).DeleteFRPServer(user, server.FRPServerID, req.GetExpectedVersion()); err != nil {
		return nil, err
	}
	if cache != nil {
		cache.Delete(oldAgentID, server.FRPServerID)
	}
	// Master 硬删除后通知原 Agent 重新拉取完整清单。
	notifyFRPServerChanged(ctx, oldAgentID, server.FRPServerID, req.GetExpectedVersion()+1)
	return &pb.DeleteFRPServerResponse{
		Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "ok"},
	}, nil
}
