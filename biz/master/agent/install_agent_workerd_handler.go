package agent

import (
	"context"
	"time"

	"github.com/VaalaCat/frp-panel/common"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/VaalaCat/frp-panel/services/rpc"
)

func InstallAgentWorkerd(ctx *app.Context, req *pb.InstallAgentWorkerdRequest) (*pb.CommonResponse, error) {
	if _, err := dao.NewQuery(ctx).GetAgent(common.GetUserInfo(ctx), req.GetAgentId()); err != nil {
		return nil, err
	}
	callCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	response := &pb.CommonResponse{}
	if err := rpc.CallAgentTyped(app.NewContext(callCtx, ctx.GetApp()), req.GetAgentId(), pb.Event_EVENT_INSTALL_WORKERD, req, response); err != nil {
		return nil, err
	}
	return response, nil
}
