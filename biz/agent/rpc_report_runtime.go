package agent

import (
	"context"
	"fmt"
	"time"

	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/utils/logger"
	"github.com/sourcegraph/conc/pool"
)

// RequestReport 合并报告触发；失败后由下一次触发重新采样。
func (c *agentControllerImpl) RequestReport() {
	select {
	case c.pendingReports <- struct{}{}:
	default:
	}
}

func (c *agentControllerImpl) runReports(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-c.pendingReports:
		}
		if ctx.Err() != nil {
			return
		}
		if err := c.reportRuntime(ctx); err != nil && ctx.Err() == nil {
			logger.Logger(ctx).WithError(err).Warn("cannot report runtime")
		}
	}
}

func (c *agentControllerImpl) reportRuntime(root context.Context) error {
	handler := c.appInstance.GetAgentRPCHandler()
	if handler == nil {
		return nil
	}
	// 采样前固定会话，避免把旧连接期间取得的观察归到新会话。
	sessionID := handler.GetSessionID()
	if sessionID == "" {
		return nil
	}
	cfg := c.appInstance.GetConfig()
	base := &pb.AgentBase{AgentId: cfg.Agent.ID, Secret: cfg.Agent.Secret}
	clientManager := c.appInstance.GetFRPClientManager()
	serverManager := c.appInstance.GetFRPServerManager()
	workers := pool.New().WithErrors()
	for _, id := range clientManager.List() {
		workers.Go(func() error {
			if root.Err() != nil {
				return root.Err()
			}
			runtime, ok := clientManager.TryGetRuntime(id)
			if !ok {
				return nil
			}
			sequence := c.reportSequence.Add(1)
			ctx, cancel := context.WithTimeout(root, 5*time.Second)
			defer cancel()
			resp, err := c.appInstance.GetMasterCli().Call().ReportFRPClientRuntime(ctx, &pb.ReportFRPClientRuntimeRequest{
				Base: base, SessionId: sessionID, Sequence: sequence, Runtime: runtime,
			})
			if err != nil {
				return fmt.Errorf("report frp client %s: %w", id, err)
			}
			if resp.GetStatus() == nil || resp.GetStatus().GetCode() != pb.RespCode_RESP_CODE_SUCCESS {
				return fmt.Errorf("frp client %s runtime report rejected", id)
			}
			return nil
		})
	}
	for _, id := range serverManager.List() {
		workers.Go(func() error {
			if root.Err() != nil {
				return root.Err()
			}
			runtime, ok := serverManager.TryGetRuntime(id)
			if !ok {
				return nil
			}
			sequence := c.reportSequence.Add(1)
			ctx, cancel := context.WithTimeout(root, 5*time.Second)
			defer cancel()
			resp, err := c.appInstance.GetMasterCli().Call().ReportFRPServerRuntime(ctx, &pb.ReportFRPServerRuntimeRequest{
				Base: base, SessionId: sessionID, Sequence: sequence, Runtime: runtime,
			})
			if err != nil {
				return fmt.Errorf("report frp server %s: %w", id, err)
			}
			if resp.GetStatus() == nil || resp.GetStatus().GetCode() != pb.RespCode_RESP_CODE_SUCCESS {
				return fmt.Errorf("frp server %s runtime report rejected", id)
			}
			return c.reportFRPTraffic(root, base, sessionID, id)
		})
	}
	workerManager := c.appInstance.GetWorkersManager()
	for _, id := range workerManager.ListWorkers() {
		workers.Go(func() error {
			if root.Err() != nil {
				return root.Err()
			}
			runtimeInfo, ok := workerManager.GetWorkerRuntime(app.NewContext(root, c.appInstance), id)
			if !ok {
				return nil
			}
			sequence := c.reportSequence.Add(1)
			ctx, cancel := context.WithTimeout(root, 5*time.Second)
			defer cancel()
			resp, err := c.appInstance.GetMasterCli().Call().ReportWorkerRuntime(ctx, &pb.ReportWorkerRuntimeRequest{
				Base: base, SessionId: sessionID, Sequence: sequence, Runtime: runtimeInfo,
			})
			if err != nil {
				return fmt.Errorf("report worker %s: %w", id, err)
			}
			if resp.GetStatus() == nil || resp.GetStatus().GetCode() != pb.RespCode_RESP_CODE_SUCCESS {
				return fmt.Errorf("worker %s runtime report rejected", id)
			}
			return nil
		})
	}
	return workers.Wait()
}
