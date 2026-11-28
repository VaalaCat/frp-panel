//go:build linux

package wg

import (
	"errors"
	"fmt"
	"net/netip"

	"github.com/sirupsen/logrus"
	"github.com/vishvananda/netlink"

	"github.com/VaalaCat/frp-panel/defs"
)

func newKernelPlatformOps() (kernelPlatformOps, error) {
	return &linuxKernelOps{fw: newFirewallManager(logrus.NewEntry(logrus.StandardLogger()))}, nil
}

type linuxKernelOps struct {
	fw *firewallManager
}

func (o *linuxKernelOps) createLink(ifce *defs.WireGuardConfig, log *logrus.Entry) error {
	name := ifce.GetInterfaceName()
	// 幂等:同名残留链路先删(上次异常退出的遗留),保证配置从干净状态开始
	if old, err := netlink.LinkByName(name); err == nil {
		if err := netlink.LinkDel(old); err != nil {
			return fmt.Errorf("delete stale link %s: %w", name, err)
		}
	}
	link := &netlink.Wireguard{LinkAttrs: netlink.LinkAttrs{Name: name}}
	if err := netlink.LinkAdd(link); err != nil {
		if errors.Is(err, netlink.ErrNotImplemented) {
			return fmt.Errorf("kernel wireguard module unavailable: %w", err)
		}
		return fmt.Errorf("create wireguard link %s (is the wireguard kernel module loaded?): %w", name, err)
	}
	return configureLinkAddress(name, ifce.GetLocalAddress(), int(ifce.GetInterfaceMtu()), log)
}

func (o *linuxKernelOps) destroyLink(ifce *defs.WireGuardConfig, log *logrus.Entry) {
	if link, err := netlink.LinkByName(ifce.GetInterfaceName()); err == nil {
		if err := netlink.LinkDel(link); err != nil {
			log.WithError(err).Warn("delete kernel wireguard link failed")
		}
	}
}

func (o *linuxKernelOps) postUp(ifce *defs.WireGuardConfig, log *logrus.Entry) (RelayCapability, error) {
	name := ifce.GetInterfaceName()
	relayCap := enableAndDetectRelayCapability(defaultProcRoot, name) // 一期 sysctl 复用
	prefix, err := parseLocalPrefix(ifce.GetLocalAddress())
	if err != nil {
		return relayCap, err
	}
	if err := o.fw.ApplyInterfaceRules(name, prefix, ifce.GetAdvertisedRoutes(), ifce.GetAdvertisedRoutesMasquerade()); err != nil {
		return relayCap, err
	}
	return relayCap, nil
}

func (o *linuxKernelOps) preDown(ifce *defs.WireGuardConfig, log *logrus.Entry) {
	if err := o.fw.Cleanup(ifce.GetInterfaceName()); err != nil {
		log.WithError(err).Warn("cleanup firewall rules failed")
	}
}

// parseLocalPrefix 把接口本地地址(如 "10.0.0.1/24")解析并掩码为网段 CIDR 字符串,
// 供 firewallManager 按网段下发规则(对照 wireguard_firewall_ops.go:17-22 的 netip 用法)。
func parseLocalPrefix(localAddr string) (string, error) {
	prefix, err := netip.ParsePrefix(localAddr)
	if err != nil {
		return "", fmt.Errorf("parse local address %q: %w", localAddr, err)
	}
	return prefix.Masked().String(), nil
}
