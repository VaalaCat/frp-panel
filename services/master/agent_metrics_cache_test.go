package master

import (
	"testing"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/stretchr/testify/require"
)

func TestAgentMetricsRing(t *testing.T) {
	connections := newFRPRPCTestApp(t).GetControlConnections()
	connections.Publish(defs.NewConnector("a1", "session", nil))
	cache := NewAgentMetricsCache(connections)
	for seq := uint64(1); seq <= 61; seq++ {
		metrics := &pb.AgentMetrics{SampledAtMs: int64(seq)}
		require.NoError(t, cache.Save("a1", "session", seq, metrics))
		metrics.SampledAtMs = -1
	}
	samples := cache.Samples("a1")
	require.Len(t, samples, 60)
	require.EqualValues(t, 2, samples[0].GetMetrics().GetSampledAtMs())
	require.EqualValues(t, 61, cache.Latest("a1").GetMetrics().GetSampledAtMs())
	samples[59].Metrics.SampledAtMs = -1
	latest := cache.Latest("a1")
	require.EqualValues(t, 61, latest.GetMetrics().GetSampledAtMs())
	latest.Metrics.SampledAtMs = -1
	require.EqualValues(t, 61, cache.Latest("a1").GetMetrics().GetSampledAtMs())
	require.Nil(t, cache.Latest("a2"))
	require.Empty(t, NewAgentMetricsCache(connections).Samples("a1"))
	cache.Delete("a1")
	require.Empty(t, cache.Samples("a1"))
}
