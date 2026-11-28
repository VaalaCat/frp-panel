package agent

import (
	"errors"
	"fmt"
)

// wgServiceManager 使用现有 manager 接口协调启动与删除，避免启动已被移除的实例。
type wgServiceManager interface {
	StartService(string) error
	RemoveService(string) error
}

// startServiceOrRollback 启动服务；失败则把半初始化服务从 manager 摘除，回滚失败时保留两者，
// 防止失败残留对象被下一轮 pull 命中后 PatchPeers 打到 nil 设备（问题 6b）。
func startServiceOrRollback(mgr wgServiceManager, ifaceName string) error {
	if err := mgr.StartService(ifaceName); err != nil {
		if removeErr := mgr.RemoveService(ifaceName); removeErr != nil {
			// behavior change: preserve both the start failure and failed rollback.
			return errors.Join(err, fmt.Errorf("rollback remove wireguard service %s: %w", ifaceName, removeErr))
		}
		return err
	}
	return nil
}
