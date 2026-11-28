package master

import (
	"context"

	"github.com/VaalaCat/frp-panel/biz/master/wg"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
)

func (s *server) ListAgentWireGuards(ctx context.Context, req *pb.ListAgentWireGuardsRequest) (*pb.ListAgentWireGuardsResponse, error) {
	return wg.ListAgentWireGuards(app.NewContext(ctx, s.appInstance), req)
}
