package wg

import (
	"errors"
	"net"
	"strconv"
	"sync"
	"testing"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/utils"
)

// fakeRestartWireGuard 是 app.WireGuard 的最小假实现，只有 Start/Stop 可控——
// RestartService（wireguard_manager.go）只调用这两个方法，其余方法给出安全的空实现即可
// 满足接口。
type fakeRestartWireGuard struct {
	startErr error
	stopErr  error

	startCalls int
	stopCalls  int
}

func (f *fakeRestartWireGuard) Start() error { f.startCalls++; return f.startErr }
func (f *fakeRestartWireGuard) Stop() error  { f.stopCalls++; return f.stopErr }

func (f *fakeRestartWireGuard) AddPeer(*defs.WireGuardPeerConfig) error { return nil }
func (f *fakeRestartWireGuard) RemovePeer(string) error                 { return nil }
func (f *fakeRestartWireGuard) GetPeer(string) (*defs.WireGuardPeerConfig, error) {
	return nil, nil
}
func (f *fakeRestartWireGuard) UpdatePeer(*defs.WireGuardPeerConfig) error { return nil }
func (f *fakeRestartWireGuard) ListPeers() ([]*defs.WireGuardPeerConfig, error) {
	return nil, nil
}
func (f *fakeRestartWireGuard) PatchPeers([]*defs.WireGuardPeerConfig) (*app.WireGuardDiffPeersResponse, error) {
	return nil, nil
}
func (f *fakeRestartWireGuard) GetIfceConfig() (*defs.WireGuardConfig, error) { return nil, nil }
func (f *fakeRestartWireGuard) GetBaseIfceConfig() *defs.WireGuardConfig      { return nil }
func (f *fakeRestartWireGuard) NeedRecreate(*defs.WireGuardConfig) bool       { return false }
func (f *fakeRestartWireGuard) GenWGConfig() (string, error)                  { return "", nil }
func (f *fakeRestartWireGuard) GetWGRuntimeInfo() (*pb.WGDeviceRuntimeInfo, error) {
	return nil, nil
}
func (f *fakeRestartWireGuard) UpdateAdjs(map[uint32]*pb.WireGuardLinks) error { return nil }

var _ app.WireGuard = (*fakeRestartWireGuard)(nil)

func newTestManager() *wireGuardManager {
	return &wireGuardManager{services: &utils.SyncMap[string, app.WireGuard]{}}
}

// N4 回归：RestartService 里 wg.Start() 失败时，此前只 return error，把已 Stop（wgDevice
// 已清空）的残留对象继续留在 m.services。生产入口 RestartWireGuard RPC 走的就是这条路径：
// 此后每轮 pull 的 GetService 都会命中这个残留对象、NeedRecreate 判 false（配置未变）→
// syncExistingWireGuard → PatchPeers 被 nil 守卫挡下报错——接口永远不会被真正重建，只会
// 一直被 patch（问题 5 明确禁止的终态）。修复：Start 失败时把服务从 manager 移除，下一轮
// pull 的 GetService 会 miss，从而重新 CreateService+Start 走干净的重建路径。
func TestRestartService_StartFailureRemovesService(t *testing.T) {
	m := newTestManager()
	fake := &fakeRestartWireGuard{startErr: errors.New("boom")}
	m.services.Store("wg0", fake)

	if err := m.RestartService("wg0"); err == nil {
		t.Fatal("expected error when Start fails")
	}

	if _, ok := m.GetService("wg0"); ok {
		t.Fatal("expected service to be removed from manager after failed restart, so the next pull recreates it cleanly")
	}
	// RestartService 自己调一次 Stop，RemoveService 清理时又调一次——对已停对象是安全 no-op。
	if fake.stopCalls != 2 {
		t.Fatalf("expected Stop to be called twice (RestartService + RemoveService cleanup), got %d", fake.stopCalls)
	}
	if fake.startCalls != 1 {
		t.Fatalf("expected Start to be called once, got %d", fake.startCalls)
	}
}

