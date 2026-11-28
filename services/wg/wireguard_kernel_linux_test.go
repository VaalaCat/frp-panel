//go:build linux

package wg

// 集成测试:需要 root + wireguard 内核模块;普通环境自动 skip,CI 有权限时可跑
import (
	"context"
	"net"
	"os"
	"testing"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/require"
	"github.com/vishvananda/netlink"
	"google.golang.org/protobuf/proto"
)

func requireKernelWG(t *testing.T) {
	t.Helper()
	if os.Geteuid() != 0 {
		t.Skip("requires root/NET_ADMIN for netlink link management")
	}
}

func TestKernelWireGuardStartStop(t *testing.T) {
	requireKernelWG(t)

	const ifaceName = "frpp-test0"
	keys := GenerateKeys()

	cfg := defs.WireGuardConfig{WireGuardConfig: &pb.WireGuardConfig{
		InterfaceName: ifaceName,
		PrivateKey:    keys.PrivateKeyBase64,
		LocalAddress:  "10.99.0.1/24",
		ListenPort:    0,
		BackendType:   defs.WGBackendKernel,
	}}

	logger := logrus.NewEntry(logrus.StandardLogger())
	parent := app.NewContext(context.Background(), nil)

	kwg, err := NewKernelWireGuard(parent, cfg, logger)
	if err != nil {
		t.Fatalf("NewKernelWireGuard: %v", err)
	}

	if err := kwg.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	// 幂等:二次 Start 不应报错
	if err := kwg.Start(); err != nil {
		t.Fatalf("second Start (idempotent) failed: %v", err)
	}

	if _, err := netlink.LinkByName(ifaceName); err != nil {
		t.Fatalf("link %s should exist after Start: %v", ifaceName, err)
	}

	if err := kwg.Stop(); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	// 幂等:二次 Stop 不应报错
	if err := kwg.Stop(); err != nil {
		t.Fatalf("second Stop (idempotent) failed: %v", err)
	}

	if _, err := netlink.LinkByName(ifaceName); err == nil {
		t.Fatalf("link %s should be deleted after Stop", ifaceName)
	}
}

// TestKernelWireGuardStartFailureNoLeak 回归测试(发现 1):createLink 内部
// LinkAdd 成功后、Start() 更后面的步骤失败时,必须回滚已建的链路,不能把失败的部分
// 状态残留在内核里。
//
// 触发方式:原先用格式非法的 LocalAddress 让 createLink 内部 configureLinkAddress
// 失败复现"LinkAdd 已成功但后续步骤失败"。carry-forward A 给 validateKernelWGConfig
// 加了 LocalAddress 必须是合法 CIDR 的构造期校验后,这个格式错误在到达 Start() 之前
// 就会被 NewKernelWireGuard 拒绝(该场景改由下面的 TestNewKernelWireGuardValidatesConfig
// 覆盖，且不需要 root)。这里换成一个构造期校验能通过、但会让 Start() 更靠后的
// configureDeviceWithRetry 失败的触发点:提前占用 ListenPort,使 wgctrl.ConfigureDevice
// 因端口冲突报错,此时 createLink 已经成功(链路已建),用来验证同一个"不能残留"的不变量。
func TestKernelWireGuardStartFailureNoLeak(t *testing.T) {
	requireKernelWG(t)

	udpConn, err := net.ListenUDP("udp", &net.UDPAddr{Port: 0})
	if err != nil {
		t.Fatalf("listen udp to occupy a port: %v", err)
	}
	defer udpConn.Close()
	occupiedPort := udpConn.LocalAddr().(*net.UDPAddr).Port

	const ifaceName = "frpp-test-leak0"
	keys := GenerateKeys()

	cfg := defs.WireGuardConfig{WireGuardConfig: &pb.WireGuardConfig{
		InterfaceName: ifaceName,
		PrivateKey:    keys.PrivateKeyBase64,
		LocalAddress:  "10.99.1.1/24",
		ListenPort:    uint32(occupiedPort),
		BackendType:   defs.WGBackendKernel,
	}}

	logger := logrus.NewEntry(logrus.StandardLogger())
	parent := app.NewContext(context.Background(), nil)

	kwg, err := NewKernelWireGuard(parent, cfg, logger)
	if err != nil {
		t.Fatalf("NewKernelWireGuard: %v", err)
	}

	if err := kwg.Start(); err == nil {
		t.Fatal("Start with an already-occupied ListenPort should fail")
	}

	if _, err := netlink.LinkByName(ifaceName); err == nil {
		t.Fatalf("link %s must not be left behind after failed Start (leak)", ifaceName)
	}
}

