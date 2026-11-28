package agent

import (
	"context"
	"fmt"
	"time"

	"github.com/VaalaCat/frp-panel/common"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/VaalaCat/frp-panel/services/rpc"
	"github.com/VaalaCat/frp-panel/utils/logger"
	"github.com/sourcegraph/conc"
)

func updateAgentState(ctx *app.Context, id string, expectedVersion int64, desired pb.AgentDesiredState) (*pb.AgentInfo, error) {
	if expectedVersion < 1 {
		return nil, fmt.Errorf("positive agent version required")
	}
	user := common.GetUserInfo(ctx)
	record, err := dao.NewQuery(ctx).GetAgent(user, id)
	if err != nil {
		return nil, err
	}
	record.DesiredState = desired
	if err := dao.NewMutation(ctx).UpdateAgentState(user, expectedVersion, record); err != nil {
		return nil, err
	}
	info := record.ToPB()
	// 保存整体期望后再触发设备同步，回复不代表设备已完成启停。
	notifyAgentChanged(ctx, info)
	return info, nil
}

func notifyAgentChanged(ctx *app.Context, info *pb.AgentInfo) {
	event := pb.Event_EVENT_START_AGENT
	if info.GetDesiredState() == pb.AgentDesiredState_AGENT_DESIRED_STATE_STOPPED {
		event = pb.Event_EVENT_STOP_AGENT
	}
	// 在 HTTP handler 返回前取得应用实例和独立上下文，避免后台访问被复用的 Gin 上下文。
	sendCtx, cancel := context.WithTimeout(ctx.Background(), 5*time.Second)
	callCtx := app.NewContext(sendCtx, ctx.GetApp())
	conc.NewWaitGroup().Go(func() {
		defer cancel()
		response := &pb.CommonResponse{}
		if err := rpc.CallAgentTyped(callCtx, info.GetAgentId(), event, info, response); err != nil {
			logger.Logger(sendCtx).WithError(err).Warn("cannot notify agent state change")
			return
		}
		if response.GetStatus() == nil || response.GetStatus().GetCode() != pb.RespCode_RESP_CODE_SUCCESS {
			logger.Logger(sendCtx).Warn("agent did not acknowledge state change")
		}
	})
}
