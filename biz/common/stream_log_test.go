package common

import (
	"context"
	"encoding/json"
	"io"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/VaalaCat/frp-panel/utils/logger"
	"github.com/sirupsen/logrus"
	logrustest "github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/require"
)

func TestAgentLogLiveRecordsWaitForHistory(t *testing.T) {
	log := logrus.New()
	log.SetOutput(io.Discard)
	history, err := logger.OpenLogHistory(t.TempDir(), 64<<20)
	require.NoError(t, err)
	manager := NewHookMgr(log)
	manager.SetHistory(history)
	defer manager.Close()
	log.Info("saved before subscription")
	started, release := make(chan struct{}), make(chan struct{})
	frames := make(chan logger.LogFrame, 3)
	require.NoError(t, manager.Start(context.Background(), "history-first", nil, func(raw string) error {
		var frame logger.LogFrame
		if err := json.Unmarshal([]byte(raw), &frame); err != nil {
			return err
		}
		if frame.Type == "history" {
			close(started)
			<-release
		}
		frames <- frame
		return nil
	}, func() {}))
	<-started
	log.Info("arrived while sending history")
	close(release)
	for _, kind := range []string{"history", "log"} {
		select {
		case frame := <-frames:
			require.Equal(t, kind, frame.Type)
			require.Len(t, frame.Entries, 1)
		case <-time.After(time.Second):
			t.Fatal("missing history or queued live log")
		}
	}
	require.Error(t, manager.Start(context.Background(), "bad-query", &logger.LogQuery{Before: "invalid"}, func(string) error { return nil }, func() {}))
	manager.Stop("bad-query")
	require.NoError(t, manager.Start(context.Background(), "bad-query", nil, func(string) error { return nil }, func() {}))
}

func TestAgentLogHistoryAndIndependentSubscriptions(t *testing.T) {
	log := logrus.New()
	log.SetOutput(io.Discard)
	log.SetFormatter(logger.NewCustomFormatter(false, true))
	history, err := logger.OpenLogHistory(filepath.Join(t.TempDir(), "logs"), 64<<20)
	require.NoError(t, err)
	manager := NewHookMgr(log)
	manager.SetHistory(history)
	defer manager.Close()
	log.WithField("pkg", "frp").Info("before anyone subscribed\n  中文原文")
	first, second := make(chan string, 8), make(chan string, 8)
	require.NoError(t, manager.Start(context.Background(), "one", nil, func(line string) error { first <- line; return nil }, func() {}))
	require.NoError(t, manager.Start(context.Background(), "two", nil, func(line string) error { second <- line; return nil }, func() {}))
	for _, input := range []chan string{first, second} {
		select {
		case raw := <-input:
			var frame logger.LogFrame
			require.NoError(t, json.Unmarshal([]byte(raw), &frame))
			require.Equal(t, "history", frame.Type)
			require.Contains(t, frame.Entries[0].Raw, "before anyone subscribed\n  中文原文")
		case <-time.After(time.Second):
			t.Fatal("history not sent")
		}
	}
	manager.Stop("one")
	log.Info("still delivered to two")
	select {
	case raw := <-second:
		require.Contains(t, raw, "still delivered to two")
	case <-time.After(time.Second):
		t.Fatal("one close stopped the other subscription")
	}
}

func TestAgentLogHistoryFailureReachesSubscriber(t *testing.T) {
	log := logrus.New()
	log.SetOutput(io.Discard)
	history, err := logger.OpenLogHistory(t.TempDir(), 64<<20)
	require.NoError(t, err)
	manager := NewHookMgr(log)
	manager.SetHistory(history)
	defer manager.Close()
	frames := make(chan string, 2)
	require.NoError(t, manager.Start(context.Background(), "failure", nil, func(frame string) error { frames <- frame; return nil }, func() {}))
	<-frames
	require.NoError(t, history.Close())
	require.Error(t, manager.(*HookMgr).Fire(logrus.NewEntry(log)))
	select {
	case frame := <-frames:
		require.Contains(t, frame, `"type":"error"`)
		require.Contains(t, frame, "log history is closed")
	case <-time.After(time.Second):
		t.Fatal("storage error was hidden from subscriber")
	}
}

