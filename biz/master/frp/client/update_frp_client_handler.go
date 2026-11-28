package client

import (
	"fmt"
	"strings"

	"github.com/VaalaCat/frp-panel/common"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/samber/lo"
)

func UpdateFRPClient(ctx *app.Context, req *pb.UpdateFRPClientRequest) (*pb.UpdateFRPClientResponse, error) {
	if req.GetExpectedVersion() < 1 || (req.Name == nil && req.RawConfig == nil && req.ConfigFormat == nil && req.DesiredState == nil && req.AgentId == nil && req.FrpServerId == nil && req.ServerConnectUrl == nil) {
		return nil, fmt.Errorf("invalid frp client update")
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
	if req.Name != nil {
		client.Name = strings.TrimSpace(req.GetName())
	}
	if req.RawConfig != nil {
		client.RawConfig = req.GetRawConfig()
	}
	if req.ConfigFormat != nil {
		client.ConfigFormat = req.GetConfigFormat()
	}
	if req.DesiredState != nil {
		client.DesiredState = req.GetDesiredState()
	}
	if req.AgentId != nil {
		client.AgentID = nil
		if req.GetAgentId() != "" {
			client.AgentID = lo.ToPtr(req.GetAgentId())
		}
	}
	if req.FrpServerId != nil || req.ServerConnectUrl != nil {
		serverID := ""
		if client.FRPServerID != nil {
			serverID = *client.FRPServerID
		}
		if req.FrpServerId != nil {
			serverID = req.GetFrpServerId()
		}
		if req.ServerConnectUrl != nil && serverID == "" {
			return nil, fmt.Errorf("server connection address requires a selected frp server")
		}
		if err := selectFRPClientServer(ctx, client, serverID, req.GetServerConnectUrl()); err != nil {
			return nil, err
		}
	}
	if err := dao.NewMutation(ctx).UpdateFRPClient(user, req.GetExpectedVersion(), client); err != nil {
		return nil, err
	}
	newAgentID := ""
	if client.AgentID != nil {
		newAgentID = *client.AgentID
	}
	if oldAgentID != newAgentID {
		if cache != nil {
			cache.Delete(oldAgentID, client.FRPClientID)
			cache.Delete(newAgentID, client.FRPClientID)
		}
	}
	// 重新分配时同时通知新旧 Agent 拉取各自完整清单。
	NotifyFRPClientChanged(ctx, newAgentID, client.FRPClientID, client.Version)
	if oldAgentID != newAgentID {
		NotifyFRPClientChanged(ctx, oldAgentID, client.FRPClientID, client.Version)
	}
	return &pb.UpdateFRPClientResponse{
		Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "ok"},
		Client: client.ToPB(),
	}, nil
}
