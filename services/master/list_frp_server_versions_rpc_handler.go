package master

import (
	"context"

	frpserver "github.com/VaalaCat/frp-panel/biz/master/frp/server"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
)

func (s *server) ListFRPServerVersions(ctx context.Context, req *pb.ListFRPServerVersionsRequest) (*pb.ListFRPServerVersionsResponse, error) {
	return frpserver.ListFRPServerVersions(app.NewContext(ctx, s.appInstance), req)
}
