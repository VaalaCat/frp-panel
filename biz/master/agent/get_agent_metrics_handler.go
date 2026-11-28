package agent

import (
	"github.com/VaalaCat/frp-panel/common"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
)

// GetAgentMetrics 返回当前账户指定节点的主机资源窗口。
func GetAgentMetrics(ctx *app.Context, req *pb.GetAgentRequest) (*pb.GetAgentMetricsResponse, error) {
	// 1. 先用租户和所有者约束校验节点归属。
	id := req.GetAgentId()
	if _, err := dao.NewQuery(ctx).GetAgent(common.GetUserInfo(ctx), id); err != nil {
		return nil, err
	}

	// 2. 读取单个节点的内存窗口，尚未上报时返回空列表。
	samples := []*pb.AgentMetricsSample{}
	if cache := ctx.GetApp().GetAgentMetricsCache(); cache != nil {
		samples = cache.Samples(id)
	}
	return &pb.GetAgentMetricsResponse{
		Status:  &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS, Message: "ok"},
		Samples: samples,
	}, nil
}
