//go:build !linux && !windows

package wg

const defaultProcRoot = ""

func disableInterfaceRedirects(procRoot, iface string) error { return nil }

// RelayCapability 类型定义见 relay_capability.go（无 tag，全平台可见）。

func enableAndDetectRelayCapability(procRoot, iface string) RelayCapability {
	return RelayCapability{Reason: "unsupported platform"}
}
