package agent

import (
	"github.com/VaalaCat/frp-panel/common"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
)

// ListAgents 分页读取可见节点并附上位置和运行快照。
func ListAgents(ctx *app.Context, req *pb.ListAgentsRequest) (*pb.ListAgentsResponse, error) {
	// 1. 使用已有查询处理分页和当前账户的可见范围。
	user := common.GetUserInfo(ctx)
	agents, total, err := dao.NewQuery(ctx).ListAgents(user, int(req.GetPage()), int(req.GetPageSize()), req.GetKeyword(), req.GetIncludeHidden(), req.GetSort())
	if err != nil {
		return nil, err
	}
	resp := &pb.ListAgentsResponse{
		Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "ok"},
		Total:  total,
		Agents: make([]*pb.AgentInfo, 0, len(agents)),
	}
	// 2. 只给当前页节点补充内存快照。
	sessions := ctx.GetApp().GetControlConnections()
	cache := ctx.GetApp().GetAgentMetricsCache()
	for _, agent := range agents {
		info := agent.ToPB()
		if sessions != nil {
			info.Connection = sessions.AgentConnection(agent.AgentID)
		}
		if cache != nil {
			info.LatestMetrics = cache.Latest(agent.AgentID)
		}
		resp.Agents = append(resp.Agents, info)
	}
	// 3. 为当前页节点批量填充位置。
	FillAgentLocations(ctx, user, resp.Agents)
	return resp, nil
}