// TestNewKernelWireGuardValidatesConfig 覆盖发现 2 与 carry-forward A:kernel 构造器
// 要跑与 embedded 等价的校验(MTU 缺省回填、LocalAddress 必填且是合法 CIDR、PrivateKey
// 非空且可解析),但不像 InitAndValidateWGConfig 那样强制 ListenPort 非零(kernel 后端
// ListenPort==0 是刻意保留的随机端口语义,见既有 TestKernelWireGuardStartStop 用的
// ListenPort: 0)。不需要 root:只测构造,不 Start()。
func TestNewKernelWireGuardValidatesConfig(t *testing.T) {
	logger := logrus.NewEntry(logrus.StandardLogger())
	parent := app.NewContext(context.Background(), nil)

	t.Run("MTU defaults to DefaultDeviceMTU when zero", func(t *testing.T) {
		keys := GenerateKeys()
		cfg := defs.WireGuardConfig{WireGuardConfig: &pb.WireGuardConfig{
			InterfaceName: "frpp-mtu0",
			PrivateKey:    keys.PrivateKeyBase64,
			LocalAddress:  "10.99.2.1/24",
			ListenPort:    0,
			BackendType:   defs.WGBackendKernel,
		}}

		kwg, err := NewKernelWireGuard(parent, cfg, logger)
		if err != nil {
			t.Fatalf("NewKernelWireGuard: %v", err)
		}
		got, err := kwg.GetIfceConfig()
		if err != nil {
			t.Fatalf("GetIfceConfig: %v", err)
		}
		if got.GetInterfaceMtu() != defs.DefaultDeviceMTU {
			t.Fatalf("want default MTU %d, got %d", defs.DefaultDeviceMTU, got.GetInterfaceMtu())
		}
	})

	t.Run("empty LocalAddress is rejected", func(t *testing.T) {
		keys := GenerateKeys()
		cfg := defs.WireGuardConfig{WireGuardConfig: &pb.WireGuardConfig{
			InterfaceName: "frpp-noaddr",
			PrivateKey:    keys.PrivateKeyBase64,
			LocalAddress:  "",
			ListenPort:    0,
			BackendType:   defs.WGBackendKernel,
		}}

		if _, err := NewKernelWireGuard(parent, cfg, logger); err == nil {
			t.Fatal("want error for empty LocalAddress")
		}
	})

	// carry-forward A: LocalAddress 必须是合法 CIDR 格式(fail-fast,不用等到 Start()
	// 里 netlink 报错才发现),对照 InitAndValidateWGConfig 的等价段(helper.go)。
	t.Run("malformed LocalAddress is rejected", func(t *testing.T) {
		keys := GenerateKeys()
		cfg := defs.WireGuardConfig{WireGuardConfig: &pb.WireGuardConfig{
			InterfaceName: "frpp-badaddr",
			PrivateKey:    keys.PrivateKeyBase64,
			LocalAddress:  "not-a-valid-cidr",
			ListenPort:    0,
			BackendType:   defs.WGBackendKernel,
		}}

		if _, err := NewKernelWireGuard(parent, cfg, logger); err == nil {
			t.Fatal("want error for malformed LocalAddress")
		}
	})

	// carry-forward A: PrivateKey 必须非空。
	t.Run("empty PrivateKey is rejected", func(t *testing.T) {
		cfg := defs.WireGuardConfig{WireGuardConfig: &pb.WireGuardConfig{
			InterfaceName: "frpp-nokey",
			PrivateKey:    "",
			LocalAddress:  "10.99.3.1/24",
			ListenPort:    0,
			BackendType:   defs.WGBackendKernel,
		}}

		if _, err := NewKernelWireGuard(parent, cfg, logger); err == nil {
			t.Fatal("want error for empty PrivateKey")
		}
	})

	// carry-forward A: PrivateKey 必须是可解析的 wgtypes key(非法 base64/长度错误都要拒绝)。
	t.Run("malformed PrivateKey is rejected", func(t *testing.T) {
		cfg := defs.WireGuardConfig{WireGuardConfig: &pb.WireGuardConfig{
			InterfaceName: "frpp-badkey",
			PrivateKey:    "not-a-valid-key",
			LocalAddress:  "10.99.4.1/24",
			ListenPort:    0,
			BackendType:   defs.WGBackendKernel,
		}}

		if _, err := NewKernelWireGuard(parent, cfg, logger); err == nil {
			t.Fatal("want error for malformed PrivateKey")
		}
	})
}

