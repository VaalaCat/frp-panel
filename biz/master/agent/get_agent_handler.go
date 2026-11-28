package agent

import (
	"github.com/VaalaCat/frp-panel/common"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
)

// GetAgent 读取有权访问的节点并附上当前位置和连接。
func GetAgent(ctx *app.Context, req *pb.GetAgentRequest) (*pb.GetAgentResponse, error) {
	// 1. 读取当前账户拥有的节点。
	user := common.GetUserInfo(ctx)
	agent, err := dao.NewQuery(ctx).GetAgent(user, req.GetAgentId())
	if err != nil {
		return nil, err
	}
	// 2. 填充位置和控制连接。
	info := agent.ToPB()
	FillAgentLocations(ctx, user, []*pb.AgentInfo{info})
	if sessions := ctx.GetApp().GetControlConnections(); sessions != nil {
		info.Connection = sessions.AgentConnection(agent.AgentID)
	}
	return &pb.GetAgentResponse{
		Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "ok"},
		Agent:  info,
		Secret: agent.Secret,
	}, nil
}
