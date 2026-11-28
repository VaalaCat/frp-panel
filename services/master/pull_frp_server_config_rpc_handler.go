package master

import (
	"context"

	frpserver "github.com/VaalaCat/frp-panel/biz/master/frp/server"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
)

func (s *server) PullFRPServerConfig(ctx context.Context, req *pb.PullFRPServerConfigRequest) (*pb.PullFRPServerConfigResponse, error) {
	return frpserver.PullFRPServerConfig(app.NewContext(ctx, s.appInstance), req)
}
