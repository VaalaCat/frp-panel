//go:build !linux && !windows

package wg

import "errors"

func newKernelPlatformOps() (kernelPlatformOps, error) {
	return nil, errors.New("kernel wireguard backend is not supported on this platform (spec: macOS deferred to phase 2)")
}