func newTestKernelWG(t *testing.T, ifaceName string) app.WireGuard {
	t.Helper()
	requireKernelWG(t)

	keys := GenerateKeys()
	cfg := defs.WireGuardConfig{WireGuardConfig: &pb.WireGuardConfig{
		Id:            1,
		InterfaceName: ifaceName,
		PrivateKey:    keys.PrivateKeyBase64,
		LocalAddress:  "10.99.9.1/24",
		ListenPort:    0,
		BackendType:   defs.WGBackendKernel,
	}}

	logger := logrus.NewEntry(logrus.StandardLogger())
	parent := app.NewContext(context.Background(), nil)

	kwg, err := NewKernelWireGuard(parent, cfg, logger)
	if err != nil {
		t.Fatalf("NewKernelWireGuard: %v", err)
	}
	if err := kwg.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() {
		_ = kwg.Stop()
	})
	return kwg
}

func TestKernelWireGuardPeerLifecycle(t *testing.T) {
	kwg := newTestKernelWG(t, "frpp-peers0")

	peerKeys := GenerateKeys()
	peer1 := &defs.WireGuardPeerConfig{WireGuardPeerConfig: &pb.WireGuardPeerConfig{
		Id:         2,
		AgentId:    "peer1",
		PublicKey:  peerKeys.PublicKeyBase64,
		AllowedIps: []string{"10.99.9.2/32"},
	}}

	if err := kwg.AddPeer(peer1); err != nil {
		t.Fatalf("AddPeer: %v", err)
	}

	got, err := kwg.GetPeer("peer1")
	if err != nil {
		t.Fatalf("GetPeer: %v", err)
	}
	if got.GetPublicKey() != peerKeys.PublicKeyBase64 {
		t.Fatalf("GetPeer public key mismatch: got=%s want=%s", got.GetPublicKey(), peerKeys.PublicKeyBase64)
	}

	peers, err := kwg.ListPeers()
	if err != nil {
		t.Fatalf("ListPeers: %v", err)
	}
	if len(peers) != 1 {
		t.Fatalf("ListPeers: want 1, got %d", len(peers))
	}

	info, err := kwg.GetWGRuntimeInfo()
	if err != nil {
		t.Fatalf("GetWGRuntimeInfo: %v", err)
	}
	if len(info.GetPeers()) != 1 {
		t.Fatalf("runtime info peers: want 1, got %d", len(info.GetPeers()))
	}
	if info.GetPeers()[0].GetAgentId() != "peer1" {
		t.Fatalf("runtime info peer AgentId not filled: %+v", info.GetPeers()[0])
	}
	if cfg, ok := info.GetPeerConfigMap()[info.GetPeers()[0].GetPublicKey()]; !ok || cfg.GetAgentId() != "peer1" {
		t.Fatalf("PeerConfigMap not filled for peer1: %+v", info.GetPeerConfigMap())
	}

	// UpdatePeer: 追加一条 AllowedIPs
	peer1Updated := &defs.WireGuardPeerConfig{WireGuardPeerConfig: &pb.WireGuardPeerConfig{
		Id:         2,
		AgentId:    "peer1",
		PublicKey:  peerKeys.PublicKeyBase64,
		AllowedIps: []string{"10.99.9.2/32", "10.99.9.20/32"},
	}}
	if err := kwg.UpdatePeer(peer1Updated); err != nil {
		t.Fatalf("UpdatePeer: %v", err)
	}
	got, err = kwg.GetPeer("peer1")
	if err != nil {
		t.Fatalf("GetPeer after update: %v", err)
	}
	if len(got.GetAllowedIps()) != 2 {
		t.Fatalf("UpdatePeer allowed ips not applied: %+v", got.GetAllowedIps())
	}

	// PatchPeers: 用 peer2 替换 peer1，校验 diff 响应与设备状态收敛
	peer2Keys := GenerateKeys()
	peer2 := &defs.WireGuardPeerConfig{WireGuardPeerConfig: &pb.WireGuardPeerConfig{
		Id:         3,
		AgentId:    "peer2",
		PublicKey:  peer2Keys.PublicKeyBase64,
		AllowedIps: []string{"10.99.9.3/32"},
	}}
	diff, err := kwg.PatchPeers([]*defs.WireGuardPeerConfig{peer2})
	if err != nil {
		t.Fatalf("PatchPeers: %v", err)
	}
	if len(diff.AddPeers) != 1 || diff.AddPeers[0].GetAgentId() != "peer2" {
		t.Fatalf("PatchPeers AddPeers: %+v", diff.AddPeers)
	}
	if len(diff.RemovePeers) != 1 || diff.RemovePeers[0].GetAgentId() != "peer1" {
		t.Fatalf("PatchPeers RemovePeers: %+v", diff.RemovePeers)
	}

	peers, err = kwg.ListPeers()
	if err != nil {
		t.Fatalf("ListPeers after patch: %v", err)
	}
	if len(peers) != 1 || peers[0].GetAgentId() != "peer2" {
		t.Fatalf("ListPeers after patch: %+v", peers)
	}

	// RemovePeer
	if err := kwg.RemovePeer("peer2"); err != nil {
		t.Fatalf("RemovePeer: %v", err)
	}
	if _, err := kwg.GetPeer("peer2"); err == nil {
		t.Fatal("GetPeer after RemovePeer should fail")
	}
	if err := kwg.RemovePeer("peer2"); err == nil {
		t.Fatal("RemovePeer on missing peer should fail")
	}
}

