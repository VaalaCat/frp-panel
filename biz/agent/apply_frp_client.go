package agent

import (
	"context"
	"errors"
	"fmt"
	"reflect"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/frpc"
	"github.com/VaalaCat/frp-panel/utils"
	"github.com/samber/lo"
)

// ApplyFRPClient 应用一个目标配置，运行上下文必须来自 Agent 根生命周期，不能使用单次拉取或请求的上下文。
func ApplyFRPClient(rootCtx context.Context, ctrl app.FRPClientManager, target *pb.FRPClientInfo) error {
	if target.GetFrpClientId() == "" || target.GetVersion() < 1 {
		return fmt.Errorf("frp client id and positive version are required")
	}
	if target.GetDesiredState() != pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING && target.GetDesiredState() != pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED {
		return fmt.Errorf("invalid frp desired state")
	}
	if err := rootCtx.Err(); err != nil {
		return err
	}
	return ctrl.WithClientLock(target.GetFrpClientId(), func(i app.FRPClientInstance) error {
		if err := rootCtx.Err(); err != nil {
			return err
		}
		runtimeInfo := i.RuntimeInfo()
		if target.GetVersion() < runtimeInfo.AttemptedVersion {
			return nil
		}
		runtimeInfo.AttemptedVersion = target.GetVersion()
		runtimeInfo.DesiredState = target.GetDesiredState()
		runtimeInfo.ApplyError = ""
		runtimeInfo.RestoreError = ""
		// 删除由完整清单差集表达，目标记录只用 desired state 控制启停。
		if target.GetDesiredState() == pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED {
			i.Stop()
			runtimeInfo.AppliedVersion = target.GetVersion()
			return nil
		}
		if len(target.GetRawConfig()) == 0 {
			err := fmt.Errorf("frp client config is empty")
			runtimeInfo.ApplyError = err.Error()
			return err
		}
		config, err := PrepareFRPClientTarget(target)
		if err == nil {
			err = ApplyFRPClientConfig(rootCtx, i, config)
		}
		if err != nil {
			runtimeInfo.ApplyError = err.Error()
		}
		if err == nil {
			runtimeInfo.AppliedVersion = target.GetVersion()
		}
		return err
	})
}

// ApplyFRPClientConfig 将强类型 FRP 配置应用到 Agent 托管的 FRPC 实例。
// 调用方必须在 WithClientLock 回调内完成整个操作，包括失败恢复。
func ApplyFRPClientConfig(rootCtx context.Context, i app.FRPClientInstance, cfg *defs.FRPClientConfig) error {
	if cfg == nil {
		return fmt.Errorf("frp client config is required")
	}
	if err := frpc.ValidateFRPClientConfig(cfg.Common, cfg.Proxies, cfg.Visitors); err != nil {
		return err
	}
	if err := rootCtx.Err(); err != nil {
		return err
	}
	// 使用与 FRPC Service 相同的 JSON 表示比较配置，统一空 map 和 slice 的表示。
	common, proxies, visitors, err := utils.CloneClientConfig(cfg.Common, cfg.Proxies, cfg.Visitors)
	if err != nil {
		return err
	}
	cfg = &defs.FRPClientConfig{Common: common, Proxies: proxies, Visitors: visitors}
	old := i.Get()
	if old != nil && i.Running() && reflect.DeepEqual(old.GetCommonCfg(), cfg.Common) {
		if reflect.DeepEqual(old.GetProxyCfgs(), lo.SliceToMap(cfg.Proxies, utils.TransformProxyConfigurerToMap)) && reflect.DeepEqual(old.GetVisitorCfgs(), lo.SliceToMap(cfg.Visitors, utils.TransformVisitorConfigurerToMap)) {
			return nil
		}
		if err := old.Update(cfg.Proxies, cfg.Visitors); err != nil {
			return restoreFRPClient(rootCtx, i, err)
		}
	} else {
		i.Stop()
		client, err := frpc.NewFRPClientService(cfg.Common, cfg.Proxies, cfg.Visitors)
		if err != nil {
			return restoreFRPClient(rootCtx, i, err)
		}
		i.Add(client)
		i.Run(rootCtx)
	}
	client := i.Get()
	i.SetCurrentConfig(&defs.FRPClientConfig{
		Common:   client.GetCommonCfg(),
		Proxies:  lo.Values(client.GetProxyCfgs()),
		Visitors: lo.Values(client.GetVisitorCfgs()),
	})
	return nil
}

func restoreFRPClient(rootCtx context.Context, i app.FRPClientInstance, applyErr error) error {
	previous := i.CurrentConfig()
	if previous == nil {
		return applyErr
	}
	i.Stop()
	client, err := frpc.NewFRPClientService(previous.Common, previous.Proxies, previous.Visitors)
	if err == nil {
		i.Add(client)
		i.Run(rootCtx)
	}
	if err != nil {
		i.RuntimeInfo().RestoreError = err.Error()
		return errors.Join(applyErr, fmt.Errorf("restore previous frp client: %w", err))
	}
	return applyErr
}
