package agent

import (
	"github.com/VaalaCat/frp-panel/biz/common"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
)

func StartPTYConnect(ctx *app.Context, req *pb.StartPTYConnectRequest) (*pb.CommonResponse, error) {
	cfg := ctx.GetApp().GetConfig()
	return common.StartPTYConnect(ctx, req, &pb.PTYClientMessage{Base: &pb.AgentBase{AgentId: cfg.Agent.ID, Secret: cfg.Agent.Secret}})
}
