package agent

import (
	"context"
	"errors"
	"fmt"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/samber/lo"
	"github.com/sourcegraph/conc/pool"
)

func (c *agentControllerImpl) pullConfig(root context.Context) error {
	cfg := c.appInstance.GetConfig()
	base := &pb.AgentBase{AgentId: cfg.Agent.ID, Secret: cfg.Agent.Secret}
	clientList, serverList, workerList, err := c.pullVersionLists(root, base)
	if err != nil {
		return err
	}
	if root.Err() != nil {
		return root.Err()
	}
	info, clientIDs, err := validateFRPClientVersionList(clientList, base.AgentId)
	if err != nil {
		return err
	}
	serverIDs, err := validateFRPServerVersionList(serverList)
	if err != nil {
		return err
	}
	workerIDs, err := validateWorkerVersionList(workerList)
	if err != nil {
		return err
	}
	if info.GetVersion() < c.agent.GetVersion() {
		return nil
	}
	if info.GetVersion() == c.agent.GetVersion() && info.GetDesiredState() != c.agent.GetDesiredState() {
		return fmt.Errorf("agent state changed without a new version")
	}
	clientManager := c.appInstance.GetFRPClientManager()
	serverManager := c.appInstance.GetFRPServerManager()
	workerManager := c.appInstance.GetWorkersManager()
	clientIDsToDelete, _ := lo.Difference(clientManager.List(), clientIDs)
	for _, id := range clientIDsToDelete {
		clientManager.Delete(id)
	}
	serverIDsToDelete, _ := lo.Difference(serverManager.List(), serverIDs)
	for _, id := range serverIDsToDelete {
		serverManager.Delete(id)
	}
	workerIDsToDelete, _ := lo.Difference(workerManager.ListWorkers(), workerIDs)
	workerCtx := app.NewContext(root, c.appInstance)
	for _, id := range workerIDsToDelete {
		if err := workerManager.DeleteWorker(workerCtx, id); err != nil {
			return err
		}
	}
	c.agent = info
	if info.GetDesiredState() == pb.AgentDesiredState_AGENT_DESIRED_STATE_STOPPED {
		// 整体暂停前仍按完整清单删除已解绑或已删除的本地实例。
		clientManager.StopAll()
		serverManager.StopAll()
		workerManager.StopAllWorkers(workerCtx)
		c.RequestReport()
		var stopErrors []error
		for name, err := range c.appInstance.GetWireGuardManager().StopAllServices() {
			stopErrors = append(stopErrors, fmt.Errorf("stop wireguard %s: %w", name, err))
		}
		return errors.Join(stopErrors...)
	}
	applyTasks := pool.New().WithErrors()
	applyTasks.Go(func() error { return PullWireGuards(app.NewContext(root, c.appInstance), base.AgentId, base.Secret) })
	for _, client := range clientList.GetClients() {
		applyTasks.Go(func() error { return c.pullFRPClient(root, base, client) })
	}
	for _, server := range serverList.GetServers() {
		applyTasks.Go(func() error { return c.pullFRPServer(root, base, server) })
	}
	for _, worker := range workerList.GetWorkers() {
		applyTasks.Go(func() error { return c.pullWorker(root, base, worker) })
	}
	return applyTasks.Wait()
}

func (c *agentControllerImpl) pullVersionLists(root context.Context, base *pb.AgentBase) (*pb.ListFRPClientVersionsResponse, *pb.ListFRPServerVersionsResponse, *pb.ListWorkerVersionsResponse, error) {
	var clientList *pb.ListFRPClientVersionsResponse
	var serverList *pb.ListFRPServerVersionsResponse
	var workerList *pb.ListWorkerVersionsResponse
	master := c.appInstance.GetMasterCli().Call()
	listRequests := pool.New().WithErrors()
	listRequests.Go(func() error {
		requestCtx, cancel := context.WithTimeout(root, defs.PullConfigDuration)
		defer cancel()
		var err error
		clientList, err = master.ListFRPClientVersions(requestCtx, &pb.ListFRPClientVersionsRequest{Base: base})
		return err
	})
	listRequests.Go(func() error {
		requestCtx, cancel := context.WithTimeout(root, defs.PullConfigDuration)
		defer cancel()
		var err error
		serverList, err = master.ListFRPServerVersions(requestCtx, &pb.ListFRPServerVersionsRequest{Base: base})
		return err
	})
	listRequests.Go(func() error {
		requestCtx, cancel := context.WithTimeout(root, defs.PullConfigDuration)
		defer cancel()
		var err error
		workerList, err = master.ListWorkerVersions(requestCtx, &pb.ListWorkerVersionsRequest{Base: base})
		return err
	})
	if err := listRequests.Wait(); err != nil {
		return nil, nil, nil, err
	}
	return clientList, serverList, workerList, nil
}

