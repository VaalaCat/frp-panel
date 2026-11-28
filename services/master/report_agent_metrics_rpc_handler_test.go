package master

import (
	"context"
	"testing"
	"time"

	"github.com/VaalaCat/frp-panel/pb"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
)

func TestAgentMetricsReport(t *testing.T) {
	instance := newFRPRPCTestApp(t)
	cache := NewAgentMetricsCache(instance.GetControlConnections())
	instance.SetAgentMetricsCache(cache)
	client := agentControlClientForServer(t, instance)
	stream, ack := registerAgent(t, client)
	require.Eventually(t, func() bool {
		return instance.GetControlConnections().AgentConnection("a1").GetSessionId() == ack.SessionId
	}, time.Second, time.Millisecond)
	req := &pb.ReportAgentMetricsRequest{
		Base: &pb.AgentBase{AgentId: "a1", Secret: "secret"}, SessionId: ack.SessionId,
		Sequence: 7, Metrics: &pb.AgentMetrics{SampledAtMs: 100, CpuPercent: proto.Float64(0)},
	}
	for _, test := range []struct {
		name string
		edit func(*pb.ReportAgentMetricsRequest)
		code codes.Code
	}{
		{"secret", func(r *pb.ReportAgentMetricsRequest) { r.Base.Secret = "wrong" }, codes.Unauthenticated},
		{"session", func(r *pb.ReportAgentMetricsRequest) { r.SessionId = "" }, codes.InvalidArgument},
		{"sequence", func(r *pb.ReportAgentMetricsRequest) { r.Sequence = 0 }, codes.InvalidArgument},
		{"metrics", func(r *pb.ReportAgentMetricsRequest) { r.Metrics = nil }, codes.InvalidArgument},
	} {
		t.Run(test.name, func(t *testing.T) {
			invalid := proto.Clone(req).(*pb.ReportAgentMetricsRequest)
			test.edit(invalid)
			_, err := client.ReportAgentMetrics(context.Background(), invalid)
			require.Equal(t, test.code, status.Code(err))
		})
	}
	response, err := client.ReportAgentMetrics(context.Background(), req)
	require.NoError(t, err)
	require.Equal(t, pb.RespCode_RESP_CODE_SUCCESS, response.GetStatus().GetCode())
	first := cache.Latest("a1")
	require.Positive(t, first.GetReceivedAtMs())
	require.NotNil(t, first.GetMetrics().CpuPercent)
	req.Metrics.SampledAtMs = 101
	_, err = client.ReportAgentMetrics(context.Background(), req)
	require.NoError(t, err)
	require.True(t, proto.Equal(first, cache.Latest("a1")))

	require.NoError(t, stream.CloseSend())
	require.Eventually(t, func() bool {
		return instance.GetControlConnections().Get("a1") == nil
	}, time.Second, time.Millisecond)
	reconnected, next := registerAgent(t, client)
	defer reconnected.CloseSend()
	require.Eventually(t, func() bool {
		return instance.GetControlConnections().AgentConnection("a1").GetSessionId() == next.SessionId
	}, time.Second, time.Millisecond)
	_, err = client.ReportAgentMetrics(context.Background(), req)
	require.Equal(t, codes.FailedPrecondition, status.Code(err))
	req.SessionId, req.Sequence = next.SessionId, 1
	_, err = client.ReportAgentMetrics(context.Background(), req)
	require.NoError(t, err)
	require.Len(t, cache.Samples("a1"), 2)
	require.Equal(t, next.SessionId, cache.Latest("a1").GetSessionId())
}
