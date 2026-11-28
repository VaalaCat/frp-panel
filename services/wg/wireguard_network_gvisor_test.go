//go:build !windows

package wg

import (
	"net/netip"
	"testing"

	"github.com/sirupsen/logrus"
	"golang.zx2c4.com/wireguard/tun/netstack"
	"gvisor.dev/gvisor/pkg/tcpip"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/pb"
)

// 纯函数：多 peer/多 AllowedIP → 正确条数。
func TestBuildGvisorRoutes_MultiplePeers(t *testing.T) {
	peers := []*pb.WireGuardPeerConfig{
		{AllowedIps: []string{"10.0.0.2/32", "192.168.1.0/24"}},
		{AllowedIps: []string{"10.0.0.3/32"}},
	}
	if got := buildGvisorRoutes(peers, 1); len(got) != 3 {
		t.Fatalf("want 3 routes, got %d", len(got))
	}
}

// 边界：重复 CIDR 去重 + 非法 CIDR 跳过。
func TestBuildGvisorRoutes_DedupAndSkipInvalid(t *testing.T) {
	peers := []*pb.WireGuardPeerConfig{
		{AllowedIps: []string{"10.0.0.2/32", "10.0.0.2/32", "not-a-cidr"}},
	}
	if got := buildGvisorRoutes(peers, 1); len(got) != 1 {
		t.Fatalf("want 1 (dedup + skip invalid), got %d", len(got))
	}
}

// 边界：空输入 → 空表。
func TestBuildGvisorRoutes_Empty(t *testing.T) {
	if got := buildGvisorRoutes(nil, 1); len(got) != 0 {
		t.Fatalf("want 0, got %d", len(got))
	}
}

// 核心缺陷：peer AllowedIPs 变更后 syncGvisorRoutesLocked 必须刷新 netstack 路由表
// （旧路由消失、新路由出现）。用户态 CreateNetTUN 构造真实 gvisorNet，免 root。
func TestSyncGvisorRoutes_RefreshOnPeerChange(t *testing.T) {
	_, gnet, err := netstack.CreateNetTUN([]netip.Addr{netip.MustParseAddr("10.0.0.1")}, nil, 1420)
	if err != nil {
		t.Fatal(err)
	}
	w := &wireGuard{
		useGvisorNet: true,
		gvisorNet:    gnet,
		svcLogger:    logrus.NewEntry(logrus.New()),
		ifce: &defs.WireGuardConfig{WireGuardConfig: &pb.WireGuardConfig{
			Peers: []*pb.WireGuardPeerConfig{{AllowedIps: []string{"10.0.0.2/32"}}},
		}},
	}

	if err := w.syncGvisorRoutesLocked(); err != nil {
		t.Fatal(err)
	}
	st, err := w.gvisorStackLocked()
	if err != nil {
		t.Fatal(err)
	}
	if got := len(st.GetRouteTable()); got != 1 {
		t.Fatalf("want 1 route initially, got %d", got)
	}

	// peer 变更：换成完全不同的 AllowedIPs
	w.ifce.Peers = []*pb.WireGuardPeerConfig{{AllowedIps: []string{"10.0.0.9/32", "192.168.5.0/24"}}}
	if err := w.syncGvisorRoutesLocked(); err != nil {
		t.Fatal(err)
	}
	rt := st.GetRouteTable()
	if len(rt) != 2 {
		t.Fatalf("want 2 routes after change, got %d", len(rt))
	}
	stale := tcpip.AddrFromSlice(netip.MustParseAddr("10.0.0.2").AsSlice())
	for _, r := range rt {
		if r.Destination.ID() == stale {
			t.Fatal("stale route 10.0.0.2/32 must be gone after refresh")
		}
	}
}
