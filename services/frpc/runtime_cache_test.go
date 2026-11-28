package frpc

import (
	"testing"
	"time"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/rpc"
	"github.com/sourcegraph/conc/pool"
	"github.com/stretchr/testify/require"
)

func TestFRPClientRuntimeCacheSessionOrderAndCopies(t *testing.T) {
	connections := rpc.NewControlConnections()
	connections.Publish(defs.NewConnector("a", "old", nil))
	cache := NewFRPClientRuntimeCache(connections).(*frpClientRuntimeCacheImpl)
	now := time.Unix(100, 0)
	cache.now = func() time.Time { return now }
	runtime := &pb.FRPClientRuntimeInfo{FrpClientId: "one", AttemptedVersion: 2, AppliedVersion: 1, Running: true, ApplyError: "invalid new config", DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING}
	require.NoError(t, cache.Save("a", "old", 2, runtime))
	runtime.ApplyError = "mutated"
	require.Equal(t, "invalid new config", cache.Get("a", "one").Runtime.ApplyError)
	copy := cache.Get("a", "one")
	copy.Runtime.AppliedVersion = 99
	require.EqualValues(t, 1, cache.Get("a", "one").Runtime.AppliedVersion)
	now = now.Add(time.Minute)
	for _, seq := range []uint64{1, 2} {
		require.NoError(t, cache.Save("a", "old", seq, runtime))
	}
	require.Equal(t, time.Unix(100, 0), cache.Get("a", "one").ReceivedAt)
	require.Error(t, cache.Save("a", "old", 3, &pb.FRPClientRuntimeInfo{FrpClientId: "one", AttemptedVersion: 1}))
	require.EqualValues(t, 2, cache.Get("a", "one").Sequence)
	connections.Publish(defs.NewConnector("a", "new", nil))
	require.NoError(t, cache.Save("a", "new", 1, runtime))
	require.Error(t, cache.Save("a", "old", 99, runtime))
	require.Equal(t, "new", cache.Get("a", "one").SessionID)
	require.Nil(t, cache.Get("other", "one"))
	require.Nil(t, cache.Get("a", "missing"))
	connections.Get("a").Terminate(nil)
	require.Error(t, cache.Save("a", "new", 2, runtime))
}

func TestFRPClientRuntimeCacheConcurrentOrderAndInvalidInput(t *testing.T) {
	connections := rpc.NewControlConnections()
	connections.Publish(defs.NewConnector("a", "s", nil))
	cache := NewFRPClientRuntimeCache(connections)
	runtime := &pb.FRPClientRuntimeInfo{FrpClientId: "one", AttemptedVersion: 1, AppliedVersion: 1}
	for _, test := range []struct {
		agent, session string
		seq            uint64
		info           *pb.FRPClientRuntimeInfo
	}{
		{"a", "s", 1, nil}, {"a", "s", 1, &pb.FRPClientRuntimeInfo{}}, {"a", "s", 0, runtime}, {"", "s", 1, runtime}, {"a", "", 1, runtime}, {"a", "other", 1, runtime},
	} {
		require.Error(t, cache.Save(test.agent, test.session, test.seq, test.info))
	}
	workers := pool.New().WithErrors()
	for n := uint64(1); n <= 40; n++ {
		workers.Go(func() error { return cache.Save("a", "s", n, runtime) })
	}
	require.NoError(t, workers.Wait())
	require.EqualValues(t, 40, cache.Get("a", "one").Sequence)
}

func TestFRPClientRuntimeCacheDeletion(t *testing.T) {
	connections := rpc.NewControlConnections()
	connections.Publish(defs.NewConnector("a", "s", nil))
	cache := NewFRPClientRuntimeCache(connections)
	runtime := &pb.FRPClientRuntimeInfo{FrpClientId: "one", AttemptedVersion: 2}
	require.NoError(t, cache.Save("a", "s", 1, runtime))

	cache.Delete("a", "one")
	require.Nil(t, cache.Get("a", "one"))
}
