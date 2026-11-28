package agentrpc

import (
	"context"
	"io"
	"testing"
	"time"

	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/sourcegraph/conc"
	"github.com/stretchr/testify/require"
)

func TestAgentSessionFollowsRegistrationAndDisconnect(t *testing.T) {
	instance := app.NewApp()
	handler := NewAgentRPCHandler(instance, "agent", "secret", nil).(*agentRPCHandlerImpl)
	defer handler.Stop()
	require.Empty(t, handler.GetSessionID())
	for _, id := range []string{"first", "second"} {
		stream := newAgentControlTestStream()
		ack := registrationAck("agent")
		ack.SessionId = id
		stream.recv <- agentControlRecvResult{message: ack}
		result := make(chan error, 1)
		ctx, cancel := context.WithCancel(context.Background())
		var workers conc.WaitGroup
		workers.Go(func() {
			result <- runAgentRPCAttempt(ctx, &handler.session, instance, &agentControlPBClient{stream: stream}, "agent", "secret", nil)
		})
		require.Eventually(t, func() bool { return handler.GetSessionID() == id }, time.Second, time.Millisecond)
		cancel()
		require.Empty(t, handler.GetSessionID(), "连接上下文取消后立即失效")
		require.Error(t, <-result)
		workers.Wait()
	}
	stream := newAgentControlTestStream()
	stream.recv <- agentControlRecvResult{message: registrationAck("foreign")}
	stream.recv <- agentControlRecvResult{err: io.EOF}
	require.Error(t, runAgentRPCAttempt(context.Background(), &handler.session, instance, &agentControlPBClient{stream: stream}, "agent", "secret", nil))
	require.Empty(t, handler.GetSessionID())
}
