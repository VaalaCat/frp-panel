package defs

import (
	"time"

	"github.com/VaalaCat/frp-panel/pb"
)

// WorkerRuntimeRecord 保存 Master 最近收到的 Worker 运行信息。
type WorkerRuntimeRecord struct {
	SessionID  string
	Sequence   uint64
	ReceivedAt time.Time
	Runtime    *pb.WorkerRuntimeInfo
}

const WorkerRuntimeStaleAfter = 3 * FRPClientRuntimeReportInterval
