package wg

import (
	"fmt"
	"net"
	"net/netip"
	"time"

	"github.com/VaalaCat/frp-panel/defs"
	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"
)

// peerToWgtypesConfig 把面板 peer 配置转为 wgctrl 的 PeerConfig。
// ws endpoint 到达 kernel 节点属于上游配置错误(master 选路应已过滤,spec §4.3):
// 防御性丢弃 endpoint(peer 保留,等对端主动连入),不让整次配置失败。
func peerToWgtypesConfig(peer *defs.WireGuardPeerConfig, replaceAllowedIPs bool) (wgtypes.PeerConfig, error) {
	pub, err := wgtypes.ParseKey(peer.GetPublicKey())
	if err != nil {
		return wgtypes.PeerConfig{}, fmt.Errorf("parse peer public key: %w", err)
	}
	cfg := wgtypes.PeerConfig{
		PublicKey:         pub,
		ReplaceAllowedIPs: replaceAllowedIPs,
	}
	for _, cidr := range peer.GetAllowedIps() {
		p, err := netip.ParsePrefix(cidr)
		if err != nil {
			return wgtypes.PeerConfig{}, fmt.Errorf("parse allowed ip %q: %w", cidr, err)
		}
		cfg.AllowedIPs = append(cfg.AllowedIPs, net.IPNet{
			IP:   p.Addr().AsSlice(),
			Mask: net.CIDRMask(p.Bits(), p.Addr().BitLen()),
		})
	}
	if ka := peer.GetPersistentKeepalive(); ka > 0 {
		d := time.Duration(ka) * time.Second
		cfg.PersistentKeepaliveInterval = &d
	}
	if psk := peer.GetParsedPresharedKey(); psk != nil {
		cfg.PresharedKey = psk
	}
	if ep := peer.GetEndpoint(); ep != nil {
		if transportNameOf(ep.GetType(), ep.GetUri()) == defs.TransportWS {
			// spec §4.2:kernel 后端只说 UDP;master 侧已过滤,这里兜底。
			// transportNameOf 与 node_capability.go 的 endpointTransportName 共享同一份
			// ws 判定口径(Type 含 ws 或 Uri 是 ws(s):// 前缀),防止两处漂移(发现 3)。
		} else if host := ep.GetHost(); host != "" && ep.GetPort() > 0 {
			addr, err := net.ResolveUDPAddr("udp", fmt.Sprintf("%s:%d", host, ep.GetPort()))
			if err != nil {
				return wgtypes.PeerConfig{}, fmt.Errorf("resolve peer endpoint: %w", err)
			}
			cfg.Endpoint = addr
		}
	}
	return cfg, nil
}
