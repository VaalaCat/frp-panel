package defs

import (
	"time"

	"github.com/VaalaCat/frp-panel/pb"
	v1 "github.com/fatedier/frp/pkg/config/v1"
)

type FRPClientConfig struct {
	Common   *v1.ClientCommonConfig
	Proxies  []v1.ProxyConfigurer
	Visitors []v1.VisitorConfigurer
}

// FRPClientRuntimeRecord 保存 Master 最近收到的观察及其会话、顺序和时间。
type FRPClientRuntimeRecord struct {
	SessionID  string
	Sequence   uint64
	ReceivedAt time.Time
	Runtime    *pb.FRPClientRuntimeInfo
}

// FRPServerRuntimeRecord 保存 Master 最近收到的 FRPS 观察及其会话、顺序和时间。
type FRPServerRuntimeRecord struct {
	SessionID  string
	Sequence   uint64
	ReceivedAt time.Time
	Runtime    *pb.FRPServerRuntimeInfo
}

const FRPClientRuntimeReportInterval = 30 * time.Second
const FRPClientRuntimeStaleAfter = 3 * FRPClientRuntimeReportInterval
const FRPServerRuntimeStaleAfter = FRPClientRuntimeStaleAfter
