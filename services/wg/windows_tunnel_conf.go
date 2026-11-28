package wg

import (
	"fmt"
	"strings"

	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"

	"github.com/VaalaCat/frp-panel/defs"
)

// buildWindowsTunnelConf 渲染 wireguard.exe /installtunnelservice 用的接口 conf。
// 只含 [Interface](地址/MTU/DNS 由 WireGuard for Windows 服务按 conf 应用);
// peers 不写入 conf,由 wgctrl 经命名管道动态管理(与 Linux 路径一致)。
func buildWindowsTunnelConf(ifce *defs.WireGuardConfig) (string, error) {
	if _, err := wgtypes.ParseKey(ifce.GetPrivateKey()); err != nil {
		return "", fmt.Errorf("invalid private key: %w", err)
	}
	var b strings.Builder
	b.WriteString("[Interface]\n")
	fmt.Fprintf(&b, "PrivateKey = %s\n", ifce.GetPrivateKey())
	fmt.Fprintf(&b, "Address = %s\n", ifce.GetLocalAddress())
	if p := ifce.GetListenPort(); p > 0 {
		fmt.Fprintf(&b, "ListenPort = %d\n", p)
	}
	if mtu := ifce.GetInterfaceMtu(); mtu > 0 {
		fmt.Fprintf(&b, "MTU = %d\n", mtu)
	}
	if dns := ifce.GetDnsServers(); len(dns) > 0 {
		fmt.Fprintf(&b, "DNS = %s\n", strings.Join(dns, ", "))
	}
	return b.String(), nil
}
