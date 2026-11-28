package master

import (
	"context"

	"github.com/VaalaCat/frp-panel/biz/master/worker"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
)

func (s *server) ReportWorkerRuntime(ctx context.Context, req *pb.ReportWorkerRuntimeRequest) (*pb.ReportWorkerRuntimeResponse, error) {
	return worker.ReportWorkerRuntime(app.NewContext(ctx, s.appInstance), req)
}
