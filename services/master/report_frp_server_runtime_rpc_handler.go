package master

import (
	"context"

	frpserver "github.com/VaalaCat/frp-panel/biz/master/frp/server"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
)

func (s *server) ReportFRPServerRuntime(ctx context.Context, req *pb.ReportFRPServerRuntimeRequest) (*pb.ReportFRPServerRuntimeResponse, error) {
	return frpserver.ReportFRPServerRuntime(app.NewContext(ctx, s.appInstance), req)
}
