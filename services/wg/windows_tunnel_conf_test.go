package wg

import (
	"strings"
	"testing"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/pb"
	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"
)

func TestBuildWindowsTunnelConf(t *testing.T) {
	priv, _ := wgtypes.GeneratePrivateKey()
	base := &defs.WireGuardConfig{WireGuardConfig: &pb.WireGuardConfig{
		InterfaceName: "frpp0",
		PrivateKey:    priv.String(),
		LocalAddress:  "10.0.0.5/24",
		ListenPort:    51820,
		InterfaceMtu:  1400,
		DnsServers:    []string{"1.1.1.1"},
	}}
	conf, err := buildWindowsTunnelConf(base)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"[Interface]",
		"PrivateKey = " + priv.String(),
		"Address = 10.0.0.5/24",
		"ListenPort = 51820",
		"MTU = 1400",
		"DNS = 1.1.1.1",
	} {
		if !strings.Contains(conf, want) {
			t.Fatalf("conf missing %q:\n%s", want, conf)
		}
	}
	if strings.Contains(conf, "[Peer]") {
		t.Fatal("peers are managed dynamically via wgctrl; conf must not contain [Peer]")
	}

	// 边界:无 DNS/MTU=0/ListenPort=0 时省略对应行
	base.DnsServers = nil
	base.InterfaceMtu = 0
	base.ListenPort = 0
	conf, _ = buildWindowsTunnelConf(base)
	if strings.Contains(conf, "DNS =") || strings.Contains(conf, "MTU =") || strings.Contains(conf, "ListenPort =") {
		t.Fatalf("optional lines must be omitted:\n%s", conf)
	}

	// 失败:私钥非法
	base.PrivateKey = "bad"
	if _, err := buildWindowsTunnelConf(base); err == nil {
		t.Fatal("want error on invalid private key")
	}
}