func validateFRPClientVersionList(resp *pb.ListFRPClientVersionsResponse, agentID string) (*pb.AgentInfo, []string, error) {
	if resp.GetStatus() == nil || resp.GetStatus().GetCode() != pb.RespCode_RESP_CODE_SUCCESS {
		return nil, nil, fmt.Errorf("cannot read agent configuration list")
	}
	info := resp.GetAgent()
	if info.GetAgentId() != agentID || info.GetVersion() < 1 || (info.GetDesiredState() != pb.AgentDesiredState_AGENT_DESIRED_STATE_RUNNING && info.GetDesiredState() != pb.AgentDesiredState_AGENT_DESIRED_STATE_STOPPED) {
		return nil, nil, fmt.Errorf("invalid agent state")
	}
	ids := make([]string, 0, len(resp.GetClients()))
	seen := make(map[string]bool, len(resp.GetClients()))
	for _, client := range resp.GetClients() {
		if client.GetFrpClientId() == "" || client.GetVersion() < 1 || seen[client.GetFrpClientId()] {
			return nil, nil, fmt.Errorf("invalid frp client version list")
		}
		seen[client.GetFrpClientId()] = true
		ids = append(ids, client.GetFrpClientId())
	}
	return info, ids, nil
}

func validateFRPServerVersionList(resp *pb.ListFRPServerVersionsResponse) ([]string, error) {
	if resp.GetStatus() == nil || resp.GetStatus().GetCode() != pb.RespCode_RESP_CODE_SUCCESS {
		return nil, fmt.Errorf("cannot read frp server configuration list")
	}
	ids := make([]string, 0, len(resp.GetServers()))
	seen := make(map[string]bool, len(resp.GetServers()))
	for _, server := range resp.GetServers() {
		if server.GetFrpServerId() == "" || server.GetVersion() < 1 || seen[server.GetFrpServerId()] {
			return nil, fmt.Errorf("invalid frp server version list")
		}
		seen[server.GetFrpServerId()] = true
		ids = append(ids, server.GetFrpServerId())
	}
	return ids, nil
}

func validateWorkerVersionList(resp *pb.ListWorkerVersionsResponse) ([]string, error) {
	if resp.GetStatus() == nil || resp.GetStatus().GetCode() != pb.RespCode_RESP_CODE_SUCCESS {
		return nil, fmt.Errorf("cannot read worker configuration list")
	}
	ids := make([]string, 0, len(resp.GetWorkers()))
	seen := make(map[string]bool, len(resp.GetWorkers()))
	for _, worker := range resp.GetWorkers() {
		if worker.GetWorkerId() == "" || worker.GetVersion() < 1 || seen[worker.GetWorkerId()] {
			return nil, fmt.Errorf("invalid worker version list")
		}
		seen[worker.GetWorkerId()] = true
		ids = append(ids, worker.GetWorkerId())
	}
	return ids, nil
}

func (c *agentControllerImpl) pullFRPClient(root context.Context, base *pb.AgentBase, version *pb.FRPClientVersion) error {
	ctrl := c.appInstance.GetFRPClientManager()
	runtimeInfo, found := ctrl.GetRuntimeInfo(version.GetFrpClientId())
	if found {
		if runtimeInfo.AttemptedVersion > version.GetVersion() {
			return nil
		}
		if runtimeInfo.AppliedVersion == version.GetVersion() && runtimeInfo.ApplyError == "" && runtimeInfo.RestoreError == "" {
			if (runtimeInfo.DesiredState == pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING && runtimeInfo.Running) || (runtimeInfo.DesiredState == pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED && !runtimeInfo.Running) {
				return nil
			}
		}
	}
	requestCtx, cancel := context.WithTimeout(root, defs.PullConfigDuration)
	resp, err := c.appInstance.GetMasterCli().Call().PullFRPClientConfig(requestCtx, &pb.PullFRPClientConfigRequest{Base: base, FrpClientId: version.GetFrpClientId()})
	cancel()
	if err != nil {
		return fmt.Errorf("pull frp client %s: %w", version.GetFrpClientId(), err)
	}
	if resp.GetStatus() == nil || resp.GetStatus().GetCode() != pb.RespCode_RESP_CODE_SUCCESS {
		return fmt.Errorf("cannot read frp client %s", version.GetFrpClientId())
	}
	target := resp.GetClient()
	if target.GetFrpClientId() != version.GetFrpClientId() || target.GetAgentId() != base.AgentId || target.GetVersion() < version.GetVersion() {
		return fmt.Errorf("invalid configuration for frp client %s", version.GetFrpClientId())
	}
	// 单次 RPC 已结束，实例运行仍使用 Agent 根上下文。
	err = ApplyFRPClient(root, ctrl, target)
	c.RequestReport()
	if err != nil {
		return fmt.Errorf("apply frp client %s: %w", target.GetFrpClientId(), err)
	}
	return nil
}

