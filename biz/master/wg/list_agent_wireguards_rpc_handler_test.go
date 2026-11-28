package wg

import (
	"fmt"
	"testing"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/samber/lo"
	"github.com/sirupsen/logrus"
	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"
	"gorm.io/gorm"
)

// wgPreconnectNode 构造一个可通过 AsBasePeerConfig 的最小 WireGuard 节点（拥有效私钥/本地地址），
// 供 fillConnectablePeersAsPreconnect 的测试复用。
func wgPreconnectNode(t *testing.T, id uint, backend, member string, eps ...*models.Endpoint) *models.WireGuard {
	t.Helper()
	priv, err := wgtypes.GeneratePrivateKey()
	if err != nil {
		t.Fatalf("generate private key: %v", err)
	}
	return &models.WireGuard{
		Model: gorm.Model{ID: id},
		WireGuardEntity: &models.WireGuardEntity{
			Name:         fmt.Sprintf("n%d", id),
			AgentID:      lo.ToPtr(fmt.Sprintf("c%d", id)),
			BackendType:  backend,
			MemberKind:   member,
			PrivateKey:   priv.String(),
			LocalAddress: fmt.Sprintf("10.0.0.%d/32", id),
		},
		AdvertisedEndpoints: eps,
	}
}

func preconnectWsEP(host string) *models.Endpoint {
	return &models.Endpoint{EndpointEntity: &models.EndpointEntity{Host: host, Port: 443, Type: "ws", Uri: "ws://" + host + ":443/x"}}
}

// TestFillConnectablePeersAsPreconnect_ClearsEndpointWhenCapabilityDisjoint 锁定
// agent_list_wireguards.go 里的防御行（`if specifiedEndpoint == nil { base.Endpoint = nil }`）：
// 去掉它，remote.AsBasePeerConfig(nil) 会内部 fallback 到 remote.AdvertisedEndpoints[0]（ws），
// 把一个 kernel 节点无法使用的 ws endpoint 错误下发为它的 preconnect peer endpoint，
// 绕过 wgsvc.PickPeerEndpoint 的传输能力过滤(spec §4.3)。
func TestFillConnectablePeersAsPreconnect_ClearsEndpointWhenCapabilityDisjoint(t *testing.T) {
	kern := wgPreconnectNode(t, 1, defs.WGBackendKernel, defs.WGMemberManaged)
	wsOnly := wgPreconnectNode(t, 2, "", defs.WGMemberManaged, preconnectWsEP("w"))

	idToWg := map[uint32]*models.WireGuard{1: kern, 2: wsOnly}

	r := &pb.WireGuardConfig{
		Id: 1,
		Adjs: map[uint32]*pb.WireGuardLinks{
			1: {Links: []*pb.WireGuardLink{
				{ToWireguardId: 2, Active: true, DialMode: pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_ACTIVE}, // 无显式 to_endpoint：走 PickPeerEndpoint 推断
			}},
		},
	}

	log := logrus.NewEntry(logrus.New())
	fillConnectablePeersAsPreconnect(r, 1, idToWg, log)

	if len(r.Peers) != 1 {
		t.Fatalf("want 1 preconnect peer, got %d: %+v", len(r.Peers), r.Peers)
	}
	if got := r.Peers[0].GetEndpoint(); got != nil {
		t.Fatalf("kernel node1's preconnect peer for ws-only node2 must have nil endpoint (capability disjoint), got %+v", got)
	}
}

// TestFillConnectablePeersAsPreconnect_KeepsUsableEndpoint 边界对照：能力兼容时（两端都是
// embedded），推断出的 endpoint 必须原样下发，防止上面的防御修复误伤正常路径。
func TestFillConnectablePeersAsPreconnect_KeepsUsableEndpoint(t *testing.T) {
	embA := wgPreconnectNode(t, 1, "", defs.WGMemberManaged)
	embB := wgPreconnectNode(t, 2, "", defs.WGMemberManaged, preconnectWsEP("w"))

	idToWg := map[uint32]*models.WireGuard{1: embA, 2: embB}

	r := &pb.WireGuardConfig{
		Id: 1,
		Adjs: map[uint32]*pb.WireGuardLinks{
			1: {Links: []*pb.WireGuardLink{
				{ToWireguardId: 2, Active: true, DialMode: pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_ACTIVE},
			}},
		},
	}

	log := logrus.NewEntry(logrus.New())
	fillConnectablePeersAsPreconnect(r, 1, idToWg, log)

	if len(r.Peers) != 1 {
		t.Fatalf("want 1 preconnect peer, got %d: %+v", len(r.Peers), r.Peers)
	}
	if got := r.Peers[0].GetEndpoint(); got == nil || got.GetType() != "ws" {
		t.Fatalf("embedded pair must keep the usable ws endpoint, got %+v", got)
	}
}

func TestFillConnectablePeersAsPreconnect_PassiveNeverFallsBackToEndpoint(t *testing.T) {
	embA := wgPreconnectNode(t, 1, "", defs.WGMemberManaged)
	embB := wgPreconnectNode(t, 2, "", defs.WGMemberManaged, preconnectWsEP("w"))
	r := &pb.WireGuardConfig{
		Id: 1,
		Adjs: map[uint32]*pb.WireGuardLinks{
			1: {Links: []*pb.WireGuardLink{{
				ToWireguardId: 2,
				Active:        true,
				DialMode:      pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_PASSIVE,
			}}},
		},
	}

	fillConnectablePeersAsPreconnect(r, 1, map[uint32]*models.WireGuard{1: embA, 2: embB}, logrus.NewEntry(logrus.New()))

	if len(r.Peers) != 1 {
		t.Fatalf("PASSIVE adjacency must still create a preconnect peer, got %+v", r.Peers)
	}
	if endpoint := r.Peers[0].GetEndpoint(); endpoint != nil {
		t.Fatalf("PASSIVE adjacency must not dial advertised endpoint, got %+v", endpoint)
	}
}

// TestFillConnectablePeersAsPreconnect_NoAdjacency 边界：localID 在 Adjs 中没有条目时直接返回，
// 不 panic、不追加任何 peer。
func TestFillConnectablePeersAsPreconnect_NoAdjacency(t *testing.T) {
	kern := wgPreconnectNode(t, 1, defs.WGBackendKernel, defs.WGMemberManaged)
	idToWg := map[uint32]*models.WireGuard{1: kern}

	r := &pb.WireGuardConfig{Id: 1}
	log := logrus.NewEntry(logrus.New())
	fillConnectablePeersAsPreconnect(r, 1, idToWg, log)

	if len(r.Peers) != 0 {
		t.Fatalf("want 0 peers when no adjacency entry exists, got %d", len(r.Peers))
	}
}
