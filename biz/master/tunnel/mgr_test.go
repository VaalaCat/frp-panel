package tunnel

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/VaalaCat/frp-panel/pb"
	"github.com/sourcegraph/conc"
)

const (
	managerTestTimeout      = time.Second
	waiterObservationWindow = 50 * time.Millisecond
)

type tunnelServerStub struct {
	pb.Master_TunnelServer
}

type sessionWaiter struct {
	result <-chan struct{}
}

func assertWaiterDone(t *testing.T, waiter *sessionWaiter) {
	t.Helper()
	select {
	case <-waiter.result:
	case <-time.After(managerTestTimeout):
		t.Fatal("session done channel remained blocked")
	}
}

type manualScheduler struct {
	mu    sync.Mutex
	tasks []*manualTimer
}

type manualTimer struct {
	scheduler *manualScheduler
	delay     time.Duration
	callback  func()
	stopped   bool
	fired     bool
}

func (s *manualScheduler) AfterFunc(delay time.Duration, callback func()) tunnelTimer {
	s.mu.Lock()
	defer s.mu.Unlock()

	timer := &manualTimer{scheduler: s, delay: delay, callback: callback}
	s.tasks = append(s.tasks, timer)
	return timer
}

func (s *manualScheduler) fire(t *testing.T, index int, forceStopped bool) {
	t.Helper()

	s.mu.Lock()
	if index < 0 || index >= len(s.tasks) {
		s.mu.Unlock()
		t.Fatalf("scheduler task index %d out of range", index)
	}
	timer := s.tasks[index]
	if timer.fired {
		s.mu.Unlock()
		t.Fatalf("scheduler task %d already fired", index)
	}
	if timer.stopped && !forceStopped {
		s.mu.Unlock()
		t.Fatalf("scheduler task %d is stopped", index)
	}
	timer.fired = true
	callback := timer.callback
	s.mu.Unlock()

	callback()
}

func (s *manualScheduler) callback(t *testing.T, index int) func() {
	t.Helper()

	s.mu.Lock()
	defer s.mu.Unlock()
	if index < 0 || index >= len(s.tasks) {
		t.Fatalf("scheduler task index %d out of range", index)
	}
	return s.tasks[index].callback
}

func (s *manualScheduler) taskDelay(t *testing.T, index int) time.Duration {
	t.Helper()

	s.mu.Lock()
	defer s.mu.Unlock()
	if index < 0 || index >= len(s.tasks) {
		t.Fatalf("scheduler task index %d out of range", index)
	}
	return s.tasks[index].delay
}

func (t *manualTimer) Stop() bool {
	t.scheduler.mu.Lock()
	defer t.scheduler.mu.Unlock()
	if t.stopped || t.fired {
		return false
	}
	t.stopped = true
	return true
}

type observingContext struct {
	context.Context
	observed    chan struct{}
	release     chan struct{}
	done        chan struct{}
	observeOnce sync.Once
	releaseOnce sync.Once
}

func newObservingContext() *observingContext {
	return &observingContext{
		Context:  context.Background(),
		observed: make(chan struct{}),
		release:  make(chan struct{}),
		done:     make(chan struct{}),
	}
}

func (c *observingContext) Done() <-chan struct{} {
	c.observeOnce.Do(func() { close(c.observed) })
	<-c.release
	return c.done
}

func (c *observingContext) allowSelect() {
	c.releaseOnce.Do(func() { close(c.release) })
}

type streamWaitResult struct {
	stream pb.Master_TunnelServer
	err    error
}

type streamWaiter struct {
	ctx       *observingContext
	result    chan streamWaitResult
	waitGroup conc.WaitGroup
}

func startStreamWaiter(t *testing.T, mgr *TunnelMgr, sessionID string) *streamWaiter {
	t.Helper()

	waiter := &streamWaiter{
		ctx:    newObservingContext(),
		result: make(chan streamWaitResult, 1),
	}
	waiter.waitGroup.Go(func() {
		stream, err := mgr.WaitForStream(waiter.ctx, sessionID)
		waiter.result <- streamWaitResult{stream: stream, err: err}
	})

	select {
	case <-waiter.ctx.observed:
	case <-time.After(managerTestTimeout):
		t.Fatalf("WaitForStream(%q) did not begin waiting", sessionID)
	}
	select {
	case result := <-waiter.result:
		t.Fatalf("WaitForStream(%q) returned early: stream=%v err=%v", sessionID, result.stream, result.err)
	default:
	}

	t.Cleanup(func() {
		waiter.ctx.allowSelect()
		mgr.Cancel(sessionID)
		waiter.waitGroup.Wait()
	})
	return waiter
}

