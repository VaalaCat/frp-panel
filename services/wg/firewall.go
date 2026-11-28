//go:build !windows
// +build !windows

package wg

import (
	"errors"
	"fmt"
	"net/netip"
	"os/exec"
	"reflect"
	"sync"

	"github.com/coreos/go-iptables/iptables"
	"github.com/sirupsen/logrus"
)

// firewallManager 负责为 WireGuard 接口配置必要的转发表规则。
// 目前通过 go-iptables 调用 iptables/ip6tables，互斥串行更新。
// 规则策略：允许接口 -> 网段、网段 -> 接口 的转发。
type firewallManager struct {
	mu                sync.Mutex
	logger            *logrus.Entry
	tracked           map[string]string           // iface -> cidr
	trackedAdvertised map[string][]advertisedRule // iface -> 宣告子网规则集合
}

func newFirewallManager(logger *logrus.Entry) *firewallManager {
	return &firewallManager{
		logger:            logger,
		tracked:           make(map[string]string),
		trackedAdvertised: make(map[string][]advertisedRule),
	}
}

// ApplyRelayRules 确保接口与网段的转发规则存在： -i iface -d cidr ACCEPT 与 -s cidr -o iface ACCEPT。
// cidr 形如 "10.10.0.0/24"。
func (f *firewallManager) ApplyRelayRules(iface, cidr string) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	if cidr == "" {
		return errors.New("cidr is empty")
	}

	_, prefixErr := netip.ParsePrefix(cidr)
	if prefixErr != nil {
		return errors.Join(fmt.Errorf("parse cidr '%s' failed", cidr), prefixErr)
	}

	// 如果 CIDR 未变化则跳过
	if old, ok := f.tracked[iface]; ok && old == cidr {
		return nil
	}

	if err := f.ensureRelayRules(iface, cidr); err != nil {
		return err
	}

	f.tracked[iface] = cidr
	return nil
}

// ApplyInterfaceRules 下发接口所需的转发与宣告子网规则。
// 若系统缺少 iptables 可执行文件（exec.ErrNotFound）且未要求宣告子网 masquerade NAT，
// 则告警并跳过防火墙下发，允许纯系统网络栈正常启动。
func (f *firewallManager) ApplyInterfaceRules(iface, cidr string, routes []string, masquerade bool) error {
	if err := f.ApplyRelayRules(iface, cidr); err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			if len(routes) > 0 && masquerade {
				return errors.Join(errors.New("advertised routes masquerade requires iptables"), err)
			}
			if f.logger != nil {
				f.logger.WithError(err).WithField("iface", iface).Warn("iptables not found, skipping firewall rules")
			}
			return nil
		}
		return err
	}

	if err := f.ApplyAdvertisedRoutes(iface, cidr, routes, masquerade); err != nil {
		return errors.Join(errors.New("apply advertised route rules"), err)
	}
	return nil
}

// Cleanup 会删除指定接口下记录过的所有规则（含宣告子网规则）。
func (f *firewallManager) Cleanup(iface string) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	var errs error

	if cidr, ok := f.tracked[iface]; ok {
		if err := f.deleteRelayRules(iface, cidr); err != nil {
			errs = errors.Join(errs, err)
		}
		delete(f.tracked, iface)
	}

	if rules, ok := f.trackedAdvertised[iface]; ok {
		if err := f.deleteAdvertisedRules(rules); err != nil {
			errs = errors.Join(errs, err)
		}
		delete(f.trackedAdvertised, iface)
	}

	return errs
}

func (f *firewallManager) ensureRelayRules(iface, cidr string) error {
	prefix, prefixErr := netip.ParsePrefix(cidr)
	if prefixErr != nil {
		return errors.Join(fmt.Errorf("parse cidr '%s' failed", cidr), prefixErr)
	}

	ipt, err := newIPT(prefix.Addr().Is6())
	if err != nil {
		return err
	}

	if err := ipt.AppendUnique("filter", "FORWARD", "-i", iface, "-d", cidr, "-j", "ACCEPT"); err != nil {
		return errors.Join(fmt.Errorf("append forward rule iface->cidr failed"), err)
	}

	if err := ipt.AppendUnique("filter", "FORWARD", "-s", cidr, "-o", iface, "-j", "ACCEPT"); err != nil {
		return errors.Join(fmt.Errorf("append forward rule cidr->iface failed"), err)
	}

	return nil
}

