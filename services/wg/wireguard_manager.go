package wg

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/utils"
)

var (
	_ app.WireGuardManager = (*wireGuardManager)(nil)
)

type wireGuardManager struct {
	// ponytail: 生命周期操作共用一把锁；确有并行启动需求时再按接口拆锁。
	mu       sync.Mutex
	services *utils.SyncMap[string, app.WireGuard]

	originCtx *app.Context
	svcCtx    *app.Context
	cancel    context.CancelFunc
}

func NewWireGuardManager(appInstance app.Application) app.WireGuardManager {
	ctx := app.NewContext(context.Background(), appInstance)

	svcCtx, cancel := ctx.CopyWithCancel()
	return &wireGuardManager{
		services:  &utils.SyncMap[string, app.WireGuard]{},
		originCtx: ctx,
		svcCtx:    svcCtx,
		cancel:    cancel,
	}
}

func (m *wireGuardManager) CreateService(cfg *defs.WireGuardConfig) (app.WireGuard, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if cfg == nil {
		return nil, errors.New("wireguard config is nil")
	}

	if cfg.GetInterfaceName() == "" {
		return nil, errors.New("wireguard config interface name is empty")
	}

	if _, exists := m.services.Load(cfg.GetInterfaceName()); exists {
		return nil, fmt.Errorf("wireguard service already exists: %s", cfg.GetInterfaceName())
	}

	ctx := m.svcCtx

	wg, err := newBackendService(ctx, cfg, ctx.Logger().WithField("interface", cfg.GetInterfaceName()))
	if err != nil {
		return nil, errors.Join(errors.New("wireguard manager create wireguard error"), err)
	}

	m.services.Store(cfg.GetInterfaceName(), wg)
	return wg, nil
}

func (m *wireGuardManager) StartService(interfaceName string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	wg, ok := m.services.Load(interfaceName)
	if !ok {
		return fmt.Errorf("wireguard service not found, interfaceName: %s", interfaceName)
	}

	if err := wg.Start(); err != nil {
		return errors.Join(errors.New("wireguard manager start wireguard error"), err)
	}
	return nil
}

func (m *wireGuardManager) GetService(interfaceName string) (app.WireGuard, bool) {
	return m.services.Load(interfaceName)
}

func (m *wireGuardManager) GetAllServices() []app.WireGuard {
	return m.services.Values()
}

func (m *wireGuardManager) StopService(interfaceName string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	wg, ok := m.services.Load(interfaceName)
	if !ok {
		return fmt.Errorf("wireguard service not found, interfaceName: %s", interfaceName)
	}

	if err := wg.Stop(); err != nil {
		return errors.Join(errors.New("wireguard manager stop wireguard error"), err)
	}
	return nil
}

func (m *wireGuardManager) RemoveService(interfaceName string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	wg, ok := m.services.Load(interfaceName)
	if !ok {
		return fmt.Errorf("wireguard service not found, interfaceName: %s", interfaceName)
	}

	if err := wg.Stop(); err != nil {
		return errors.Join(errors.New("wireguard manager remove wireguard error"), err)
	}

	m.services.Delete(interfaceName)
	return nil
}

func (m *wireGuardManager) StopAllServices() map[string]error {
	m.mu.Lock()
	defer m.mu.Unlock()

	errMap := make(map[string]error)
	m.services.Range(func(k string, v app.WireGuard) bool {
		if err := v.Stop(); err != nil {
			m.svcCtx.Logger().WithError(err).Errorf("wireguard manager stop all wireguard error, interfaceName: %s", k)
			errMap[k] = err
			return false
		}
		m.services.Delete(k)
		return true
	})
	m.cancel()
	m.svcCtx, m.cancel = m.originCtx.BackgroundWithCancel()
	return errMap
}

func (m *wireGuardManager) RestartService(interfaceName string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	wg, ok := m.services.Load(interfaceName)
	if !ok {
		return fmt.Errorf("wireguard service not found, interfaceName: %s", interfaceName)
	}

	if err := wg.Stop(); err != nil {
		return errors.Join(errors.New("wireguard manager restart wireguard error"), err)
	}

	if err := wg.Start(); err != nil {
		// 启动失败后移除半初始化实例，让下一轮完整同步重新创建。
		if stopErr := wg.Stop(); stopErr == nil {
			m.services.Delete(interfaceName)
		}
		return errors.Join(errors.New("wireguard manager restart wireguard error"), err)
	}

	return nil
}

func (m *wireGuardManager) Start() {
	m.mu.Lock()
	ctx := m.svcCtx
	m.mu.Unlock()
	<-ctx.Done()
}

func (m *wireGuardManager) Stop() {
	m.StopAllServices()
}
