package tunnel

import (
	"context"
	"fmt"
	"io"

	"github.com/VaalaCat/frp-panel/biz/master/agent"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/utils/logger"
)

func TunnelConnect(ctx *app.Context, sender pb.Master_TunnelServer) error {
	message, err := sender.Recv()
	if err == io.EOF {
		return nil
	}
	if err != nil {
		return err
	}

	base := message.GetBase()
	if base == nil {
		return fmt.Errorf("tunnel base is required")
	}
	authenticatedAgent, err := agent.ValidateAgentRequest(ctx, base)
	if err != nil {
		return err
	}

	sessionID := message.GetSessionId()
	if sessionID == "" {
		return fmt.Errorf("tunnel session id is required")
	}

	manager := ctx.GetApp().GetTunnelMgr()
	done, err := manager.Attach(sessionID, authenticatedAgent.AgentID, sender)
	if err != nil {
		return err
	}
	logger.Logger(sender.Context()).Infof(
		"reverse tunnel stream up, agent id: [%s], session id: [%s]",
		authenticatedAgent.AgentID,
		sessionID,
	)
	if err := sender.Send(&pb.TunnelMessage{Data: []byte("ok")}); err != nil {
		manager.Cancel(sessionID)
		return err
	}

	return waitForTunnelDone(sender.Context(), done, func() {
		manager.Cancel(sessionID)
	})
}

func waitForTunnelDone(ctx context.Context, done <-chan struct{}, cancel func()) error {
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		cancel()
		return ctx.Err()
	}
}
