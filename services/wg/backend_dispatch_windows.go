//go:build windows

package wg

import (
	"errors"

	"github.com/sirupsen/logrus"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/services/app"
)

func newBackendService(ctx *app.Context, cfg *defs.WireGuardConfig, logger *logrus.Entry) (app.WireGuard, error) {
	if cfg.GetBackendType() == defs.WGBackendKernel {
		return NewKernelWireGuard(ctx, *cfg, logger)
	}
	return nil, errors.New("embedded wireguard is not supported on windows; use the kernel backend")
}