func TestAgentLogHookLifecycle(t *testing.T) {
	log := logrus.New()
	log.SetOutput(io.Discard)
	local := logrustest.NewLocal(log)
	manager := NewHookMgr(log)
	defer manager.Close()
	lines := make(chan string, 4)
	var closed atomic.Int32
	require.NoError(t, manager.Start(context.Background(), "logs-1", &logger.LogQuery{Packages: []string{"frp"}}, func(line string) error { lines <- line; return nil }, func() { closed.Add(1) }))
	require.Error(t, manager.Start(context.Background(), "logs-1", nil, func(string) error { return nil }, func() {}))
	log.WithField("pkg", "wg").Info("excluded")
	log.WithField("pkg", "frp").Info("included")
	select {
	case line := <-lines:
		require.Contains(t, line, "included")
	case <-time.After(time.Second):
		t.Fatal("filtered log missing")
	}
	manager.Stop("old-id")
	log.WithField("pkg", "frp").Info("still active")
	select {
	case line := <-lines:
		require.Contains(t, line, "still active")
	case <-time.After(time.Second):
		t.Fatal("wrong ID stopped current subscription")
	}
	manager.Stop("logs-1")
	manager.Stop("logs-1")
	require.EqualValues(t, 1, closed.Load())
	require.NoError(t, manager.Start(context.Background(), "logs-2", nil, func(line string) error { lines <- line; return nil }, func() {}))
	manager.Stop("logs-1")
	log.Info("new subscription")
	select {
	case line := <-lines:
		require.Contains(t, line, "new subscription")
	case <-time.After(time.Second):
		t.Fatal("new subscription lost")
	}
	manager.Close()
	manager.Close()
	log.Info("local after close")
	require.Equal(t, "local after close", local.LastEntry().Message)
	require.Len(t, local.AllEntries(), 5)
}

func TestAgentLogHookCancellationAndSendFailure(t *testing.T) {
	for _, mode := range []string{"cancel", "send failure"} {
		t.Run(mode, func(t *testing.T) {
			log := logrus.New()
			log.SetOutput(io.Discard)
			manager := NewHookMgr(log)
			defer manager.Close()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			started := make(chan struct{})
			closed := make(chan struct{})
			require.NoError(t, manager.Start(ctx, "logs-1", nil, func(string) error {
				close(started)
				if mode == "cancel" {
					<-closed
				}
				return io.ErrClosedPipe
			}, func() { close(closed) }))
			log.Info("send")
			select {
			case <-started:
			case <-time.After(time.Second):
				t.Fatal("sender not started")
			}
			if mode == "cancel" {
				cancel()
			}
			select {
			case <-closed:
			case <-time.After(time.Second):
				t.Fatal("cancel or send failure did not close the stream")
			}
			finished := make(chan struct{})
			go func() { manager.Stop("logs-1"); close(finished) }()
			select {
			case <-finished:
			case <-time.After(time.Second):
				t.Fatal("log sender stuck during cleanup")
			}
			require.NoError(t, manager.Start(context.Background(), "logs-2", nil, func(string) error { return nil }, func() {}))
		})
	}
}

func TestAgentLogWithoutHistoryUsesProtocolFrames(t *testing.T) {
	log := logrus.New()
	log.SetOutput(io.Discard)
	manager := NewHookMgrWithHistory(log, filepath.Join(t.TempDir(), "missing"), -1)
	t.Cleanup(manager.Close)
	require.Error(t, manager.OpenHistory())
	live := make(chan string, 2)
	old := make(chan string, 2)
	require.NoError(t, manager.Start(context.Background(), "live", nil, func(line string) error { live <- line; return nil }, func() {}))
	require.NoError(t, manager.Start(context.Background(), "history", &logger.LogQuery{HistoryOnly: true}, func(line string) error { old <- line; return nil }, func() {}))
	log.WithField("pkg", "agent").Warn("first live log")
	log.WithField("pkg", "agent").Warn("second live log")
	receive := func(ch <-chan string) logger.LogFrame {
		t.Helper()
		select {
		case raw := <-ch:
			var frame logger.LogFrame
			require.NoError(t, json.Unmarshal([]byte(raw), &frame))
			require.NotNil(t, frame.Entries)
			return frame
		case <-time.After(time.Second):
			t.Fatal("log frame missing")
			return logger.LogFrame{}
		}
	}
	first, second := receive(live), receive(live)
	require.Equal(t, "log", first.Type)
	require.Equal(t, "log", second.Type)
	require.Len(t, first.Entries, 1)
	require.Len(t, second.Entries, 1)
	record := first.Entries[0]
	require.Regexp(t, `^0{20}:\d{20}$`, record.ID)
	require.Less(t, record.ID, second.Entries[0].ID)
	require.Contains(t, record.Raw, "first live log")
	require.Equal(t, "agent", record.Package)
	require.Equal(t, "warning", record.Level)
	require.Positive(t, record.Timestamp)
	page := receive(old)
	require.Equal(t, "history", page.Type)
	require.Empty(t, page.Entries)
	require.False(t, page.HasMore)
	require.Regexp(t, `^\d{20}:\d{20}$`, page.Before)
	select {
	case line := <-old:
		t.Fatalf("history-only subscriber received a live frame: %q", line)
	default:
	}
}