func (f *firewallManager) deleteRelayRules(iface, cidr string) error {
	prefix, prefixErr := netip.ParsePrefix(cidr)
	if prefixErr != nil {
		return errors.Join(fmt.Errorf("parse cidr '%s' failed", cidr), prefixErr)
	}

	ipt, err := newIPT(prefix.Addr().Is6())
	if err != nil {
		return err
	}

	var errs error
	if err := deleteFirewallRule(ipt, "filter", "FORWARD", "-i", iface, "-d", cidr, "-j", "ACCEPT"); err != nil {
		errs = errors.Join(errs, errors.Join(fmt.Errorf("delete rule iface->cidr failed"), err))
	}
	if err := deleteFirewallRule(ipt, "filter", "FORWARD", "-s", cidr, "-o", iface, "-j", "ACCEPT"); err != nil {
		errs = errors.Join(errs, errors.Join(fmt.Errorf("delete rule cidr->iface failed"), err))
	}
	return errs
}

// advertisedRule 一条宣告子网所需的 iptables 规则(纯数据,便于单测)
type advertisedRule struct {
	table string
	chain string
	spec  []string
}

// buildAdvertisedRouteRules 生成宣告子网数据面规则(spec §6):
//   - FORWARD 放行 wg口->子网 与 子网->wg口(转发能力本身由一期 ip_forward 提供)
//   - masquerade 时对 overlay 源、目的为子网、且不回流 wg 口的包做 SNAT
//     (家用局域网通常没有到 overlay 的回程路由)
func buildAdvertisedRouteRules(iface, networkCIDR string, routes []string, masquerade bool) []advertisedRule {
	rules := make([]advertisedRule, 0, len(routes)*3)
	for _, r := range routes {
		if r == "" {
			continue
		}
		rules = append(rules,
			advertisedRule{table: "filter", chain: "FORWARD", spec: []string{"-i", iface, "-d", r, "-j", "ACCEPT"}},
			advertisedRule{table: "filter", chain: "FORWARD", spec: []string{"-s", r, "-o", iface, "-j", "ACCEPT"}},
		)
		if masquerade {
			rules = append(rules, advertisedRule{table: "nat", chain: "POSTROUTING",
				spec: []string{"-s", networkCIDR, "-d", r, "!", "-o", iface, "-j", "MASQUERADE"}})
		}
	}
	return rules
}

// ApplyAdvertisedRoutes 应用宣告子网规则;与已应用集合 diff:先删旧集合再加新集合
// (规则量小,全删全加比逐条 diff 简单且幂等——AppendUnique/DeleteIfExists 天然容忍重复调用)。
func (f *firewallManager) ApplyAdvertisedRoutes(iface, networkCIDR string, routes []string, masquerade bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	newRules := buildAdvertisedRouteRules(iface, networkCIDR, routes, masquerade)
	if len(newRules) == 0 && len(f.trackedAdvertised[iface]) == 0 {
		return nil
	}
	if reflect.DeepEqual(f.trackedAdvertised[iface], newRules) {
		return nil
	}
	ipt, err := newIPT(false) // ValidateAdvertisedRoutes 已限定 IPv4(Task 5)
	if err != nil {
		return err
	}
	for _, r := range f.trackedAdvertised[iface] {
		if err := deleteFirewallRule(ipt, r.table, r.chain, r.spec...); err != nil {
			f.logger.WithError(err).Warnf("delete stale advertised rule %v", r.spec)
		}
	}
	for _, r := range newRules {
		if err := ipt.AppendUnique(r.table, r.chain, r.spec...); err != nil {
			return fmt.Errorf("append advertised rule %v: %w", r.spec, err)
		}
	}
	if len(newRules) == 0 {
		delete(f.trackedAdvertised, iface)
	} else {
		f.trackedAdvertised[iface] = newRules
	}
	return nil
}

// deleteAdvertisedRules 删除给定的宣告子网规则集合(容错,遇错继续尝试其余规则)。
func (f *firewallManager) deleteAdvertisedRules(rules []advertisedRule) error {
	ipt, err := newIPT(false)
	if err != nil {
		return err
	}
	var errs error
	for _, r := range rules {
		if err := deleteFirewallRule(ipt, r.table, r.chain, r.spec...); err != nil {
			errs = errors.Join(errs, errors.Join(fmt.Errorf("delete advertised rule %v failed", r.spec), err))
		}
	}
	return errs
}

// 清理与其他进程并发时，规则可能在 Exists 与 Delete 之间消失。
func deleteFirewallRule(ipt *iptables.IPTables, table, chain string, spec ...string) error {
	err := ipt.DeleteIfExists(table, chain, spec...)
	var commandErr *iptables.Error
	if errors.As(err, &commandErr) && commandErr.IsNotExist() {
		return nil
	}
	return err
}

func newIPT(isIPv6 bool) (*iptables.IPTables, error) {
	proto := iptables.ProtocolIPv4
	if isIPv6 {
		proto = iptables.ProtocolIPv6
	}
	ipt, err := iptables.NewWithProtocol(proto)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("create iptables handler (ipv6=%v)", isIPv6), err)
	}
	return ipt, nil
}
