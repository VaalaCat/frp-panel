package master

import (
	"github.com/VaalaCat/frp-panel/biz/master/streamlog"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
)

func (s *server) PushAgentStreamLog(sender pb.Master_PushAgentStreamLogServer) error {
	return streamlog.PushAgentStreamLog(app.NewContext(sender.Context(), s.appInstance), sender)
}