func (c *agentControllerImpl) pullFRPServer(root context.Context, base *pb.AgentBase, version *pb.FRPServerVersion) error {
	manager := c.appInstance.GetFRPServerManager()
	runtimeInfo, found := manager.GetRuntimeInfo(version.GetFrpServerId())
	if found {
		if runtimeInfo.AttemptedVersion > version.GetVersion() {
			return nil
		}
		// 即使后续配置拉取/应用失败，也先使用清单中已成功同步的认证快照。
		if version.PlatformAuth != nil {
			if err := manager.WithServerLock(version.GetFrpServerId(), func(instance app.FRPServerInstance) error {
				if server := instance.Get(); server != nil && server.GetPlatformAuth() != nil {
					return server.UpdatePlatformAuth(version.PlatformAuth)
				}
				return nil
			}); err != nil {
				return err
			}
		}
		if runtimeInfo.AppliedVersion == version.GetVersion() && runtimeInfo.ApplyError == "" && runtimeInfo.RestoreError == "" {
			if (runtimeInfo.DesiredState == pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING && runtimeInfo.Running) || (runtimeInfo.DesiredState == pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED && !runtimeInfo.Running) {
				return nil
			}
		}
	}
	requestCtx, cancel := context.WithTimeout(root, defs.PullConfigDuration)
	defer cancel()
	resp, err := c.appInstance.GetMasterCli().Call().PullFRPServerConfig(requestCtx, &pb.PullFRPServerConfigRequest{Base: base, FrpServerId: version.GetFrpServerId()})
	if err != nil {
		return fmt.Errorf("pull frp server %s: %w", version.GetFrpServerId(), err)
	}
	if resp.GetStatus() == nil || resp.GetStatus().GetCode() != pb.RespCode_RESP_CODE_SUCCESS {
		return fmt.Errorf("cannot read frp server %s", version.GetFrpServerId())
	}
	target := resp.GetServer()
	if target.GetFrpServerId() != version.GetFrpServerId() || target.GetAgentId() != base.AgentId || target.GetVersion() < version.GetVersion() {
		return fmt.Errorf("invalid configuration for frp server %s", version.GetFrpServerId())
	}
	// 单次 RPC 已结束，实例运行仍使用 Agent 根上下文。
	err = ApplyFRPServer(root, manager, target, resp.GetPlatformAuth())
	c.RequestReport()
	if err != nil {
		return fmt.Errorf("apply frp server %s: %w", target.GetFrpServerId(), err)
	}
	return nil
}

func (c *agentControllerImpl) pullWorker(root context.Context, base *pb.AgentBase, version *pb.WorkerVersion) error {
	manager := c.appInstance.GetWorkersManager()
	workerCtx := app.NewContext(root, c.appInstance)
	runtimeInfo, found := manager.GetWorkerRuntime(workerCtx, version.GetWorkerId())
	if found {
		if runtimeInfo.GetAttemptedVersion() > version.GetVersion() {
			return nil
		}
		if runtimeInfo.GetAppliedVersion() == version.GetVersion() && runtimeInfo.GetApplyError() == "" && runtimeInfo.GetRunning() {
			return nil
		}
	}

	requestCtx, cancel := context.WithTimeout(root, defs.PullConfigDuration)
	resp, err := c.appInstance.GetMasterCli().Call().PullWorkerConfig(requestCtx, &pb.PullWorkerConfigRequest{
		Base: base, WorkerId: version.GetWorkerId(),
	})
	cancel()
	if err != nil {
		manager.RecordWorkerApplyError(workerCtx, version.GetWorkerId(), version.GetVersion(), err)
		return fmt.Errorf("pull worker %s: %w", version.GetWorkerId(), err)
	}
	if resp.GetStatus() == nil || resp.GetStatus().GetCode() != pb.RespCode_RESP_CODE_SUCCESS {
		err = fmt.Errorf("cannot read worker %s", version.GetWorkerId())
		manager.RecordWorkerApplyError(workerCtx, version.GetWorkerId(), version.GetVersion(), err)
		return err
	}
	target := resp.GetWorker()
	if target.GetWorkerId() != version.GetWorkerId() ||
		target.GetVersion() < version.GetVersion() ||
		!lo.Contains(target.GetAgentIds(), base.AgentId) {
		err = fmt.Errorf("invalid configuration for worker %s", version.GetWorkerId())
		manager.RecordWorkerApplyError(workerCtx, version.GetWorkerId(), version.GetVersion(), err)
		return err
	}

	err = manager.ApplyWorker(workerCtx, target)
	c.RequestReport()
	if err != nil {
		return fmt.Errorf("apply worker %s: %w", target.GetWorkerId(), err)
	}
	return nil
}
