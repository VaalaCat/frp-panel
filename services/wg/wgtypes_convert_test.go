package wg

import (
	"testing"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/pb"
	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"
)

func testPeerPB(t *testing.T) (*defs.WireGuardPeerConfig, wgtypes.Key) {
	t.Helper()
	priv, _ := wgtypes.GeneratePrivateKey()
	return &defs.WireGuardPeerConfig{WireGuardPeerConfig: &pb.WireGuardPeerConfig{
		Id:                  7,
		AgentId:             "c7",
		PublicKey:           priv.PublicKey().String(),
		AllowedIps:          []string{"10.0.0.7/32", "192.168.1.0/24"},
		PersistentKeepalive: 20,
		Endpoint:            &pb.Endpoint{Host: "127.0.0.1", Port: 51820, Type: "udp"},
	}}, priv.PublicKey()
}

func TestPeerToWgtypesConfig(t *testing.T) {
	t.Run("full peer", func(t *testing.T) {
		peer, pub := testPeerPB(t)
		got, err := peerToWgtypesConfig(peer, true)
		if err != nil {
			t.Fatal(err)
		}
		if got.PublicKey != pub || !got.ReplaceAllowedIPs || len(got.AllowedIPs) != 2 ||
			got.Endpoint == nil || got.Endpoint.Port != 51820 ||
			got.PersistentKeepaliveInterval == nil || *got.PersistentKeepaliveInterval != 20e9 {
			t.Fatalf("bad conversion: %+v", got)
		}
	})
	t.Run("ws endpoint dropped with error flag", func(t *testing.T) {
		peer, _ := testPeerPB(t)
		peer.Endpoint = &pb.Endpoint{Host: "x", Port: 443, Type: "ws", Uri: "ws://x/y"}
		got, err := peerToWgtypesConfig(peer, true)
		if err != nil {
			t.Fatal(err) // 防御:不报错但丢弃 endpoint(master 侧选路本应拦住,spec §4.2)
		}
		if got.Endpoint != nil {
			t.Fatal("ws endpoint must not be handed to kernel wireguard")
		}
	})
	t.Run("bad allowed ip errors", func(t *testing.T) {
		peer, _ := testPeerPB(t)
		peer.AllowedIps = []string{"garbage"}
		if _, err := peerToWgtypesConfig(peer, true); err == nil {
			t.Fatal("want error on malformed allowed ip")
		}
	})
	t.Run("ws endpoint dropped via uri only (empty type)", func(t *testing.T) {
		// finding 3: Type 为空但 Uri 是 ws(s):// 的 endpoint 也必须按 ws 处理丢弃,
		// 与 node_capability.go 的 endpointTransportName 口径保持一致。
		// Host 用字面量 IP 避免 net.ResolveUDPAddr 触发真实 DNS 查询导致测试环境相关的不确定性。
		peer, _ := testPeerPB(t)
		peer.Endpoint = &pb.Endpoint{Host: "192.0.2.1", Port: 443, Type: "", Uri: "ws://x/y"}
		got, err := peerToWgtypesConfig(peer, true)
		if err != nil {
			t.Fatal(err)
		}
		if got.Endpoint != nil {
			t.Fatal("ws endpoint (uri-only, empty type) must not be handed to kernel wireguard")
		}
	})
}
