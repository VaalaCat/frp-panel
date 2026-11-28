package geoip

import (
	"net/netip"
	"strings"

	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
)

var sharedIPv4 = netip.MustParsePrefix("100.64.0.0/10")

var reservedPrefixes = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("100::/64"),
	netip.MustParsePrefix("2001:2::/48"),
	netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("3fff::/20"),
}

// ParseRemoteIP 从 IP 或带端口的地址提取 IP，去除 zone 并归一化 IPv4 映射地址。
func ParseRemoteIP(address string) netip.Addr {
	// 1. 先解析裸 IP，再尝试拆出带端口地址中的 IP。
	address = strings.TrimSpace(address)
	ip, err := netip.ParseAddr(address)
	if err != nil {
		addrPort, err := netip.ParseAddrPort(address)
		if err != nil {
			return netip.Addr{}
		}
		ip = addrPort.Addr()
	}

	// 2. 统一 IPv6 zone 和 IPv4 映射地址。
	return ip.WithZone("").Unmap()
}

// NeedsAdvertisedEndpoint 判断控制 IP 是否需要回退到通告端点。
func NeedsAdvertisedEndpoint(remoteIP string) bool {
	// 1. 按归一化后的 IP 判断是否属于内网。
	return isLANOrNonPublicIP(ParseRemoteIP(remoteIP))
}

// ResolveAgentLocation 根据控制 IP 定位，内网控制 IP 可使用首个公网通告端点。
func ResolveAgentLocation(resolver app.GeoIPResolver, remoteIP string, endpoints []*models.Endpoint) *pb.GeoLocation {
	// 1. 内网控制 IP 按顺序查找公网 IP 字面量。
	ip := ParseRemoteIP(remoteIP)
	if isLANOrNonPublicIP(ip) {
		for _, endpoint := range endpoints {
			if endpoint == nil || endpoint.EndpointEntity == nil {
				continue
			}
			candidate, err := netip.ParseAddr(strings.TrimSpace(endpoint.Host))
			candidate = candidate.WithZone("").Unmap()
			if err == nil && isPublicIP(candidate) && resolver != nil {
				return resolver.Lookup(candidate.String())
			}
		}
		return &pb.GeoLocation{Source: pb.GeoSource_GEO_SOURCE_LAN}
	}

	// 2. 公网控制 IP 直接定位，其余地址返回未定位。
	if resolver != nil && isPublicIP(ip) {
		return resolver.Lookup(ip.String())
	}
	return &pb.GeoLocation{}
}

// isLANOrNonPublicIP 识别私网、回环、链路本地和运营商共享地址。
func isLANOrNonPublicIP(ip netip.Addr) bool {
	// 1. 合并内网地址和运营商共享地址的判断。
	return ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || sharedIPv4.Contains(ip)
}

// isPublicIP 判断地址是否可用于公网定位。
func isPublicIP(ip netip.Addr) bool {
	// 1. 排除无效地址、广播、组播、未指定地址和内网地址。
	if !ip.IsGlobalUnicast() || isLANOrNonPublicIP(ip) {
		return false
	}

	// 2. 排除文档、基准测试等保留网段。
	for _, prefix := range reservedPrefixes {
		if prefix.Contains(ip) {
			return false
		}
	}
	return true
}
