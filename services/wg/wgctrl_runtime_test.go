package wg

import (
	"net"
	"testing"
	"time"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/pb"
	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"
)

func TestWgtypesDeviceToPB(t *testing.T) {
	priv, _ := wgtypes.GeneratePrivateKey()
	peerKey, _ := wgtypes.GeneratePrivateKey()
	hs := time.Now().Add(-30 * time.Second)
	dev := &wgtypes.Device{
		Name:       "wg0",
		PrivateKey: priv,
		ListenPort: 51820,
		Peers: []wgtypes.Peer{{
			PublicKey:                   peerKey.PublicKey(),
			Endpoint:                    &net.UDPAddr{IP: net.ParseIP("1.2.3.4"), Port: 51820},
			LastHandshakeTime:           hs,
			ReceiveBytes:                100,
			TransmitBytes:               200,
			AllowedIPs:                  []net.IPNet{{IP: net.ParseIP("10.0.0.2"), Mask: net.CIDRMask(32, 32)}},
			PersistentKeepaliveInterval: 20 * time.Second,
		}},
	}
	got := wgtypesDeviceToPB(dev)
	if got.GetInterfaceName() != "wg0" || got.GetListenPort() != 51820 {
		t.Fatalf("device fields: %+v", got)
	}
	if len(got.GetPeers()) != 1 {
		t.Fatal("want 1 peer")
	}
	p := got.GetPeers()[0]
	if p.GetPublicKey() != peerKey.PublicKey().String() ||
		p.GetRxBytes() != 100 || p.GetTxBytes() != 200 ||
		p.GetEndpoint() != "1.2.3.4:51820" ||
		p.GetPersistentKeepaliveInterval() != 20 ||
		p.GetLastHandshakeTimeSec() != uint64(hs.Unix()) {
		t.Fatalf("peer fields: %+v", p)
	}
	// 边界:零值握手时间不映射为负数/垃圾
	dev.Peers[0].LastHandshakeTime = time.Time{}
	if got := wgtypesDeviceToPB(dev); got.GetPeers()[0].GetLastHandshakeTimeSec() != 0 {
		t.Fatal("zero handshake must map to 0")
	}
	// 边界:空 peers
	dev.Peers = nil
	if got := wgtypesDeviceToPB(dev); len(got.GetPeers()) != 0 {
		t.Fatal("no peers expected")
	}
}