func TestKernelWireGuardUpdateAdjsPreconnect(t *testing.T) {
	kwg := newTestKernelWG(t, "frpp-adjs0")

	peerKeys := GenerateKeys()
	// PatchPeers 一个 peer 进 peerDirectory（AllowedIPs 非空，作为“已知 peer 基础信息”）
	peer := &defs.WireGuardPeerConfig{WireGuardPeerConfig: &pb.WireGuardPeerConfig{
		Id:         2,
		AgentId:    "peer1",
		PublicKey:  peerKeys.PublicKeyBase64,
		AllowedIps: []string{"10.99.9.2/32"},
		Endpoint:   &pb.Endpoint{Host: "127.0.0.1", Port: 51999, Type: "udp"},
	}}
	if _, err := kwg.PatchPeers([]*defs.WireGuardPeerConfig{peer}); err != nil {
		t.Fatalf("PatchPeers seed: %v", err)
	}

	// 现在把 peer1 从 desired 列表移除，但通过 adjs 声明它仍然“可直连”：
	// UpdateAdjs 应该把它补齐为一个 AllowedIPs 为空的常驻 peer。
	if _, err := kwg.PatchPeers(nil); err != nil {
		t.Fatalf("PatchPeers clear: %v", err)
	}
	if peers, _ := kwg.ListPeers(); len(peers) != 0 {
		t.Fatalf("expected peers cleared before UpdateAdjs, got %+v", peers)
	}

	adjs := map[uint32]*pb.WireGuardLinks{
		1: {Links: []*pb.WireGuardLink{{ToWireguardId: 2}}},
	}
	if err := kwg.UpdateAdjs(adjs); err != nil {
		t.Fatalf("UpdateAdjs: %v", err)
	}

	peers, err := kwg.ListPeers()
	if err != nil {
		t.Fatalf("ListPeers after UpdateAdjs: %v", err)
	}
	if len(peers) != 1 || peers[0].GetAgentId() != "peer1" {
		t.Fatalf("expected peer1 preconnected after UpdateAdjs, got %+v", peers)
	}
	if len(peers[0].GetAllowedIps()) != 0 {
		t.Fatalf("preconnected peer must have empty AllowedIPs, got %v", peers[0].GetAllowedIps())
	}

	// 拓扑变化：peer1 不再可直连（但本节点仍有其他 adj，与"完全没有 adjs 信息"区分开——
	// 后者按 ensureConnectablePeersLocked/connectablePeerIDsFromAdj 的既有语义是保守
	// 不清理的，只有"有 adjs 但这个 peer 不在其中"才会触发清理）。
	adjsWithoutPeer1 := map[uint32]*pb.WireGuardLinks{
		1: {Links: []*pb.WireGuardLink{{ToWireguardId: 99}}},
	}
	if err := kwg.UpdateAdjs(adjsWithoutPeer1); err != nil {
		t.Fatalf("UpdateAdjs clear: %v", err)
	}
	peers, err = kwg.ListPeers()
	if err != nil {
		t.Fatalf("ListPeers after UpdateAdjs clear: %v", err)
	}
	if len(peers) != 0 {
		t.Fatalf("expected stale preconnect peer removed, got %+v", peers)
	}
}

