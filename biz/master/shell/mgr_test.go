package shell

import (
	"context"
	"testing"
	"time"

	"github.com/VaalaCat/frp-panel/pb"
	"github.com/stretchr/testify/require"
)

type pairedPTYStream struct{ pb.Master_PTYConnectServer }

func TestPTYConnectAgentPairing(t *testing.T) {
	manager := NewPTYMgr()
	require.NoError(t, manager.Reserve("pty-1", "agent-a"))
	require.Error(t, manager.Reserve("pty-1", "agent-a"))
	_, err := manager.Attach("pty-1", "agent-b", &pairedPTYStream{})
	require.Error(t, err)
	stream := &pairedPTYStream{}
	done, err := manager.Attach("pty-1", "agent-a", stream)
	require.NoError(t, err)
	_, err = manager.Attach("pty-1", "agent-a", &pairedPTYStream{})
	require.Error(t, err)
	got, err := manager.WaitForStream(context.Background(), "pty-1")
	require.NoError(t, err)
	require.Same(t, stream, got)
	manager.Cancel("pty-1")
	manager.Cancel("pty-1")
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("session did not close")
	}
	_, err = manager.Attach("pty-1", "agent-a", &pairedPTYStream{})
	require.Error(t, err)
	_, err = manager.WaitForStream(context.Background(), "pty-1")
	require.Error(t, err)
	require.NoError(t, manager.Reserve("pending", "agent-a"))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = manager.WaitForStream(ctx, "pending")
	require.ErrorIs(t, err, context.Canceled)
	manager.Cancel("pending")
}