func awaitStreamWaiter(t *testing.T, waiter *streamWaiter) streamWaitResult {
	t.Helper()
	waiter.ctx.allowSelect()
	select {
	case result := <-waiter.result:
		waiter.waitGroup.Wait()
		return result
	case <-time.After(managerTestTimeout):
		t.Fatal("WaitForStream() remained blocked")
		return streamWaitResult{}
	}
}

func TestNewTunnelMgrUsesThirtySecondLifecycleLimits(t *testing.T) {
	if defaultPairingTTL != 30*time.Second {
		t.Fatalf("default pairing TTL = %s, want 30s", defaultPairingTTL)
	}
	if defaultTombstoneTTL != 30*time.Second {
		t.Fatalf("default tombstone TTL = %s, want 30s", defaultTombstoneTTL)
	}
}

func TestTunnelMgrReserveAttachAndWaitForStream(t *testing.T) {
	mgr, scheduler := newManualTunnelMgr(t)
	stream := &tunnelServerStub{}

	if err := mgr.Reserve("session-1", "client-1"); err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	waiter := startStreamWaiter(t, mgr, "session-1")
	done, err := mgr.Attach("session-1", "client-1", stream)
	if err != nil {
		t.Fatalf("Attach() error = %v", err)
	}
	result := awaitStreamWaiter(t, waiter)
	if result.err != nil {
		t.Fatalf("WaitForStream() error = %v", result.err)
	}
	if result.stream != stream {
		t.Fatal("WaitForStream() returned a different stream")
	}

	// Simulate a pairing callback already queued before Attach stopped its timer.
	scheduler.fire(t, 0, true)
	loaded, err := mgr.WaitForStream(context.Background(), "session-1")
	if err != nil {
		t.Fatalf("stale pairing callback removed attached session: %v", err)
	}
	if loaded != stream {
		t.Fatal("stale pairing callback replaced the attached stream")
	}
	select {
	case <-done:
		t.Fatal("attached session done channel closed before Cancel()")
	default:
	}
}

func TestTunnelMgrRejectsInvalidReserveAndAttachInputs(t *testing.T) {
	tests := []struct {
		name    string
		reserve bool
		session string
		client  string
		stream  pb.Master_TunnelServer
		prepare func(*testing.T, *TunnelMgr)
	}{
		{name: "reserve empty session", reserve: true, client: "client-1"},
		{name: "reserve empty client", reserve: true, session: "session-1"},
		{name: "attach empty session", client: "client-1", stream: &tunnelServerStub{}},
		{name: "attach empty client", session: "session-1", stream: &tunnelServerStub{}},
		{name: "attach nil stream", session: "session-1", client: "client-1"},
		{name: "attach unknown session", session: "missing", client: "client-1", stream: &tunnelServerStub{}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mgr, _ := newManualTunnelMgr(t)
			if tt.prepare != nil {
				tt.prepare(t, mgr)
			}
			if tt.reserve {
				if err := mgr.Reserve(tt.session, tt.client); err == nil {
					t.Fatal("Reserve() error = nil, want validation error")
				}
				return
			}
			if _, err := mgr.Attach(tt.session, tt.client, tt.stream); err == nil {
				t.Fatal("Attach() error = nil, want validation error")
			}
		})
	}
}

func TestTunnelMgrDuplicateReserveDoesNotReplaceExpectedClient(t *testing.T) {
	mgr, _ := newManualTunnelMgr(t)
	if err := mgr.Reserve("session-1", "client-1"); err != nil {
		t.Fatalf("first Reserve() error = %v", err)
	}
	if err := mgr.Reserve("session-1", "client-2"); err == nil {
		t.Fatal("duplicate Reserve() error = nil")
	}
	if _, err := mgr.Attach("session-1", "client-2", &tunnelServerStub{}); err == nil {
		t.Fatal("duplicate Reserve() replaced expected client")
	}
	if _, err := mgr.Attach("session-1", "client-1", &tunnelServerStub{}); err != nil {
		t.Fatalf("original expected client could not Attach(): %v", err)
	}
}

