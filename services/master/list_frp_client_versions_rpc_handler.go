package master

import (
	"context"

	frpclient "github.com/VaalaCat/frp-panel/biz/master/frp/client"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
)

func (s *server) ListFRPClientVersions(ctx context.Context, req *pb.ListFRPClientVersionsRequest) (*pb.ListFRPClientVersionsResponse, error) {
	return frpclient.ListFRPClientVersions(app.NewContext(ctx, s.appInstance), req)
}
