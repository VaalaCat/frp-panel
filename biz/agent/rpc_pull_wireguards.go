package agent

import (
	"context"
	"errors"
	"fmt"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/sirupsen/logrus"
)

// PullWireGuards 拉取并应用本 Agent 的全部配置；串行执行和触发合并由 AgentController 负责。
func PullWireGuards(ctx *app.Context, agentID, agentSecret string) error {
	log := ctx.Logger().WithField("op", "PullWireGuards")

	log.Debugf("start to pull wireguards belong to Agent, agentID: [%s]", agentID)

	cli := ctx.GetApp().GetMasterCli()
	requestCtx, cancel := context.WithTimeout(ctx, defs.PullConfigDuration)
	defer cancel()
	resp, err := cli.Call().ListAgentWireGuards(requestCtx, &pb.ListAgentWireGuardsRequest{
		Base: &pb.AgentBase{
			AgentId: agentID,
			Secret:  agentSecret,
		},
	})
	if err != nil {
		log.WithError(err).Errorf("cannot list Agent wireguards, do not change anything")
		return err
	}

	if resp.GetStatus() == nil || resp.GetStatus().GetCode() != pb.RespCode_RESP_CODE_SUCCESS {
		return fmt.Errorf("cannot list agent wireguards")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	wgMgr := ctx.GetApp().GetWireGuardManager()
	var pullErrs []error

	// desired：本轮 master 下发的接口名集合
	desired := make(map[string]struct{}, len(resp.GetWireguardConfigs()))
	for _, wireGuard := range resp.GetWireguardConfigs() {
		if wireGuard == nil || wireGuard.GetInterfaceName() == "" || wireGuard.GetAgentId() != agentID {
			return fmt.Errorf("invalid wireguard configuration for agent %s", agentID)
		}
		if _, exists := desired[wireGuard.GetInterfaceName()]; exists {
			return fmt.Errorf("duplicate wireguard interface %s", wireGuard.GetInterfaceName())
		}
		desired[wireGuard.GetInterfaceName()] = struct{}{}
	}

	// reconcile：删除 desired 之外仍在运行的孤儿接口（问题 6a）。必须在下面的空判断之前做，
	// 否则 master 删光全部 wg（resp 空）时孤儿永不清理。Agent 进程内 wgMgr 只持有本 Agent 接口。
	running := make([]string, 0)
	for _, svc := range wgMgr.GetAllServices() {
		if base := svc.GetBaseIfceConfig(); base != nil {
			running = append(running, base.GetInterfaceName())
		}
	}
	for _, name := range orphanInterfaceNames(running, desired) {
		log.Infof("removing orphan wireguard interface no longer desired: %s", name)
		if err := wgMgr.RemoveService(name); err != nil {
			log.WithError(err).Warnf("remove orphan interface failed: %s", name)
			pullErrs = append(pullErrs, fmt.Errorf("remove orphan wireguard %s: %w", name, err))
		}
	}

	if len(resp.GetWireguardConfigs()) == 0 {
		log.Debugf("Agent [%s] has no wireguards after reconcile", agentID)
		return errors.Join(pullErrs...)
	}

	log.Debugf("Agent [%s] has [%d] wireguards, check their status", agentID, len(resp.GetWireguardConfigs()))
	log.Tracef("wireguardConfigs: %s", resp.String())

	successCnt := 0
	for _, wireGuard := range resp.GetWireguardConfigs() {
		interfaceName := wireGuard.GetInterfaceName()
		wgCfg := &defs.WireGuardConfig{WireGuardConfig: wireGuard}
		wgSvc, ok := wgMgr.GetService(interfaceName)
		if ok {
			if wgSvc.NeedRecreate(wgCfg) {
				if err := wgMgr.RemoveService(interfaceName); err != nil {
					// behavior change: do not create a duplicate while the old service still owns the name.
					log.WithError(err).Errorf("remove wireguard service before recreate failed: %s", interfaceName)
					pullErrs = append(pullErrs, fmt.Errorf("recreate wireguard %s: remove existing service: %w", interfaceName, err))
					continue
				}
			} else {
				log.Debugf("wireguard [%s] already exists, skip create, update peers if need", interfaceName)
				if err := syncExistingWireGuard(log, wgSvc, wgCfg); err != nil {
					log.WithError(err).Errorf("apply existing wireguard config failed: %s", interfaceName)
					pullErrs = append(pullErrs, fmt.Errorf("apply existing wireguard %s: %w", interfaceName, err))
				}
				continue
			}
		}

		_, err := wgMgr.CreateService(&defs.WireGuardConfig{WireGuardConfig: wireGuard})
		if err != nil {
			log.WithError(err).Errorf("create wireguard service failed: %s", interfaceName)
			pullErrs = append(pullErrs, fmt.Errorf("create wireguard service %s: %w", interfaceName, err))
			continue
		}
		if err := startServiceOrRollback(wgMgr, interfaceName); err != nil {
			log.WithError(err).Errorf("start wireguard service failed: %s", interfaceName)
			pullErrs = append(pullErrs, fmt.Errorf("start wireguard service %s: %w", interfaceName, err))
			continue
		}
		successCnt++
	}

	if err := errors.Join(pullErrs...); err != nil {
		log.WithError(err).Errorf("pull wireguards completed with errors, agentID: [%s]", agentID)
		return err
	}
	log.Debugf("pull wireguards belong to Agent success, agentID: [%s], [%d] wireguards created", agentID, successCnt)
	return nil
}

func syncExistingWireGuard(log *logrus.Entry, wgSvc app.WireGuard, wgCfg *defs.WireGuardConfig) error {
	if wgSvc == nil || wgCfg == nil {
		return nil
	}
	// 主链路：先更新 adjs，再 patch peers。wg 内部会基于最新拓扑做预连接补齐/不可直连清理。
	if err := wgSvc.UpdateAdjs(wgCfg.GetAdjs()); err != nil {
		log.WithError(err).Warn("update adjs failed while syncing existing wireguard")
		// behavior change: surface apply failures to the pull reconciler.
		return fmt.Errorf("update adjs while syncing existing wireguard: %w", err)
	}
	if _, err := wgSvc.PatchPeers(wgCfg.GetParsedPeers()); err != nil {
		log.WithError(err).Warn("patch peers failed while syncing existing wireguard")
		return fmt.Errorf("patch peers while syncing existing wireguard: %w", err)
	}
	return nil
}