func TestTunnelMgrWrongClientDoesNotConsumeReservation(t *testing.T) {
	mgr, _ := newManualTunnelMgr(t)
	if err := mgr.Reserve("session-1", "client-1"); err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	if _, err := mgr.Attach("session-1", "client-2", &tunnelServerStub{}); err == nil {
		t.Fatal("wrong client Attach() error = nil")
	}
	if _, err := mgr.Attach("session-1", "client-1", &tunnelServerStub{}); err != nil {
		t.Fatalf("correct client could not Attach() after wrong client: %v", err)
	}
}

func TestTunnelMgrRejectsDuplicateCanceledAndExpiredAttach(t *testing.T) {
	t.Run("duplicate", func(t *testing.T) {
		mgr, _ := newManualTunnelMgr(t)
		if err := mgr.Reserve("session-1", "client-1"); err != nil {
			t.Fatalf("Reserve() error = %v", err)
		}
		if _, err := mgr.Attach("session-1", "client-1", &tunnelServerStub{}); err != nil {
			t.Fatalf("first Attach() error = %v", err)
		}
		if _, err := mgr.Attach("session-1", "client-1", &tunnelServerStub{}); err == nil {
			t.Fatal("duplicate Attach() error = nil")
		}
	})

	t.Run("canceled", func(t *testing.T) {
		mgr, _ := newManualTunnelMgr(t)
		if err := mgr.Reserve("session-1", "client-1"); err != nil {
			t.Fatalf("Reserve() error = %v", err)
		}
		mgr.Cancel("session-1")
		if _, err := mgr.Attach("session-1", "client-1", &tunnelServerStub{}); err == nil {
			t.Fatal("canceled Attach() error = nil")
		}
	})

	t.Run("expired", func(t *testing.T) {
		mgr, scheduler := newManualTunnelMgr(t)
		if err := mgr.Reserve("session-1", "client-1"); err != nil {
			t.Fatalf("Reserve() error = %v", err)
		}
		scheduler.fire(t, 0, false)
		if _, err := mgr.Attach("session-1", "client-1", &tunnelServerStub{}); err == nil {
			t.Fatal("expired Attach() error = nil")
		}
	})
}

func TestTunnelMgrPendingExpiryWakesExistingWaiterAndAllowsReuse(t *testing.T) {
	mgr, scheduler := newManualTunnelMgr(t)
	if err := mgr.Reserve("session-1", "client-1"); err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	waiter := startStreamWaiter(t, mgr, "session-1")

	scheduler.fire(t, 0, false)
	result := awaitStreamWaiter(t, waiter)
	if result.err == nil || !strings.Contains(result.err.Error(), "expired") {
		t.Fatalf("WaitForStream() error = %v, want expired error", result.err)
	}
	if result.stream != nil {
		t.Fatal("expired WaitForStream() returned a stream")
	}
	if err := mgr.Reserve("session-1", "client-2"); err != nil {
		t.Fatalf("Reserve() after expiry error = %v", err)
	}
}

func TestTunnelMgrCancelAttachedClosesDoneClearsStreamAndExpiresTombstone(t *testing.T) {
	mgr, scheduler := newManualTunnelMgr(t)
	if err := mgr.Reserve("session-1", "client-1"); err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	done, err := mgr.Attach("session-1", "client-1", &tunnelServerStub{})
	if err != nil {
		t.Fatalf("Attach() error = %v", err)
	}
	pairingCallback := scheduler.callback(t, 0)

	mgr.Cancel("session-1")
	mgr.Cancel("session-1")
	select {
	case <-done:
	case <-time.After(managerTestTimeout):
		t.Fatal("Cancel() did not close attached done channel")
	}
	if _, err := mgr.WaitForStream(context.Background(), "session-1"); err == nil {
		t.Fatal("WaitForStream() returned canceled stream")
	}
	if sessionStream(t, mgr, "session-1") != nil {
		t.Fatal("Cancel() retained attached gRPC stream")
	}
	if _, err := mgr.Attach("session-1", "client-1", &tunnelServerStub{}); err == nil {
		t.Fatal("late Attach() succeeded during tombstone window")
	}

	if got := scheduler.taskDelay(t, 1); got != testTombstoneTTL {
		t.Fatalf("tombstone delay = %s, want %s", got, testTombstoneTTL)
	}
	scheduler.fire(t, 1, false)
	if err := mgr.Reserve("session-1", "client-2"); err != nil {
		t.Fatalf("Reserve() after tombstone expiry error = %v", err)
	}

	// A callback from the old generation must not expire the reused key.
	pairingCallback()
	if _, err := mgr.Attach("session-1", "client-2", &tunnelServerStub{}); err != nil {
		t.Fatalf("stale callback deleted reused reservation: %v", err)
	}
}

