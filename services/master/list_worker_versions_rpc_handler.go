package master

import (
	"context"

	"github.com/VaalaCat/frp-panel/biz/master/worker"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
)

func (s *server) ListWorkerVersions(ctx context.Context, req *pb.ListWorkerVersionsRequest) (*pb.ListWorkerVersionsResponse, error) {
	return worker.ListWorkerVersions(app.NewContext(ctx, s.appInstance), req)
}
