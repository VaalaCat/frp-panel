package agent

import (
	"github.com/VaalaCat/frp-panel/biz/common"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
)

func StartTunnelDial(c *app.Context, req *pb.TunnelDialRequest) (*pb.CommonResponse, error) {
	config := c.GetApp().GetConfig()
	return common.StartTunnelDial(c, req, &pb.AgentBase{
		AgentId: config.Agent.ID,
		Secret:  config.Agent.Secret,
	})
}
