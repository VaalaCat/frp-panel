package workerd

import (
	"testing"
	"time"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/rpc"
	"github.com/stretchr/testify/require"
)

func TestWorkerRuntimeCacheSessionOrderAndCopies(t *testing.T) {
	connections := rpc.NewControlConnections()
	connections.Publish(defs.NewConnector("agent-a", "old", nil))
	cache := NewWorkerRuntimeCache(connections).(*workerRuntimeCacheImpl)
	now := time.Unix(100, 0)
	cache.now = func() time.Time { return now }
	runtimeInfo := &pb.WorkerRuntimeInfo{
		WorkerId:         "worker",
		AttemptedVersion: 2,
		AppliedVersion:   1,
		Running:          true,
		ApplyError:       "invalid config",
	}
	require.NoError(t, cache.Save("agent-a", "old", 2, runtimeInfo))

	runtimeInfo.ApplyError = "mutated"
	require.Equal(t, "invalid config", cache.Get("agent-a", "worker").Runtime.ApplyError)
	copied := cache.Get("agent-a", "worker")
	copied.Runtime.AppliedVersion = 99
	require.EqualValues(t, 1, cache.Get("agent-a", "worker").Runtime.AppliedVersion)

	now = now.Add(time.Minute)
	for _, sequence := range []uint64{1, 2} {
		require.NoError(t, cache.Save("agent-a", "old", sequence, runtimeInfo))
	}
	require.Equal(t, time.Unix(100, 0), cache.Get("agent-a", "worker").ReceivedAt)
	require.Error(t, cache.Save("agent-a", "old", 3, &pb.WorkerRuntimeInfo{
		WorkerId:         "worker",
		AttemptedVersion: 1,
		AppliedVersion:   1,
	}))

	connections.Publish(defs.NewConnector("agent-a", "new", nil))
	require.NoError(t, cache.Save("agent-a", "new", 1, runtimeInfo))
	require.Error(t, cache.Save("agent-a", "old", 99, runtimeInfo))
	require.Equal(t, "new", cache.Get("agent-a", "worker").SessionID)
}

func TestWorkerRuntimeCacheSeparatesAgentsAndDeletesOneRecord(t *testing.T) {
	connections := rpc.NewControlConnections()
	connections.Publish(defs.NewConnector("agent-a", "a", nil))
	connections.Publish(defs.NewConnector("agent-b", "b", nil))
	cache := NewWorkerRuntimeCache(connections)
	runtimeInfo := &pb.WorkerRuntimeInfo{WorkerId: "worker", AttemptedVersion: 1}
	require.NoError(t, cache.Save("agent-a", "a", 1, runtimeInfo))
	require.NoError(t, cache.Save("agent-b", "b", 1, runtimeInfo))

	cache.Delete("agent-a", "worker")
	require.Nil(t, cache.Get("agent-a", "worker"))
	require.NotNil(t, cache.Get("agent-b", "worker"))
}
