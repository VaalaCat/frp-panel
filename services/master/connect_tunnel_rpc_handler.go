package master

import (
	"github.com/VaalaCat/frp-panel/biz/master/tunnel"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
)

func (s *server) Tunnel(sender pb.Master_TunnelServer) error {
	return tunnel.TunnelConnect(app.NewContext(sender.Context(), s.appInstance), sender)
}
