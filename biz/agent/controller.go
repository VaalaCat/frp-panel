package agent

import (
	"context"
	"sync/atomic"

	"github.com/google/uuid"

	"github.com/sourcegraph/conc"

	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/utils/logger"
)

type agentControllerImpl struct {
	appInstance      app.Application
	pending          chan struct{}
	agent            *pb.AgentInfo
	pendingReports   chan struct{}
	reportSequence   atomic.Uint64
	trafficProcessID string
}

func NewAgentController(appInstance app.Application) app.AgentController {
	return &agentControllerImpl{appInstance: appInstance, trafficProcessID: uuid.NewString(), pending: make(chan struct{}, 1), pendingReports: make(chan struct{}, 1)}
}

// RequestSync 合并触发，Run 启动前或正在同步时也可调用。
func (c *agentControllerImpl) RequestSync() {
	select {
	case c.pending <- struct{}{}:
	default:
	}
}

// Run 由 CLI 启动一次；整体状态只在这个循环中修改，各轮之间等待全部实例收尾。
func (c *agentControllerImpl) Run(ctx context.Context) {
	var workers conc.WaitGroup
	workers.Go(func() { c.runReports(ctx) })
	workers.Go(func() { c.runAgentMetrics(ctx, nil) })
	defer workers.Wait()
	for {
		select {
		case <-ctx.Done():
			return
		case <-c.pending:
		}
		if ctx.Err() != nil {
			return
		}
		if err := c.pullConfig(ctx); err != nil && ctx.Err() == nil {
			logger.Logger(ctx).WithError(err).Warn("cannot synchronize agent configuration")
		}
	}
}
