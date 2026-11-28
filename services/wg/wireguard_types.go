//go:build !windows
// +build !windows

package wg

import (
	"context"
	"net/http"
	"sync"

	"github.com/sirupsen/logrus"
	"golang.zx2c4.com/wireguard/device"
	"golang.zx2c4.com/wireguard/tun"
	"golang.zx2c4.com/wireguard/tun/netstack"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/wg/multibind"
	"github.com/VaalaCat/frp-panel/services/wg/transport/ws"
)

var (
	_ app.WireGuard = (*wireGuard)(nil)
)

type wireGuard struct {
	sync.RWMutex

	ifce *defs.WireGuardConfig
	// ping 探测状态(EWMA 平滑、连败计数、探测周期)见嵌入的 pingProber
	*pingProber
	peerDirectory map[uint32]*pb.WireGuardPeerConfig
	// 仅用于“预连接/保持连接”的 peer（AllowedIPs 为空），用于后续根据拓扑变化做增删
	preconnectPeers map[uint32]struct{}

	wgDevice  *device.Device
	tunDevice tun.Device
	multiBind *multibind.MultiBind
	wsBind    *ws.WSBind
	gvisorNet *netstack.Net
	fwManager *firewallManager

	relayCap     RelayCapability // Start 时检测；GetWGRuntimeInfo 上报
	running      bool
	useGvisorNet bool // if true, use gvisor netstack

	svcLogger *logrus.Entry
	ctx       *app.Context
	cancel    context.CancelFunc

	parentCtx    *app.Context // Start 重建运行 ctx 的父 ctx（重启时用，问题 1b）
	wsHTTPServer *http.Server // WS 传输的 HTTP server，Stop 时关闭（问题 1）
}
