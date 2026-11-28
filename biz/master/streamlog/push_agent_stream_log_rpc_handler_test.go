package streamlog

import (
	"context"
	"io"
	"testing"
	"time"

	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
)

type streamLogProducerStream struct {
	grpc.ServerStream
	ctx      context.Context
	messages []*pb.PushAgentStreamLogReq
	next     int
}

func (s *streamLogProducerStream) Context() context.Context { return s.ctx }

func (s *streamLogProducerStream) Recv() (*pb.PushAgentStreamLogReq, error) {
	if s.next == len(s.messages) {
		return nil, io.EOF
	}
	message := s.messages[s.next]
	s.next++
	return message, nil
}

func (*streamLogProducerStream) SendAndClose(*pb.PushStreamLogResp) error { return nil }

func TestPushAgentStreamLogIdentity(t *testing.T) {
	instance, owner := newGetLogHandlerTestCtx(t)
	seedOwnedStreamLogAgent(t, instance, owner, "agent-a")
	seedOwnedStreamLogAgent(t, instance, owner, "agent-b")
	manager := instance.GetAgentLogManager()
	subscription, err := manager.Subscribe("agent-a", "logs-1")
	require.NoError(t, err)
	defer manager.StopIfCurrent("agent-a", subscription)
	for _, first := range []*pb.PushAgentStreamLogReq{
		{SessionId: "logs-1"},
		{SessionId: "logs-1", Base: &pb.AgentBase{AgentId: "agent-a", Secret: "wrong"}},
		{SessionId: "logs-1", Base: &pb.AgentBase{AgentId: "agent-b", Secret: "secret"}},
		{SessionId: "old", Base: &pb.AgentBase{AgentId: "agent-a", Secret: "secret"}},
	} {
		require.Error(t, PushAgentStreamLog(app.NewContext(context.Background(), instance), &streamLogProducerStream{ctx: context.Background(), messages: []*pb.PushAgentStreamLogReq{first}}))
	}
	stream := &streamLogProducerStream{ctx: context.Background(), messages: []*pb.PushAgentStreamLogReq{
		{SessionId: "logs-1", Base: &pb.AgentBase{AgentId: "agent-a", Secret: "secret"}},
		{Log: []byte("encoded log")},
	}}
	require.NoError(t, PushAgentStreamLog(app.NewContext(context.Background(), instance), stream))
	require.Equal(t, "encoded log", receiveSubscriptionLog(t, subscription))
	requireSignalClosed(t, subscription.Done(), "upload EOF cleanup")
	second, err := manager.Subscribe("agent-a", "logs-2")
	require.NoError(t, err)
	defer manager.StopIfCurrent("agent-a", second)
	stream.next = 0
	require.Error(t, PushAgentStreamLog(app.NewContext(context.Background(), instance), stream))
	require.False(t, manager.StopIfCurrent("agent-a", subscription))
	require.True(t, second.Push("new log"))
	require.Equal(t, "new log", receiveSubscriptionLog(t, second))
}

func receiveSubscriptionLog(t *testing.T, subscription app.AgentLogSubscription) string {
	t.Helper()
	select {
	case line := <-subscription.Logs():
		return line
	case <-time.After(time.Second):
		t.Fatal("log not delivered")
		return ""
	}
}
