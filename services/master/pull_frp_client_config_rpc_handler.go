package master

import (
	"context"

	frpclient "github.com/VaalaCat/frp-panel/biz/master/frp/client"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
)

func (s *server) PullFRPClientConfig(ctx context.Context, req *pb.PullFRPClientConfigRequest) (*pb.PullFRPClientConfigResponse, error) {
	return frpclient.PullFRPClientConfig(app.NewContext(ctx, s.appInstance), req)
}
