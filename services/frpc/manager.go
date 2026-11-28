package frpc

import (
	"context"
	"fmt"
	"sync"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/utils"
)

type frpClientManagerImpl struct {
	clients utils.SyncMap[string, *frpClientInstanceImpl]
}

type frpClientInstanceImpl struct {
	mu      sync.Mutex
	client  app.FRPClientService
	cancel  context.CancelFunc
	done    chan struct{}
	exitErr error // 关闭 done 后，读取方才能访问此错误。

	runtimeInfo   pb.FRPClientRuntimeInfo
	currentConfig *defs.FRPClientConfig
}

func NewFRPClientManager() app.FRPClientManager { return &frpClientManagerImpl{} }

// WithClientLock 在指定实例的锁内完成整段操作，回调中不得再次锁定同一实例。
func (c *frpClientManagerImpl) WithClientLock(id string, fn func(app.FRPClientInstance) error) error {
	if id == "" {
		return fmt.Errorf("frp client id is required")
	}
	instance := c.lockClient(id, true)
	defer instance.mu.Unlock()
	return fn(instance)
}

// lockClient 返回已加锁的当前记录，调用方负责解锁；create 为 false 时不创建缺失记录。
func (c *frpClientManagerImpl) lockClient(id string, create bool) *frpClientInstanceImpl {
	for {
		instance, ok := c.clients.Load(id)
		if !ok {
			if !create {
				return nil
			}
			instance, _ = c.clients.LoadOrStore(id, &frpClientInstanceImpl{
				runtimeInfo: pb.FRPClientRuntimeInfo{FrpClientId: id},
			})
		}
		instance.mu.Lock()
		// 等待锁期间，原记录可能已被删除并由同 ID 的新记录替换。
		if current, ok := c.clients.Load(id); ok && current == instance {
			return instance
		}
		instance.mu.Unlock()
	}
}

func (i *frpClientInstanceImpl) Get() app.FRPClientService { return i.client }

func (i *frpClientInstanceImpl) Add(client app.FRPClientService) {
	i.Stop()
	i.client = client
	i.cancel = nil
	i.done = nil
	i.exitErr = nil
}

// RuntimeInfo 只在实例锁内提供可写的同步结果，不生成实时运行信息。
func (i *frpClientInstanceImpl) RuntimeInfo() *pb.FRPClientRuntimeInfo { return &i.runtimeInfo }

func (i *frpClientInstanceImpl) CurrentConfig() *defs.FRPClientConfig {
	if i.currentConfig == nil {
		return nil
	}
	common, proxies, visitors, _ := utils.CloneClientConfig(
		i.currentConfig.Common,
		i.currentConfig.Proxies,
		i.currentConfig.Visitors,
	)
	return &defs.FRPClientConfig{Common: common, Proxies: proxies, Visitors: visitors}
}

func (i *frpClientInstanceImpl) SetCurrentConfig(config *defs.FRPClientConfig) {
	if config == nil {
		i.currentConfig = nil
		return
	}
	common, proxies, visitors, _ := utils.CloneClientConfig(config.Common, config.Proxies, config.Visitors)
	i.currentConfig = &defs.FRPClientConfig{Common: common, Proxies: proxies, Visitors: visitors}
}

func (i *frpClientInstanceImpl) Running() bool {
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

func (i *frpClientInstanceImpl) Run(ctx context.Context) {
	// 每个 FRPC Service 只启动一次；需要重启时创建并添加新的 Service。
	if i.client == nil || i.done != nil {
		return
	}
	runCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	i.cancel = cancel
	i.done = done
	client := i.client
	go func() {
		err := client.Run(runCtx)
		if runCtx.Err() == nil {
			i.exitErr = err
		}
		cancel()
		close(done)
	}()
}

func (i *frpClientInstanceImpl) Stop() {
	if i.done == nil {
		return
	}
	i.cancel()
	<-i.done
}

func (c *frpClientManagerImpl) Add(id string, client app.FRPClientService) {
	if id == "" {
		return
	}
	instance := c.lockClient(id, true)
	defer instance.mu.Unlock()
	instance.Add(client)
}

func (c *frpClientManagerImpl) Get(id string) app.FRPClientService {
	instance := c.lockClient(id, false)
	if instance == nil {
		return nil
	}
	defer instance.mu.Unlock()
	return instance.client
}

func (c *frpClientManagerImpl) Delete(id string) {
	instance := c.lockClient(id, false)
	if instance == nil {
		return
	}
	defer instance.mu.Unlock()
	instance.Stop()
	c.clients.Delete(id)
}

func (c *frpClientManagerImpl) Run(ctx context.Context, id string) {
	instance := c.lockClient(id, false)
	if instance == nil {
		return
	}
	defer instance.mu.Unlock()
	instance.Run(ctx)
}

func (c *frpClientManagerImpl) Stop(id string) {
	instance := c.lockClient(id, false)
	if instance == nil {
		return
	}
	defer instance.mu.Unlock()
	instance.Stop()
}

func (c *frpClientManagerImpl) StopAll() {
	for _, id := range c.List() {
		c.Stop(id)
	}
}

func (c *frpClientManagerImpl) DeleteAll() {
	for _, id := range c.List() {
		c.Delete(id)
	}
}

func (c *frpClientManagerImpl) RunAll(ctx context.Context) {
	for _, id := range c.List() {
		c.Run(ctx, id)
	}
}

func (c *frpClientManagerImpl) List() []string { return c.clients.Keys() }

// GetRuntimeInfo 返回同步结果和当前运行信息的副本。
func (c *frpClientManagerImpl) GetRuntimeInfo(id string) (*pb.FRPClientRuntimeInfo, bool) {
	instance := c.lockClient(id, false)
	if instance == nil {
		return nil, false
	}
	defer instance.mu.Unlock()
	return instance.runtimeInfoCopy(), true
}
