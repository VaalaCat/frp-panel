package wg

import (
	"fmt"
	"net/netip"
)

// ValidateAdvertisedRoutes 校验成员的宣告子网(spec §6):
// 每条必须是合法 IPv4 CIDR、不与网络 CIDR 重叠、不与其他成员的宣告重叠。
// others 是网络内其他成员的宣告(wgID -> routes),selfID 用于更新场景排除自身。
// 一期数据面(iptables/AllocateIP)均为 IPv4,IPv6 宣告显式拒绝。
func ValidateAdvertisedRoutes(routes []string, networkCIDR string, others map[uint][]string, selfID uint) error {
	if len(routes) == 0 {
		return nil
	}
	netPrefix, err := netip.ParsePrefix(networkCIDR)
	if err != nil {
		return fmt.Errorf("invalid network cidr %q: %w", networkCIDR, err)
	}
	parsed := make([]netip.Prefix, 0, len(routes))
	for _, r := range routes {
		p, err := netip.ParsePrefix(r)
		if err != nil {
			return fmt.Errorf("invalid advertised route %q: %w", r, err)
		}
		if !p.Addr().Is4() {
			return fmt.Errorf("advertised route %q: only ipv4 subnets are supported", r)
		}
		if p.Overlaps(netPrefix) {
			return fmt.Errorf("advertised route %q overlaps network cidr %s", r, networkCIDR)
		}
		for _, prev := range parsed {
			if p.Overlaps(prev) {
				return fmt.Errorf("advertised route %q overlaps sibling route %s", r, prev)
			}
		}
		parsed = append(parsed, p)
	}
	for memberID, memberRoutes := range others {
		if memberID == selfID {
			continue
		}
		for _, or := range memberRoutes {
			op, err := netip.ParsePrefix(or)
			if err != nil {
				continue // 他人存量脏数据不阻塞本次创建
			}
			for _, p := range parsed {
				if p.Overlaps(op) {
					return fmt.Errorf("advertised route %s overlaps route advertised by member %d (%s)", p, memberID, or)
				}
			}
		}
	}
	return nil
}
