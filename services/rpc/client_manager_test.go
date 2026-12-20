package rpc

import (
	"context"
	"errors"
	"io"
	"net"
	"testing"
	"time"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/peer"
)

type registryTestAddr string

func (registryTestAddr) Network() string  { return "tcp" }
func (a registryTestAddr) String() string { return string(a) }

type registryTestStream struct {
	grpc.ServerStream
	ctx context.Context
}

func (*registryTestStream) Send(*pb.MasterMessage) error { return nil }
func (*registryTestStream) Recv() (*pb.AgentMessage, error) {
	return nil, io.EOF
}
func (s *registryTestStream) Context() context.Context { return s.ctx }

func newRegistryTestConnector(agentID, sessionID, addr string) *defs.Connector {
	ctx := peer.NewContext(context.Background(), &peer.Peer{Addr: net.Addr(registryTestAddr(addr))})
	return defs.NewConnector(agentID, sessionID, &registryTestStream{ctx: ctx})
}

func TestRegisterFailedAcknowledgementKeepsCurrentConnection(t *testing.T) {
	// 1. 第二次注册的确认失败，保留当前连接。
	manager := NewControlConnections()
	current := defs.NewConnector("a1", "old", nil)
	require.NoError(t, manager.Register(current, func() error { return nil }))
	replacement := defs.NewConnector("a1", "new", nil)
	ackErr := errors.New("ack failed")
	require.ErrorIs(t, manager.Register(replacement, func() error { return ackErr }), ackErr)
	require.Same(t, current, manager.Get("a1"))
	require.NoError(t, current.TerminalError())
}

func TestPublishReplacementTerminatesOldConnection(t *testing.T) {
	manager := NewControlConnections()
	old := defs.NewConnector("a1", "old", nil)
	replacement := defs.NewConnector("a1", "new", nil)
	other := defs.NewConnector("a2", "other", nil)
	manager.Publish(old)
	manager.Publish(other)
	manager.Publish(replacement)
	require.ErrorIs(t, old.TerminalError(), defs.ErrConnectorGenerationEnded)
	require.Same(t, replacement, manager.Get("a1"))
	require.NoError(t, other.TerminalError())
	require.False(t, manager.RemoveIfCurrent("a1", old))
	require.True(t, manager.RemoveIfCurrent("a1", replacement))
	require.Nil(t, manager.Get("a1"))
	require.Same(t, other, manager.Get("a2"))
}

func TestControlConnectionsStatusAndInvalidPublication(t *testing.T) {
	manager := NewControlConnections()
	for _, invalid := range []*defs.Connector{nil, defs.NewConnector("", "s", nil), defs.NewConnector("a1", "", nil)} {
		manager.Publish(invalid)
	}
	require.False(t, manager.AgentConnection("a1").GetOnline())
	connector := defs.NewConnector("a1", "s", nil)
	connector.UpdateLastSeenAt(time.UnixMilli(1234))
	manager.Publish(connector)
	manager.Publish(connector)
	require.NoError(t, connector.TerminalError())
	info := manager.AgentConnection("a1")
	require.True(t, info.GetOnline())
	require.Equal(t, "s", info.GetSessionId())
	require.EqualValues(t, 1234, info.GetLastSeenAtMs())
	connector.Terminate(nil)
	require.False(t, manager.AgentConnection("a1").GetOnline())
	require.Empty(t, ConnectorAddr(nil))
}

func TestControlConnectionsQueriesFollowReplacement(t *testing.T) {
	manager := NewControlConnections()
	first := newRegistryTestConnector("a1", "old", "old.example:1001")
	other := newRegistryTestConnector("a2", "other", "other.example:2001")
	first.ConnectedAt = time.Unix(10, 0)
	first.UpdateLastSeenAt(time.Unix(30, 0))
	other.ConnectedAt = time.Unix(20, 0)
	other.UpdateLastSeenAt(time.Unix(40, 0))
	manager.Publish(first)
	manager.Publish(other)

	require.Equal(t, "old.example:1001", manager.AgentAddr("a1"))
	connectedAt, ok := manager.ConnectTime("a1")
	require.True(t, ok)
	require.Equal(t, time.Unix(10, 0), connectedAt)
	seen, ok := manager.GetLastSeenAt("a1")
	require.True(t, ok)
	require.Equal(t, time.Unix(30, 0), seen)

	replacement := newRegistryTestConnector("a1", "new", "new.example:1002")
	replacement.ConnectedAt = time.Unix(50, 0)
	replacement.UpdateLastSeenAt(time.Unix(60, 0))
	manager.Publish(replacement)
	first.UpdateLastSeenAt(time.Unix(90, 0))
	require.False(t, manager.RemoveIfCurrent("a1", first))

	for _, tc := range []struct {
		id          string
		addr        string
		connectedAt int64
		seen        int64
	}{
		{"a1", "new.example:1002", 50, 60},
		{"a2", "other.example:2001", 20, 40},
	} {
		t.Run(tc.id, func(t *testing.T) {
			require.Equal(t, tc.addr, manager.AgentAddr(tc.id))
			connectedAt, ok := manager.ConnectTime(tc.id)
			require.True(t, ok)
			require.Equal(t, time.Unix(tc.connectedAt, 0), connectedAt)
			seen, ok := manager.GetLastSeenAt(tc.id)
			require.True(t, ok)
			require.Equal(t, time.Unix(tc.seen, 0), seen)
		})
	}
}

func TestControlConnectionsQueriesMissingConnection(t *testing.T) {
	manager := NewControlConnections()
	connector := newRegistryTestConnector("removed", "s", "old.example:1001")
	manager.Publish(connector)
	require.True(t, manager.RemoveIfCurrent("removed", connector))
	for _, id := range []string{"", "missing", "removed"} {
		t.Run(id, func(t *testing.T) {
			require.Empty(t, manager.AgentAddr(id))
			connectedAt, ok := manager.ConnectTime(id)
			require.False(t, ok)
			require.True(t, connectedAt.IsZero())
			seen, ok := manager.GetLastSeenAt(id)
			require.False(t, ok)
			require.True(t, seen.IsZero())
		})
	}
}

func TestControlConnectionsAddressWithoutPeer(t *testing.T) {
	for _, tc := range []struct {
		name string
		ctx  context.Context
	}{
		{"no peer", context.Background()},
		{"nil peer", peer.NewContext(context.Background(), nil)},
		{"nil address", peer.NewContext(context.Background(), &peer.Peer{})},
	} {
		t.Run(tc.name, func(t *testing.T) {
			manager := NewControlConnections()
			manager.Publish(defs.NewConnector("a1", "s", &registryTestStream{ctx: tc.ctx}))
			require.Empty(t, manager.AgentAddr("a1"))
		})
	}
}