// TestFillRuntimeMapsFromDirectory_PeerVirtAddrMapScopedToActivePeers 是发现 2 的回归测试：
// PeerVirtAddrMap 曾经从 peerDirectory（历史累积、故意不清理的 preconnect 底账）构建，导致
// 被 PatchPeers 移除的 peer 永久留在上报里。修复后必须只反映"当前活跃"的 peer 集合（与
// 59bd783 的 embedded 原行为一致），peerDirectory 仍然可以留着历史 peer 用于 PeerConfigMap
// 匹配（那段本就以 info.GetPeers() 为准取交集，不受影响）。
func TestFillRuntimeMapsFromDirectory_PeerVirtAddrMapScopedToActivePeers(t *testing.T) {
	// peerDirectory 里 raw.GetPublicKey() 非空的条目会走 HexPublicKey()（需要合法 wgtypes
	// key），所以这里用真实生成的 key，避免和被测逻辑无关的 panic。
	pkA, pkB, pkC, pkD := GenerateKeys().PublicKeyBase64, GenerateKeys().PublicKeyBase64, GenerateKeys().PublicKeyBase64, GenerateKeys().PublicKeyBase64

	// peerDirectory 同时含有活跃 peer A 与已被 PatchPeers 移除、但仍留在底账里的 peer B。
	peerDirectory := map[uint32]*pb.WireGuardPeerConfig{
		1: {Id: 1, AgentId: "a", PublicKey: pkA, VirtualIp: "10.0.0.1"},
		2: {Id: 2, AgentId: "b", PublicKey: pkB, VirtualIp: "10.0.0.2"},
	}
	// 只有 A 是当前活跃 peer；C 是活跃但没有虚拟地址(应被跳过)。
	activePeers := []*defs.WireGuardPeerConfig{
		{WireGuardPeerConfig: &pb.WireGuardPeerConfig{Id: 1, AgentId: "a", PublicKey: pkA, VirtualIp: "10.0.0.1"}},
		{WireGuardPeerConfig: &pb.WireGuardPeerConfig{Id: 3, AgentId: "c", PublicKey: pkC}},
	}

	info := &pb.WGDeviceRuntimeInfo{}
	fillRuntimeMapsFromDirectory(info, peerDirectory, activePeers, nil)

	if len(info.GetPeerVirtAddrMap()) != 1 {
		t.Fatalf("PeerVirtAddrMap: want 1 entry (only active A), got %+v", info.GetPeerVirtAddrMap())
	}
	if id, ok := info.GetPeerVirtAddrMap()["10.0.0.1"]; !ok || id != 1 {
		t.Fatalf("PeerVirtAddrMap missing active peer A: %+v", info.GetPeerVirtAddrMap())
	}
	if _, ok := info.GetPeerVirtAddrMap()["10.0.0.2"]; ok {
		t.Fatal("PeerVirtAddrMap must not leak removed peer B that only survives in peerDirectory")
	}

	// 边界:活跃集合为空，即使 peerDirectory 非空也不能回退到用 peerDirectory 构建。
	info2 := &pb.WGDeviceRuntimeInfo{}
	fillRuntimeMapsFromDirectory(info2, peerDirectory, nil, nil)
	if len(info2.GetPeerVirtAddrMap()) != 0 {
		t.Fatalf("PeerVirtAddrMap must be empty when there are no active peers, got %+v", info2.GetPeerVirtAddrMap())
	}

	// 边界:活跃 peer 没有 Id，但 Endpoint 带 wireguard_id，应回退取用。
	info3 := &pb.WGDeviceRuntimeInfo{}
	activeWithEndpointID := []*defs.WireGuardPeerConfig{
		{WireGuardPeerConfig: &pb.WireGuardPeerConfig{
			AgentId: "d", PublicKey: pkD, VirtualIp: "10.0.0.4",
			Endpoint: &pb.Endpoint{WireguardId: 4},
		}},
	}
	fillRuntimeMapsFromDirectory(info3, nil, activeWithEndpointID, nil)
	if id, ok := info3.GetPeerVirtAddrMap()["10.0.0.4"]; !ok || id != 4 {
		t.Fatalf("PeerVirtAddrMap should fall back to endpoint.wireguard_id when peer.id is 0: %+v", info3.GetPeerVirtAddrMap())
	}
}

func cfg(c *pb.WireGuardConfig) *defs.WireGuardConfig {
	return &defs.WireGuardConfig{WireGuardConfig: c}
}

// 构造器（validateKernelWGConfig / InitAndValidateWGConfig，helper.go:45/80）会把 MTU==0
// 回填成 defs.DefaultDeviceMTU 并写进存储的 ifce。master 侧持续下发 MTU=0，若把"回填默认"
// 当成配置变化，configNeedsRecreate 每一轮 pull 都判需重建 → 全量重建 wg 设备 → prober 连败
// 计数被清零 → 多跳故障切换永远到不了阈值。MTU 的"生效值"必须归一后再比较：0 等价于默认。
func TestConfigNeedsRecreate_DefaultedMTUNotAChange(t *testing.T) {
	base := func() *pb.WireGuardConfig {
		return &pb.WireGuardConfig{
			Id: 2, InterfaceName: "wg1", PrivateKey: "k", LocalAddress: "10.99.0.2/24",
			ListenPort: 51820, NetworkId: 1, BackendType: defs.WGBackendKernel,
		}
	}

	stored := base()
	stored.InterfaceMtu = defs.DefaultDeviceMTU // 构造器回填后的存储态
	pulled := base()
	pulled.InterfaceMtu = 0 // master 一直下发 0

	if configNeedsRecreate(cfg(stored), cfg(pulled)) {
		t.Fatal("回填默认 MTU 不是真实变化，不应触发重建（这正是每 30s 重建 churn 的根因）")
	}
	if configNeedsRecreate(cfg(pulled), cfg(stored)) {
		t.Fatal("方向对调同理：0 与默认 MTU 必须视为相等")
	}
	// 两侧都是 0：同样不重建
	a, b := base(), base()
	if configNeedsRecreate(cfg(a), cfg(b)) {
		t.Fatal("两侧 MTU 均为 0（未设）不应触发重建")
	}
}

