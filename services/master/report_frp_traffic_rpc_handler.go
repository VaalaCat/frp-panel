package master

import (
	"context"

	frpserver "github.com/VaalaCat/frp-panel/biz/master/frp/server"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
)

func (s *server) ReportFRPTraffic(ctx context.Context, req *pb.ReportFRPTrafficRequest) (*pb.CommonResponse, error) {
	return frpserver.ReportFRPTraffic(app.NewContext(ctx, s.appInstance), req)
}
