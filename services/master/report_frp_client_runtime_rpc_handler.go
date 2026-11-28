package master

import (
	"context"

	frpclient "github.com/VaalaCat/frp-panel/biz/master/frp/client"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
)

func (s *server) ReportFRPClientRuntime(ctx context.Context, req *pb.ReportFRPClientRuntimeRequest) (*pb.ReportFRPClientRuntimeResponse, error) {
	return frpclient.ReportFRPClientRuntime(app.NewContext(ctx, s.appInstance), req)
}