// 真实的 MTU 变化仍必须触发重建。
func TestConfigNeedsRecreate_RealMTUChangeStillRecreates(t *testing.T) {
	base := func() *pb.WireGuardConfig {
		return &pb.WireGuardConfig{
			Id: 2, InterfaceName: "wg1", PrivateKey: "k", LocalAddress: "10.99.0.2/24",
			ListenPort: 51820, NetworkId: 1, BackendType: defs.WGBackendKernel,
		}
	}
	old, newCfg := base(), base()
	old.InterfaceMtu = 1400
	newCfg.InterfaceMtu = 1280 // 管理员真的改了 MTU
	if !configNeedsRecreate(cfg(old), cfg(newCfg)) {
		t.Fatal("真实的 MTU 变化必须触发重建")
	}
	// 默认(0→1400) vs 显式 1280 也应重建
	def := base() // MTU 0 → 生效 1400
	explicit := base()
	explicit.InterfaceMtu = 1280
	if !configNeedsRecreate(cfg(def), cfg(explicit)) {
		t.Fatal("默认生效值(1400)与显式 1280 不同，必须重建")
	}
}

// 其他关键字段的变化不受本次归一影响，仍照常触发重建（回归保护）。
func TestConfigNeedsRecreate_OtherFieldsStillRecreate(t *testing.T) {
	base := func() *pb.WireGuardConfig {
		return &pb.WireGuardConfig{
			Id: 2, InterfaceName: "wg1", PrivateKey: "k", LocalAddress: "10.99.0.2/24",
			ListenPort: 51820, NetworkId: 1, BackendType: defs.WGBackendKernel,
			InterfaceMtu: defs.DefaultDeviceMTU,
		}
	}
	cases := map[string]func(*pb.WireGuardConfig){
		"backend": func(c *pb.WireGuardConfig) { c.BackendType = defs.WGBackendEmbedded },
		"privkey": func(c *pb.WireGuardConfig) { c.PrivateKey = "k2" },
		"laddr":   func(c *pb.WireGuardConfig) { c.LocalAddress = "10.99.0.9/24" },
		"port":    func(c *pb.WireGuardConfig) { c.ListenPort = 51999 },
		"ifname":  func(c *pb.WireGuardConfig) { c.InterfaceName = "wg2" },
		"network": func(c *pb.WireGuardConfig) { c.NetworkId = 2 },
	}
	for name, mut := range cases {
		t.Run(name, func(t *testing.T) {
			old := base()
			newCfg := base()
			mut(newCfg)
			if !configNeedsRecreate(cfg(old), cfg(newCfg)) {
				t.Fatalf("%s 变化必须触发重建", name)
			}
		})
	}
}

// 旧配置 WS 端口存的是 0（跟随 UDP），master 现在写库时回填成 UDP 端口；生效端口没变，不应重建接口。
func TestConfigNeedsRecreate_WSPortFollowingUDPNotAChange(t *testing.T) {
	base := func() *pb.WireGuardConfig {
		return &pb.WireGuardConfig{
			Id: 2, InterfaceName: "wg1", PrivateKey: "k", LocalAddress: "10.99.0.2/24",
			ListenPort: 51820, NetworkId: 1, BackendType: defs.WGBackendKernel,
		}
	}
	legacy, filled := base(), base()
	filled.WsListenPort = 51820
	if configNeedsRecreate(cfg(legacy), cfg(filled)) {
		t.Fatal("WS 端口 0 与等于 UDP 端口的显式值生效相同，不应重建")
	}
	if configNeedsRecreate(cfg(filled), cfg(legacy)) {
		t.Fatal("方向对调同理")
	}

	moved := base()
	moved.WsListenPort = 51821
	if !configNeedsRecreate(cfg(filled), cfg(moved)) {
		t.Fatal("WS 端口真实变化必须重建")
	}
	if !configNeedsRecreate(cfg(legacy), cfg(moved)) {
		t.Fatal("跟随 UDP（0）改成独立端口也是真实变化，必须重建")
	}
}
