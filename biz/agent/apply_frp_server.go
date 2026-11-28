package agent

import (
	"context"
	"errors"
	"fmt"
	"reflect"

	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/frps"
	"github.com/VaalaCat/frp-panel/utils"
)

// ApplyFRPServer 应用一个目标配置，运行上下文必须来自 Agent 根生命周期。
func ApplyFRPServer(rootCtx context.Context, manager app.FRPServerManager, target *pb.FRPServerInfo, auth *pb.FRPServerAuth) error {
	if target.GetFrpServerId() == "" || target.GetVersion() < 1 {
		return fmt.Errorf("frp server id and positive version are required")
	}
	if target.GetDesiredState() != pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING && target.GetDesiredState() != pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED {
		return fmt.Errorf("invalid frp desired state")
	}
	if err := rootCtx.Err(); err != nil {
		return err
	}
	return manager.WithServerLock(target.GetFrpServerId(), func(instance app.FRPServerInstance) error {
		if err := rootCtx.Err(); err != nil {
			return err
		}
		runtimeInfo := instance.RuntimeInfo()
		if target.GetVersion() < runtimeInfo.AttemptedVersion {
			return nil
		}
		// 认证独立于配置是否可用；恢复旧配置时也必须使用最新凭据和撤销结果。
		if server := instance.Get(); server != nil && server.GetPlatformAuth() != nil && auth != nil {
			if err := server.UpdatePlatformAuth(auth); err != nil {
				return err
			}
		}
		runtimeInfo.AttemptedVersion = target.GetVersion()
		runtimeInfo.DesiredState = target.GetDesiredState()
		runtimeInfo.ApplyError = ""
		runtimeInfo.RestoreError = ""
		// 删除由完整清单差集表达，目标记录只用 desired state 控制启停。
		if target.GetDesiredState() == pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED {
			instance.Stop()
			runtimeInfo.AppliedVersion = target.GetVersion()
			return nil
		}
		if len(target.GetRawConfig()) == 0 {
			err := fmt.Errorf("frp server config is empty")
			runtimeInfo.ApplyError = err.Error()
			return err
		}
		if target.GetPlatformAuth() != (auth != nil) {
			err := fmt.Errorf("frp server platform authentication snapshot is missing or inconsistent")
			runtimeInfo.ApplyError = err.Error()
			return err
		}
		cfg, err := utils.LoadServerConfig(target.GetRawConfig(), true)
		if err != nil {
			runtimeInfo.ApplyError = err.Error()
			return err
		}
		old := instance.Get()
		if old != nil && instance.Running() && reflect.DeepEqual(old.GetCommonCfg(), cfg) && (old.GetPlatformAuth() != nil) == (auth != nil) {
			if err := old.UpdatePlatformAuth(auth); err != nil {
				runtimeInfo.ApplyError = err.Error()
				return err
			}
			instance.SetCurrentConfig(old.GetCommonCfg())
			runtimeInfo.AppliedVersion = target.GetVersion()
			return nil
		}
		if err := frps.ValidateFRPServerConfig(cfg); err != nil {
			runtimeInfo.ApplyError = err.Error()
			return err
		}
		instance.Stop()
		server, err := frps.NewFRPServerService(cfg, auth)
		if err != nil {
			runtimeInfo.ApplyError = err.Error()
			return restoreFRPServer(rootCtx, instance, err)
		}
		instance.Add(server)
		instance.Run(rootCtx)
		instance.SetCurrentConfig(server.GetCommonCfg())
		runtimeInfo.AppliedVersion = target.GetVersion()
		return nil
	})
}

func restoreFRPServer(rootCtx context.Context, instance app.FRPServerInstance, applyErr error) error {
	previous := instance.CurrentConfig()
	if previous == nil || rootCtx.Err() != nil {
		return applyErr
	}
	server, err := frps.NewFRPServerService(previous, instance.Get().GetPlatformAuth())
	if err == nil {
		instance.Add(server)
		instance.Run(rootCtx)
	}
	if err != nil {
		instance.RuntimeInfo().RestoreError = err.Error()
		return errors.Join(applyErr, fmt.Errorf("restore previous frp server: %w", err))
	}
	return applyErr
}
