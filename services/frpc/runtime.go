package frpc

import (
	"sort"

	"github.com/VaalaCat/frp-panel/pb"
	"github.com/samber/lo"
	"google.golang.org/protobuf/proto"
)

// TryGetRuntime 不等待正在应用配置的实例，只读取本轮可取得的实际状态。
func (c *frpClientManagerImpl) TryGetRuntime(id string) (*pb.FRPClientRuntimeInfo, bool) {
	instance, ok := c.clients.Load(id)
	if !ok || !instance.mu.TryLock() {
		return nil, false
	}
	defer instance.mu.Unlock()
	if current, ok := c.clients.Load(id); !ok || current != instance {
		return nil, false
	}
	if instance.runtimeInfo.AttemptedVersion < 1 {
		return nil, false
	}
	return instance.runtimeInfoCopy(), true
}

// runtimeInfoCopy 必须在实例锁内调用，返回值可由调用方独立修改。
func (i *frpClientInstanceImpl) runtimeInfoCopy() *pb.FRPClientRuntimeInfo {
	runtimeInfo := proto.Clone(&i.runtimeInfo).(*pb.FRPClientRuntimeInfo)
	runtimeInfo.Running = i.Running()
	runtimeInfo.RunError = ""
	if !runtimeInfo.Running && i.done != nil && i.exitErr != nil {
		runtimeInfo.RunError = i.exitErr.Error()
	}
	if i.client == nil || i.currentConfig == nil {
		return runtimeInfo
	}
	for _, cfg := range i.currentConfig.Proxies {
		base := cfg.GetBaseConfig()
		info := &pb.ProxyWorkingStatus{Name: lo.ToPtr(base.Name), Type: lo.ToPtr(base.Type)}
		// 已退出的运行轮次不再把库中残留的代理阶段当成当前结果。
		if runtimeInfo.Running {
			if observed, ok := i.client.GetProxyStatus(base.Name); ok {
				info.Status = lo.ToPtr(observed.Phase)
				info.Err = lo.ToPtr(observed.Err)
				info.RemoteAddr = lo.ToPtr(observed.RemoteAddr)
			}
		}
		runtimeInfo.Proxies = append(runtimeInfo.Proxies, info)
	}
	sort.Slice(runtimeInfo.Proxies, func(i, j int) bool {
		return runtimeInfo.Proxies[i].GetName() < runtimeInfo.Proxies[j].GetName()
	})
	return runtimeInfo
}