func TestUpdatePeer_DoesNotReplaceSiblingOnSameAgent(t *testing.T) {
	for _, backend := range []string{defs.WGBackendEmbedded, defs.WGBackendKernel} {
		t.Run(backend, func(t *testing.T) {
			var svc app.WireGuard
			if backend == defs.WGBackendKernel {
				svc = newTestKernelWG(t, "frpp-siblings")
			} else {
				listener, err := net.ListenPacket("udp", "127.0.0.1:0")
				require.NoError(t, err)
				port := uint32(listener.LocalAddr().(*net.UDPAddr).Port)
				listener.Close()
				manager := NewWireGuardManager(app.NewApp())
				t.Cleanup(func() { manager.StopAllServices() })
				svc, err = manager.CreateService(&defs.WireGuardConfig{WireGuardConfig: &pb.WireGuardConfig{Id: 1, NetworkId: 1, AgentId: "source", InterfaceName: "wg-siblings", ListenPort: port, LocalAddress: "10.244.0.1/24", PrivateKey: GenerateKeys().PrivateKeyBase64, UseGvisorNet: true}})
				require.NoError(t, err)
				require.NoError(t, manager.StartService("wg-siblings"))
			}
			first := &defs.WireGuardPeerConfig{WireGuardPeerConfig: &pb.WireGuardPeerConfig{Id: 2, AgentId: "same-agent", PublicKey: GenerateKeys().PublicKeyBase64, AllowedIps: []string{"10.244.0.2/32"}}}
			second := &defs.WireGuardPeerConfig{WireGuardPeerConfig: &pb.WireGuardPeerConfig{Id: 3, AgentId: "same-agent", PublicKey: GenerateKeys().PublicKeyBase64, AllowedIps: []string{"10.244.0.3/32"}}}
			require.NoError(t, svc.AddPeer(first))
			require.NoError(t, svc.AddPeer(second))
			updated := &defs.WireGuardPeerConfig{WireGuardPeerConfig: proto.Clone(second.WireGuardPeerConfig).(*pb.WireGuardPeerConfig)}
			updated.AllowedIps = []string{"10.244.0.3/32", "10.244.1.0/24"}
			require.NoError(t, svc.UpdatePeer(updated))
			peers, err := svc.ListPeers()
			require.NoError(t, err)
			require.Len(t, peers, 2)
			byKey := map[string]*defs.WireGuardPeerConfig{}
			for _, p := range peers {
				byKey[p.GetPublicKey()] = p
			}
			require.Contains(t, byKey, first.GetPublicKey())
			require.Equal(t, first.AllowedIps, byKey[first.GetPublicKey()].AllowedIps)
			require.Equal(t, updated.AllowedIps, byKey[second.GetPublicKey()].AllowedIps)
		})
	}
}
