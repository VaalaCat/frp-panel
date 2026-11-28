package frps

import (
	"context"
	"fmt"
	"sync"

	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/utils"
	v1 "github.com/fatedier/frp/pkg/config/v1"
	"github.com/fatedier/frp/pkg/metrics"
)

type frpServerManagerImpl struct {
	servers utils.SyncMap[string, *frpServerInstanceImpl]
}

type frpServerInstanceImpl struct {
	mu      sync.Mutex
	server  app.FRPServerService
	cancel  context.CancelFunc
	done    chan struct{}
	exitErr error // 关闭 done 后，读取方才能访问此错误。

	runtimeInfo   pb.FRPServerRuntimeInfo
	currentConfig *v1.ServerConfig
}

func NewFRPServerManager() app.FRPServerManager {
	metrics.EnableMem()
	metrics.EnablePrometheus()
	return &frpServerManagerImpl{}
}

// WithServerLock 在指定实例的锁内完成整段操作，回调中不得再次锁定同一实例。
func (m *frpServerManagerImpl) WithServerLock(id string, fn func(app.FRPServerInstance) error) error {
	if id == "" {
		return fmt.Errorf("frp server id is required")
	}
	instance := m.lockServer(id, true)
	defer instance.mu.Unlock()
	return fn(instance)
}

// lockServer 返回已加锁的当前记录，调用方负责解锁；create 为 false 时不创建缺失记录。
func (m *frpServerManagerImpl) lockServer(id string, create bool) *frpServerInstanceImpl {
	for {
		instance, ok := m.servers.Load(id)
		if !ok {
			if !create {
				return nil
			}
			instance, _ = m.servers.LoadOrStore(id, &frpServerInstanceImpl{
				runtimeInfo: pb.FRPServerRuntimeInfo{FrpServerId: id},
			})
		}
		instance.mu.Lock()
		// 等待锁期间，原记录可能已被删除并由同 ID 的新记录替换。
		if current, ok := m.servers.Load(id); ok && current == instance {
			return instance
		}
		instance.mu.Unlock()
	}
}

func (i *frpServerInstanceImpl) Get() app.FRPServerService { return i.server }

func (i *frpServerInstanceImpl) Add(server app.FRPServerService) {
	i.Stop()
	i.server = server
	i.cancel = nil
	i.done = nil
	i.exitErr = nil
}

// RuntimeInfo 只在实例锁内提供可写的同步结果，不生成实时运行信息。
func (i *frpServerInstanceImpl) RuntimeInfo() *pb.FRPServerRuntimeInfo { return &i.runtimeInfo }

func (i *frpServerInstanceImpl) CurrentConfig() *v1.ServerConfig {
	if i.currentConfig == nil {
		return nil
	}
	config, _ := utils.CloneServerConfig(i.currentConfig)
	return config
}

func (i *frpServerInstanceImpl) SetCurrentConfig(config *v1.ServerConfig) {
	if config == nil {
		i.currentConfig = nil
		return
	}
	i.currentConfig, _ = utils.CloneServerConfig(config)
}

func (i *frpServerInstanceImpl) Running() bool {
	if i.done == nil {
		return false
	}
	select {
	case <-i.done:
		return false
	default:
		return true
	}
}

func (i *frpServerInstanceImpl) Run(ctx context.Context) {
	// 每个 FRPS Service 只启动一次；需要重启时创建并添加新的 Service。
	if i.server == nil || i.done != nil {
		return
	}
	runCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	i.cancel = cancel
	i.done = done
	server := i.server
	go func() {
		err := server.Run(runCtx)
		if runCtx.Err() == nil {
			i.exitErr = err
		}
		cancel()
		close(done)
	}()
}

func (i *frpServerInstanceImpl) Stop() {
	if i.done != nil {
		i.cancel()
	}
	if i.server != nil {
		i.server.Stop()
	}
	if i.done != nil {
		<-i.done
	}
}

func (m *frpServerManagerImpl) Add(id string, server app.FRPServerService) {
	if id == "" {
		return
	}
	instance := m.lockServer(id, true)
	defer instance.mu.Unlock()
	instance.Add(server)
}

func (m *frpServerManagerImpl) Set(id string, server app.FRPServerService) { m.Add(id, server) }

func (m *frpServerManagerImpl) Get(id string) app.FRPServerService {
	instance := m.lockServer(id, false)
	if instance == nil {
		return nil
	}
	defer instance.mu.Unlock()
	return instance.server
}

func (m *frpServerManagerImpl) Delete(id string) {
	instance := m.lockServer(id, false)
	if instance == nil {
		return
	}
	defer instance.mu.Unlock()
	instance.Stop()
	m.servers.Delete(id)
}

func (m *frpServerManagerImpl) Run(ctx context.Context, id string) {
	instance := m.lockServer(id, false)
	if instance == nil {
		return
	}
	defer instance.mu.Unlock()
	instance.Run(ctx)
}

func (m *frpServerManagerImpl) Stop(id string) {
	instance := m.lockServer(id, false)
	if instance == nil {
		return
	}
	defer instance.mu.Unlock()
	instance.Stop()
}

func (m *frpServerManagerImpl) StopAll() {
	for _, id := range m.List() {
		m.Stop(id)
	}
}

func (m *frpServerManagerImpl) DeleteAll() {
	for _, id := range m.List() {
		m.Delete(id)
	}
}

func (m *frpServerManagerImpl) RunAll(ctx context.Context) {
	for _, id := range m.List() {
		m.Run(ctx, id)
	}
}

func (m *frpServerManagerImpl) List() []string { return m.servers.Keys() }

// GetRuntimeInfo 返回同步结果和当前运行信息的副本。
func (m *frpServerManagerImpl) GetRuntimeInfo(id string) (*pb.FRPServerRuntimeInfo, bool) {
	instance := m.lockServer(id, false)
	if instance == nil {
		return nil, false
	}
	defer instance.mu.Unlock()
	return instance.runtimeInfoCopy(), true
}