// 成功路径：Start 成功时服务应保留在 manager 里（不能误删健康的服务）。
func TestRestartService_SuccessKeepsService(t *testing.T) {
	m := newTestManager()
	fake := &fakeRestartWireGuard{}
	m.services.Store("wg0", fake)

	if err := m.RestartService("wg0"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if _, ok := m.GetService("wg0"); !ok {
		t.Fatal("expected service to remain registered after a successful restart")
	}
}

// 边界：未知接口名直接报错，不 panic、不影响其他服务。
func TestRestartService_UnknownInterfaceReturnsError(t *testing.T) {
	m := newTestManager()
	if err := m.RestartService("does-not-exist"); err == nil {
		t.Fatal("expected error for unknown interface")
	}
}

// 边界：Stop 失败时（RestartService 的第一步）不应该继续调用 Start，也不应该移除服务——
// Stop 失败通常意味着清理不完整，贸然移除可能丢失还需要人工介入的状态；这与 N4 修复的
// "Start 失败后必须移除" 是两条不同的路径，保持既有行为不变（behavior change 之外）。
func TestRestartService_StopFailureDoesNotRemoveService(t *testing.T) {
	m := newTestManager()
	fake := &fakeRestartWireGuard{stopErr: errors.New("stop boom")}
	m.services.Store("wg0", fake)

	if err := m.RestartService("wg0"); err == nil {
		t.Fatal("expected error when Stop fails")
	}
	if _, ok := m.GetService("wg0"); !ok {
		t.Fatal("expected service to remain registered when Stop itself fails")
	}
	if fake.startCalls != 0 {
		t.Fatalf("Start must not be called after Stop failed, got %d calls", fake.startCalls)
	}
}

func TestCreateService_DuplicateDoesNotReplaceService(t *testing.T) {
	manager := NewWireGuardManager(app.NewApp())
	t.Cleanup(func() { manager.StopAllServices() })
	cfg := &defs.WireGuardConfig{WireGuardConfig: &pb.WireGuardConfig{AgentId: "agent", InterfaceName: "wg0", ListenPort: 51820, LocalAddress: "10.244.0.1/24", PrivateKey: GenerateKeys().PrivateKeyBase64, UseGvisorNet: true}}
	original, err := manager.CreateService(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := manager.CreateService(cfg); err == nil {
		t.Fatal("duplicate creation must not replace the existing service")
	}
	got, found := manager.GetService("wg0")
	if !found || got != original {
		t.Fatal("manager lost the original service")
	}
	if errs := manager.StopAllServices(); len(errs) != 0 {
		t.Fatal(errs)
	}
	if len(manager.GetAllServices()) != 0 {
		t.Fatal("stopped services remain registered")
	}
}

// 直接事件与完整同步并发创建时，manager 仍只持有一个实例；停止后释放真实监听端口。
func TestWireGuardManagerConcurrentCreateAndStop(t *testing.T) {
	listener, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := uint32(listener.LocalAddr().(*net.UDPAddr).Port)
	listener.Close()
	manager := NewWireGuardManager(app.NewApp())
	t.Cleanup(func() { manager.StopAllServices() })
	cfg := &defs.WireGuardConfig{WireGuardConfig: &pb.WireGuardConfig{Id: 1, NetworkId: 1, AgentId: "agent", InterfaceName: "wg-concurrent", ListenPort: port, LocalAddress: "10.244.0.1/24", PrivateKey: GenerateKeys().PrivateKeyBase64, UseGvisorNet: true}}
	var tasks sync.WaitGroup
	for range 8 {
		tasks.Add(1)
		go func() {
			defer tasks.Done()
			if _, err := manager.CreateService(cfg); err == nil {
				_ = manager.StartService(cfg.GetInterfaceName())
			}
		}()
	}
	tasks.Wait()
	if len(manager.GetAllServices()) != 1 {
		t.Fatal("expected exactly one service")
	}
	for range 8 {
		tasks.Add(1)
		go func() { defer tasks.Done(); _ = manager.StartService(cfg.GetInterfaceName()) }()
	}
	manager.StopAllServices()
	tasks.Wait()
	if len(manager.GetAllServices()) != 0 {
		t.Fatal("stop must remove service")
	}
	listener, err = net.ListenPacket("udp", net.JoinHostPort("0.0.0.0", strconv.Itoa(int(port))))
	if err != nil {
		t.Fatal("stale start retained listen port: ", err)
	}
	listener.Close()
}
