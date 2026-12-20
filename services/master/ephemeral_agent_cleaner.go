package master

import (
	"errors"
	"time"

	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/VaalaCat/frp-panel/utils/logger"
)

const (
	ephemeralAgentCleanupInterval = 10 * time.Minute
	ephemeralAgentOfflineLimit    = time.Hour
)

// RunEphemeralAgentCleaner 定期清理过期临时节点，直到 Master 停止。
func RunEphemeralAgentCleaner(ctx *app.Context) {
	// 1. 每次计时到点执行一轮清理。
	ticker := time.NewTicker(ephemeralAgentCleanupInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			if err := cleanEphemeralAgents(ctx, now); err != nil {
				logger.Logger(ctx).WithError(err).Warn("cannot list expired ephemeral agents")
			}
		}
	}
}

// cleanEphemeralAgents 查找过期临时节点并逐个清理。
func cleanEphemeralAgents(ctx *app.Context, now time.Time) error {
	// 1. 查询离线超过一小时的临时节点。
	agents, err := dao.NewQuery(ctx).ListExpiredEphemeralAgents(now.Add(-ephemeralAgentOfflineLimit))
	if err != nil {
		return err
	}
	connections := ctx.GetApp().GetControlConnections()
	metrics := ctx.GetApp().GetAgentMetricsCache()
	mutation := dao.NewMutation(ctx)
	for _, agent := range agents {
		// 2. 跳过在线节点，按归属和版本删除未绑定资源的节点。
		if connections.AgentConnection(agent.AgentID).GetOnline() {
			continue
		}
		owner := &models.UserEntity{
			UserID:   agent.OwnerUserID,
			TenantID: agent.TenantID,
		}
		if err := mutation.DeleteAgent(owner, agent.AgentID, agent.Version); err != nil {
			log := logger.Logger(ctx).WithField("agent_id", agent.AgentID).WithError(err)
			if errors.Is(err, dao.ErrAgentHasBindings) {
				log.Debug("skip expired ephemeral agent")
			} else {
				log.Warn("cannot delete expired ephemeral agent")
			}
			continue
		}

		// 3. 释放已删除节点的指标窗口。
		metrics.Delete(agent.AgentID)
	}
	return nil
}
