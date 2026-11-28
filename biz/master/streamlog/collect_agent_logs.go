package streamlog

import (
	"fmt"
	"sync"
	"sync/atomic"

	"github.com/VaalaCat/frp-panel/services/app"
)

const CacheBufSize = 4096

type AgentLogManager struct {
	mu            sync.Mutex
	subscriptions map[logSubscriptionKey]*agentLogSubscription
}

type logSubscriptionKey struct{ agentID, sessionID string }

type agentLogSubscription struct {
	sessionID   string
	agentID     string
	attached    bool // 配对标记由 manager.mu 保护。
	logs        chan string
	done        chan struct{}
	stopOnce    sync.Once
	queuedBytes atomic.Int64
}

func (s *agentLogSubscription) Logs() <-chan string { return s.logs }

func (s *agentLogSubscription) Received(line string) { s.queuedBytes.Add(-int64(len(line))) }

func (s *agentLogSubscription) Done() <-chan struct{} { return s.done }

func (s *agentLogSubscription) stop() { s.stopOnce.Do(func() { close(s.done) }) }

func (s *agentLogSubscription) Push(line string) bool {
	if s.queuedBytes.Add(int64(len(line))) > 8<<20 {
		s.queuedBytes.Add(-int64(len(line)))
		s.stop()
		return false
	}
	select {
	case <-s.done:
		s.queuedBytes.Add(-int64(len(line)))
		return false
	default:
	}
	select {
	case <-s.done:
		s.queuedBytes.Add(-int64(len(line)))
		return false
	case s.logs <- line:
	default:
		s.queuedBytes.Add(-int64(len(line)))
		s.stop()
		return false
	}
	return true
}

func NewAgentLogManager() app.AgentLogManager {
	return &AgentLogManager{subscriptions: make(map[logSubscriptionKey]*agentLogSubscription)}
}

func (m *AgentLogManager) Subscribe(agentID, sessionID string) (app.AgentLogSubscription, error) {
	if agentID == "" || sessionID == "" {
		return nil, fmt.Errorf("agent and log session id are required")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	key := logSubscriptionKey{agentID, sessionID}
	if m.subscriptions[key] != nil {
		return nil, fmt.Errorf("agent log subscription is already active")
	}
	subscription := &agentLogSubscription{agentID: agentID, sessionID: sessionID, logs: make(chan string, CacheBufSize), done: make(chan struct{})}
	m.subscriptions[key] = subscription
	return subscription, nil
}

func (m *AgentLogManager) Attach(agentID, sessionID string) (app.AgentLogSubscription, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	subscription := m.subscriptions[logSubscriptionKey{agentID, sessionID}]
	if subscription == nil || subscription.sessionID != sessionID || subscription.attached {
		return nil, fmt.Errorf("no pending agent log subscription")
	}
	subscription.attached = true
	return subscription, nil
}

func (m *AgentLogManager) StopIfCurrent(agentID string, subscription app.AgentLogSubscription) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	expected, ok := subscription.(*agentLogSubscription)
	if !ok || expected.agentID != agentID {
		return false
	}
	key := logSubscriptionKey{agentID, expected.sessionID}
	current := m.subscriptions[key]
	if current == nil || current != subscription {
		return false
	}
	delete(m.subscriptions, key)
	current.stop()
	return true
}
