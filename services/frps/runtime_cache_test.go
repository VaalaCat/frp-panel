package frps

import (
	"testing"
	"time"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/rpc"
	"github.com/sourcegraph/conc/pool"
	"github.com/stretchr/testify/require"
)

func TestFRPServerRuntimeCacheSessionOrderAndCopies(t *testing.T) {
	connections := rpc.NewControlConnections()
	connections.Publish(defs.NewConnector("a", "old", nil))
	cache := NewFRPServerRuntimeCache(connections).(*frpServerRuntimeCacheImpl)
	now := time.Unix(100, 0)
	cache.now = func() time.Time { return now }
	runtime := &pb.FRPServerRuntimeInfo{FrpServerId: "one", AttemptedVersion: 2, AppliedVersion: 1, Running: true, ApplyError: "invalid new config", DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING}
	require.NoError(t, cache.Save("a", "old", 2, runtime))
	runtime.ApplyError = "mutated"
	require.Equal(t, "invalid new config", cache.Get("a", "one").Runtime.ApplyError)
	copy := cache.Get("a", "one")
	copy.Runtime.AppliedVersion = 99
	require.EqualValues(t, 1, cache.Get("a", "one").Runtime.AppliedVersion)
	now = now.Add(time.Minute)
	for _, sequence := range []uint64{1, 2} {
		require.NoError(t, cache.Save("a", "old", sequence, runtime))
	}
	require.Equal(t, time.Unix(100, 0), cache.Get("a", "one").ReceivedAt)
	require.Error(t, cache.Save("a", "old", 3, &pb.FRPServerRuntimeInfo{FrpServerId: "one", AttemptedVersion: 1}))
	connections.Publish(defs.NewConnector("a", "new", nil))
	require.NoError(t, cache.Save("a", "new", 1, runtime))
	require.Error(t, cache.Save("a", "old", 99, runtime))
	require.Equal(t, "new", cache.Get("a", "one").SessionID)
	require.Nil(t, cache.Get("other", "one"))
	require.Nil(t, cache.Get("a", "missing"))
	connections.Get("a").Terminate(nil)
	require.Error(t, cache.Save("a", "new", 2, runtime))
}

func TestFRPServerRuntimeCacheConcurrentOrderAndInvalidInput(t *testing.T) {
	connections := rpc.NewControlConnections()
	connections.Publish(defs.NewConnector("a", "s", nil))
	cache := NewFRPServerRuntimeCache(connections).(*frpServerRuntimeCacheImpl)
	runtime := &pb.FRPServerRuntimeInfo{FrpServerId: "one", AttemptedVersion: 1, AppliedVersion: 1}
	for _, test := range []struct {
		agent, session string
		sequence       uint64
		info           *pb.FRPServerRuntimeInfo
	}{
		{"a", "s", 1, nil}, {"a", "s", 1, &pb.FRPServerRuntimeInfo{}}, {"a", "s", 0, runtime}, {"", "s", 1, runtime}, {"a", "", 1, runtime}, {"a", "other", 1, runtime},
	} {
		require.Error(t, cache.Save(test.agent, test.session, test.sequence, test.info))
	}
	workers := pool.New().WithErrors()
	for sequence := uint64(1); sequence <= 40; sequence++ {
		workers.Go(func() error { return cache.Save("a", "s", sequence, runtime) })
	}
	require.NoError(t, workers.Wait())
	require.EqualValues(t, 40, cache.Get("a", "one").Sequence)
}

func TestFRPServerRuntimeCacheDeletion(t *testing.T) {
	connections := rpc.NewControlConnections()
	connections.Publish(defs.NewConnector("a", "s", nil))
	cache := NewFRPServerRuntimeCache(connections)
	runtime := &pb.FRPServerRuntimeInfo{FrpServerId: "one", AttemptedVersion: 2}
	require.NoError(t, cache.Save("a", "s", 1, runtime))

	cache.Delete("a", "one")
	require.Nil(t, cache.Get("a", "one"))
}
