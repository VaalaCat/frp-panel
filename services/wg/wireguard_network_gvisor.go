//go:build !windows
// +build !windows

package wg

import (
	"errors"
	"net/netip"
	"reflect"
	"unsafe"

	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv6"
	"gvisor.dev/gvisor/pkg/tcpip/stack"

	"github.com/VaalaCat/frp-panel/pb"
)

// gvisorStackLocked 反射取出 w.gvisorNet 内未导出的 *stack.Stack（wg-go 不暴露该字段）。
func (w *wireGuard) gvisorStackLocked() (*stack.Stack, error) {
	if w.gvisorNet == nil {
		return nil, errors.New("gvisorNet is nil, cannot access stack")
	}

	// wg-go dose not expose the stack field, so we need to use reflection to access it
	netValue := reflect.ValueOf(w.gvisorNet).Elem()
	stackField := netValue.FieldByName("stack")

	if !stackField.IsValid() {
		return nil, errors.New("cannot find stack field in gvisorNet")
	}

	stackPtrValue := reflect.NewAt(stackField.Type(), unsafe.Pointer(stackField.UnsafeAddr())).Elem()
	if !stackPtrValue.IsValid() || stackPtrValue.IsNil() {
		return nil, errors.New("gvisor stack is nil or invalid")
	}

	gvisorStack := stackPtrValue.Interface().(*stack.Stack)
	if gvisorStack == nil {
		return nil, errors.New("gvisor stack is nil after conversion")
	}
	return gvisorStack, nil
}

// buildGvisorRoutes 从所有 peer 的 AllowedIPs 生成 gVisor 路由表（跳过非法 CIDR，去重）。
func buildGvisorRoutes(peers []*pb.WireGuardPeerConfig, nic tcpip.NICID) []tcpip.Route {
	seen := make(map[string]struct{}, 16)
	routes := make([]tcpip.Route, 0, 16)
	for _, peer := range peers {
		for _, allowedIP := range peer.GetAllowedIps() {
			prefix, err := netip.ParsePrefix(allowedIP)
			if err != nil {
				continue
			}
			if _, ok := seen[prefix.String()]; ok {
				continue
			}

			addr := tcpip.AddrFromSlice(prefix.Addr().AsSlice())

			ones := prefix.Bits()
			maskBytes := make([]byte, len(prefix.Addr().AsSlice()))
			for i := 0; i < len(maskBytes); i++ {
				if ones >= 8 {
					maskBytes[i] = 0xff
					ones -= 8
				} else if ones > 0 {
					maskBytes[i] = byte(0xff << (8 - ones))
					ones = 0
				}
			}

			subnet, err := tcpip.NewSubnet(addr, tcpip.MaskFromBytes(maskBytes))
			if err != nil {
				continue
			}

			routes = append(routes, tcpip.Route{Destination: subnet, NIC: nic})
			seen[prefix.String()] = struct{}{}
		}
	}
	return routes
}

// syncGvisorRoutesLocked 用当前 peers 的 AllowedIPs 原子替换 netstack 路由表（问题 7）。持锁调用。
func (w *wireGuard) syncGvisorRoutesLocked() error {
	if !w.useGvisorNet || w.gvisorNet == nil {
		return nil
	}
	st, err := w.gvisorStackLocked()
	if err != nil {
		return err
	}
	st.SetRouteTable(buildGvisorRoutes(w.ifce.Peers, 1))
	return nil
}

func (w *wireGuard) initGvisorNetwork() error {
	log := w.svcLogger.WithField("op", "initGvisorNetwork")

	gvisorStack, err := w.gvisorStackLocked()
	if err != nil {
		return err
	}

	log.Infof("successfully accessed gvisor stack, enabling IP forwarding")

	if err := gvisorStack.SetForwardingDefaultAndAllNICs(ipv4.ProtocolNumber, true); err != nil {
		log.Warnf("failed to enable IPv4 forwarding: %v, relay may not work", err)
	} else {
		log.Infof("IPv4 forwarding enabled for gvisor netstack")
	}

	if err := gvisorStack.SetForwardingDefaultAndAllNICs(ipv6.ProtocolNumber, true); err != nil {
		log.Warnf("failed to enable IPv6 forwarding: %v", err)
	} else {
		log.Infof("IPv6 forwarding enabled for gvisor netstack")
	}

	if err := w.syncGvisorRoutesLocked(); err != nil {
		return errors.Join(errors.New("sync gvisor routes on init"), err)
	}

	log.Infof("gvisor netstack initialized with IP forwarding enabled")
	return nil
}
