package agent

import (
	"context"
	"time"

	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/utils/logger"
)

// runAgentMetrics 在独立周期上串行采集并上报主机指标。
func (c *agentControllerImpl) runAgentMetrics(ctx context.Context, ticks <-chan time.Time) {
	// 1. 初始化采样器和生产周期，测试可传入时钟。
	sampler := newHostMetricsSampler(ctx)
	if ticks == nil {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		ticks = ticker.C
	}

	// 2. 每轮在采样前固定会话，保证样本属于采集时的连接。
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticks:
		}
		if ctx.Err() != nil {
			return
		}
		var sessionID string
		if handler := c.appInstance.GetAgentRPCHandler(); handler != nil {
			sessionID = handler.GetSessionID()
		}
		metrics := sampler.Sample(ctx)
		if sessionID == "" || ctx.Err() != nil {
			continue
		}

		// 3. 在独立超时内发送一次，失败后等待下个采样周期。
		cfg := c.appInstance.GetConfig()
		req := &pb.ReportAgentMetricsRequest{
			Base:      &pb.AgentBase{AgentId: cfg.Agent.ID, Secret: cfg.Agent.Secret},
			SessionId: sessionID,
			Sequence:  c.reportSequence.Add(1),
			Metrics:   metrics,
		}
		rpcCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		response, err := c.appInstance.GetMasterCli().Call().ReportAgentMetrics(rpcCtx, req)
		cancel()
		if ctx.Err() == nil && (err != nil || response.GetStatus().GetCode() != pb.RespCode_RESP_CODE_SUCCESS) {
			logger.Logger(ctx).WithError(err).Warn("cannot report agent metrics")
		}
	}
}
