package tunnel

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
)

const (
	defaultPairingTTL   = 30 * time.Second
	defaultTombstoneTTL = 30 * time.Second
)

type sessionState uint8

const (
	sessionPending sessionState = iota
	sessionAttached
	sessionCanceled
	sessionExpired
)

type tunnelTimer interface {
	Stop() bool
}

type tunnelScheduler interface {
	AfterFunc(time.Duration, func()) tunnelTimer
}

type realTunnelScheduler struct{}

func (realTunnelScheduler) AfterFunc(delay time.Duration, callback func()) tunnelTimer {
	return time.AfterFunc(delay, callback)
}

type session struct {
	expectedAgentID string
	stream          pb.Master_TunnelServer
	ready           chan struct{}
	done            chan struct{}
	state           sessionState
	pairingTimer    tunnelTimer
	tombstoneTimer  tunnelTimer
}

type TunnelMgr struct {
	mu           sync.Mutex
	sessions     map[string]*session
	pairingTTL   time.Duration
	tombstoneTTL time.Duration
	scheduler    tunnelScheduler
}

func (m *TunnelMgr) Reserve(sessionID, expectedAgentID string) error {
	if sessionID == "" {
		return fmt.Errorf("tunnel session id is required")
	}
	if expectedAgentID == "" {
		return fmt.Errorf("expected tunnel agent id is required")
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.sessions[sessionID]; exists {
		return fmt.Errorf("tunnel session already reserved")
	}

	reserved := &session{
		expectedAgentID: expectedAgentID,
		ready:           make(chan struct{}),
		done:            make(chan struct{}),
		state:           sessionPending,
	}
	m.sessions[sessionID] = reserved
	reserved.pairingTimer = m.scheduler.AfterFunc(m.pairingTTL, func() {
		m.expirePending(sessionID, reserved)
	})
	return nil
}

func (m *TunnelMgr) Attach(
	sessionID string,
	authenticatedAgentID string,
	stream pb.Master_TunnelServer,
) (<-chan struct{}, error) {
	if sessionID == "" {
		return nil, fmt.Errorf("tunnel session id is required")
	}
	if authenticatedAgentID == "" {
		return nil, fmt.Errorf("authenticated tunnel agent id is required")
	}
	if stream == nil {
		return nil, fmt.Errorf("tunnel stream is required")
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	reserved, exists := m.sessions[sessionID]
	if !exists {
		return nil, fmt.Errorf("tunnel session is unknown")
	}
	if reserved.state != sessionPending {
		return nil, fmt.Errorf("tunnel session is not pending")
	}
	if reserved.expectedAgentID != authenticatedAgentID {
		return nil, fmt.Errorf("tunnel session belongs to a different agent")
	}

	reserved.state = sessionAttached
	reserved.stream = stream
	if reserved.pairingTimer != nil {
		reserved.pairingTimer.Stop()
	}
	close(reserved.ready)
	return reserved.done, nil
}

func (m *TunnelMgr) WaitForStream(
	ctx context.Context,
	sessionID string,
) (pb.Master_TunnelServer, error) {
	if ctx == nil {
		return nil, fmt.Errorf("wait context is required")
	}

	m.mu.Lock()
	reserved, exists := m.sessions[sessionID]
	if !exists {
		m.mu.Unlock()
		return nil, fmt.Errorf("tunnel session is unknown")
	}
	if reserved.state != sessionPending {
		stream, err := streamForSession(reserved)
		m.mu.Unlock()
		return stream, err
	}
	ready := reserved.ready
	done := reserved.done
	m.mu.Unlock()

	select {
	case <-ready:
		return m.streamAfterWake(reserved)
	case <-done:
		return m.streamAfterWake(reserved)
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (m *TunnelMgr) Cancel(sessionID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	reserved, exists := m.sessions[sessionID]
	if !exists || reserved.state == sessionCanceled || reserved.state == sessionExpired {
		return
	}

	if reserved.pairingTimer != nil {
		reserved.pairingTimer.Stop()
	}
	if reserved.state == sessionPending {
		close(reserved.ready)
	}
	reserved.state = sessionCanceled
	reserved.stream = nil
	close(reserved.done)
	reserved.tombstoneTimer = m.scheduler.AfterFunc(m.tombstoneTTL, func() {
		m.deleteCanceled(sessionID, reserved)
	})
}

func (m *TunnelMgr) streamAfterWake(reserved *session) (pb.Master_TunnelServer, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return streamForSession(reserved)
}

func streamForSession(reserved *session) (pb.Master_TunnelServer, error) {
	switch reserved.state {
	case sessionAttached:
		return reserved.stream, nil
	case sessionCanceled:
		return nil, fmt.Errorf("tunnel session is canceled")
	case sessionExpired:
		return nil, fmt.Errorf("tunnel session expired")
	default:
		return nil, fmt.Errorf("tunnel session is not attached")
	}
}

func (m *TunnelMgr) expirePending(sessionID string, expected *session) {
	m.mu.Lock()
	defer m.mu.Unlock()
	current, exists := m.sessions[sessionID]
	if !exists || current != expected || current.state != sessionPending {
		return
	}

	current.state = sessionExpired
	current.stream = nil
	close(current.ready)
	close(current.done)
	delete(m.sessions, sessionID)
}

func (m *TunnelMgr) deleteCanceled(sessionID string, expected *session) {
	m.mu.Lock()
	defer m.mu.Unlock()
	current, exists := m.sessions[sessionID]
	if !exists || current != expected || current.state != sessionCanceled {
		return
	}
	delete(m.sessions, sessionID)
}

func NewTunnelMgr() app.TunnelMgr {
	return newTunnelMgr(defaultPairingTTL, defaultTombstoneTTL, realTunnelScheduler{})
}

func newTunnelMgr(
	pairingTTL time.Duration,
	tombstoneTTL time.Duration,
	scheduler tunnelScheduler,
) *TunnelMgr {
	return &TunnelMgr{
		sessions:     make(map[string]*session),
		pairingTTL:   pairingTTL,
		tombstoneTTL: tombstoneTTL,
		scheduler:    scheduler,
	}
}
