package agent

import (
	"github.com/VaalaCat/frp-panel/common"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
)

// DeleteAgent 移除节点身份，关闭控制会话并释放样本。
func DeleteAgent(ctx *app.Context, req *pb.DeleteAgentRequest) (*pb.DeleteAgentResponse, error) {
	// 1. 删除当前账户内无资源绑定的节点。
	if err := dao.NewMutation(ctx).DeleteAgent(common.GetUserInfo(ctx), req.GetAgentId(), req.GetExpectedVersion()); err != nil {
		return nil, err
	}
	// 2. 断开控制会话后释放该节点的指标窗口。
	if connections := ctx.GetApp().GetControlConnections(); connections != nil {
		if connector := connections.Get(req.GetAgentId()); connector != nil {
			connector.Terminate(nil)
			connections.RemoveIfCurrent(connector.AgentID, connector)
		}
	}
	if cache := ctx.GetApp().GetAgentMetricsCache(); cache != nil {
		cache.Delete(req.GetAgentId())
	}
	return &pb.DeleteAgentResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "ok"}}, nil
}