func TestTunnelMgrWaitForStreamContextCancelDoesNotConsumeReservation(t *testing.T) {
	mgr, _ := newManualTunnelMgr(t)
	if err := mgr.Reserve("session-1", "client-1"); err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := mgr.WaitForStream(ctx, "session-1"); !errors.Is(err, context.Canceled) {
		t.Fatalf("WaitForStream() error = %v, want context.Canceled", err)
	}
	if _, err := mgr.Attach("session-1", "client-1", &tunnelServerStub{}); err != nil {
		t.Fatalf("context cancellation consumed reservation: %v", err)
	}
}

func TestTunnelMgrUnknownWaitAndCancel(t *testing.T) {
	mgr, _ := newManualTunnelMgr(t)
	if _, err := mgr.WaitForStream(context.Background(), "missing"); err == nil {
		t.Fatal("WaitForStream() unknown session error = nil")
	}
	mgr.Cancel("missing")
	if err := mgr.Reserve("missing", "client-1"); err != nil {
		t.Fatalf("Cancel() created an unknown tombstone: %v", err)
	}
}

func TestTunnelMgrAttachCancelLinearization(t *testing.T) {
	for iteration := range 256 {
		mgr, _ := newManualTunnelMgr(t)
		sessionID := "session-race"
		if err := mgr.Reserve(sessionID, "client-1"); err != nil {
			t.Fatalf("iteration %d Reserve() error = %v", iteration, err)
		}

		start := make(chan struct{})
		attachResult := make(chan struct {
			done <-chan struct{}
			err  error
		}, 1)
		var waitGroup conc.WaitGroup
		waitGroup.Go(func() {
			<-start
			done, err := mgr.Attach(sessionID, "client-1", &tunnelServerStub{})
			attachResult <- struct {
				done <-chan struct{}
				err  error
			}{done: done, err: err}
		})
		waitGroup.Go(func() {
			<-start
			mgr.Cancel(sessionID)
		})
		close(start)
		waitGroup.Wait()

		result := <-attachResult
		if result.err == nil {
			select {
			case <-result.done:
			default:
				t.Fatalf("iteration %d: Attach won but Cancel did not close done", iteration)
			}
		} else {
			if result.done != nil {
				t.Fatalf("iteration %d: rejected Attach returned non-nil done", iteration)
			}
			if !strings.Contains(result.err.Error(), "not pending") {
				t.Fatalf("iteration %d: Cancel-wins Attach error = %v, want not-pending error", iteration, result.err)
			}
		}
		if _, err := mgr.Attach(sessionID, "client-1", &tunnelServerStub{}); err == nil {
			t.Fatalf("iteration %d: post-race Attach succeeded", iteration)
		}
	}
}

const (
	testPairingTTL   = time.Minute
	testTombstoneTTL = 2 * time.Minute
)

func newManualTunnelMgr(t *testing.T) (*TunnelMgr, *manualScheduler) {
	t.Helper()
	scheduler := &manualScheduler{}
	mgr := newTunnelMgr(testPairingTTL, testTombstoneTTL, scheduler)
	return mgr, scheduler
}

func newTestTunnelMgr(t *testing.T) *TunnelMgr {
	t.Helper()
	mgr, _ := newManualTunnelMgr(t)
	return mgr
}

func sessionStream(t *testing.T, mgr *TunnelMgr, sessionID string) pb.Master_TunnelServer {
	t.Helper()
	mgr.mu.Lock()
	defer mgr.mu.Unlock()
	session := mgr.sessions[sessionID]
	if session == nil {
		return nil
	}
	return session.stream
}

func sessionCount(t *testing.T, mgr *TunnelMgr) int {
	t.Helper()
	mgr.mu.Lock()
	defer mgr.mu.Unlock()
	return len(mgr.sessions)
}
