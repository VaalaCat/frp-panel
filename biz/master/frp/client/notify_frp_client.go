package client

import (
	"context"
	"time"

	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/rpc"
	"github.com/VaalaCat/frp-panel/utils/logger"
)

// NotifyFRPClientChanged 在数据提交后尽力通知一次，重试由 Agent 同步负责。
func NotifyFRPClientChanged(ctx *app.Context, agentID, frpClientID string, version int64) {
	if agentID == "" {
		return
	}
	change := &pb.FRPClientChanged{FrpClientId: frpClientID, Version: version}
	// Gin context 会被复用，返回 HTTP handler 前先取得后台上下文和 Application。
	sendCtx, cancel := context.WithTimeout(ctx.Background(), 5*time.Second)
	callCtx := app.NewContext(sendCtx, ctx.GetApp())
	go func() {
		defer cancel()
		response := &pb.CommonResponse{}
		err := rpc.CallAgentTyped(callCtx, agentID, pb.Event_EVENT_FRPCLIENT_CHANGED, change, response)
		if err != nil {
			logger.Logger(sendCtx).WithError(err).Warn("cannot notify frp client change")
			return
		}
		if response.GetStatus().GetCode() != pb.RespCode_RESP_CODE_SUCCESS {
			logger.Logger(sendCtx).Warn("agent did not acknowledge frp client change")
		}
	}()
}
