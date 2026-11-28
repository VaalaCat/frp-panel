package master

import (
	"context"

	"github.com/VaalaCat/frp-panel/biz/master/worker"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
)

func (s *server) PullWorkerConfig(ctx context.Context, req *pb.PullWorkerConfigRequest) (*pb.PullWorkerConfigResponse, error) {
	return worker.PullWorkerConfig(app.NewContext(ctx, s.appInstance), req)
}
