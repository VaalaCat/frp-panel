package frps

import (
	"github.com/VaalaCat/frp-panel/pb"
	"google.golang.org/protobuf/proto"
)

// TryGetRuntime 不等待正在应用配置的实例，只读取本轮可取得的实际状态。
func (m *frpServerManagerImpl) TryGetRuntime(id string) (*pb.FRPServerRuntimeInfo, bool) {
	instance, ok := m.servers.Load(id)
	if !ok || !instance.mu.TryLock() {
		return nil, false
	}
	defer instance.mu.Unlock()
	if current, ok := m.servers.Load(id); !ok || current != instance {
		return nil, false
	}
	if instance.runtimeInfo.AttemptedVersion < 1 {
		return nil, false
	}
	return instance.runtimeInfoCopy(), true
}

// runtimeInfoCopy 必须在实例锁内调用，返回值可由调用方独立修改。
func (i *frpServerInstanceImpl) runtimeInfoCopy() *pb.FRPServerRuntimeInfo {
	runtimeInfo := proto.Clone(&i.runtimeInfo).(*pb.FRPServerRuntimeInfo)
	runtimeInfo.Running = i.Running()
	runtimeInfo.RunError = ""
	if !runtimeInfo.Running && i.done != nil && i.exitErr != nil {
		runtimeInfo.RunError = i.exitErr.Error()
	}
	return runtimeInfo
}
