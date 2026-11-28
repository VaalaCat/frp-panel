package streamlog

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAgentLogSubscriptionLifecycle(t *testing.T) {
	manager := NewAgentLogManager()
	first, err := manager.Subscribe("agent-a", "logs-1")
	require.NoError(t, err)
	defer manager.StopIfCurrent("agent-a", first)
	_, err = manager.Subscribe("agent-a", "logs-1")
	require.Error(t, err)
	other, err := manager.Subscribe("agent-b", "logs-b")
	require.NoError(t, err)
	defer manager.StopIfCurrent("agent-b", other)
	_, err = manager.Attach("agent-b", "logs-1")
	require.Error(t, err)
	attached, err := manager.Attach("agent-a", "logs-1")
	require.NoError(t, err)
	require.Same(t, first, attached)
	_, err = manager.Attach("agent-a", "logs-1")
	require.Error(t, err)
	require.True(t, first.Push("first log"))
	require.Equal(t, "first log", receiveSubscriptionLog(t, first))
	require.True(t, manager.StopIfCurrent("agent-a", first))
	second, err := manager.Subscribe("agent-a", "logs-2")
	require.NoError(t, err)
	defer manager.StopIfCurrent("agent-a", second)
	require.False(t, manager.StopIfCurrent("agent-a", first))
	require.False(t, first.Push("late log"))
	require.True(t, second.Push("new log"))
	require.Equal(t, "new log", receiveSubscriptionLog(t, second))
	require.True(t, other.Push("other agent"))
	require.Equal(t, "other agent", receiveSubscriptionLog(t, other))
	done := make(chan struct{})
	go func() {
		for i := 0; i < CacheBufSize+1; i++ {
			second.Push("slow consumer")
		}
		close(done)
	}()
	requireSignalClosed(t, done, "full buffer must not block upload")
}
