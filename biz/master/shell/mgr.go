package shell

import (
	"context"
	"sync"

	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type ptySession struct {
	expectedAgentID string
	stream          pb.Master_PTYConnectServer
	ready           chan struct{}
	done            chan struct{}
}

type PTYMgr struct {
	mu       sync.Mutex
	sessions map[string]*ptySession
}

func (m *PTYMgr) Reserve(sessionID, expectedAgentID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if sessionID == "" || expectedAgentID == "" {
		return status.Error(codes.InvalidArgument, "session and agent required")
	}
	if _, exists := m.sessions[sessionID]; exists {
		return status.Error(codes.AlreadyExists, "pty session already reserved")
	}
	m.sessions[sessionID] = &ptySession{expectedAgentID: expectedAgentID, ready: make(chan struct{}), done: make(chan struct{})}
	return nil
}

func (m *PTYMgr) Attach(sessionID, authenticatedAgentID string, stream pb.Master_PTYConnectServer) (<-chan struct{}, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	session, exists := m.sessions[sessionID]
	if !exists {
		return nil, status.Error(codes.NotFound, "pty session not reserved")
	}
	if session.expectedAgentID != authenticatedAgentID {
		return nil, status.Error(codes.PermissionDenied, "pty agent mismatch")
	}
	if session.stream != nil {
		return nil, status.Error(codes.AlreadyExists, "pty session already attached")
	}
	if stream == nil {
		return nil, status.Error(codes.InvalidArgument, "pty stream required")
	}
	session.stream = stream
	close(session.ready)
	return session.done, nil
}

func (m *PTYMgr) WaitForStream(ctx context.Context, sessionID string) (pb.Master_PTYConnectServer, error) {
	m.mu.Lock()
	session, exists := m.sessions[sessionID]
	m.mu.Unlock()
	if !exists {
		return nil, status.Error(codes.NotFound, "pty session not reserved")
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-session.done:
		return nil, status.Error(codes.Canceled, "pty session canceled")
	case <-session.ready:
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	// 等待者持有原预留，不能读取同 ID 后来创建的会话。
	select {
	case <-session.done:
		return nil, status.Error(codes.Canceled, "pty session canceled")
	default:
	}
	return session.stream, nil
}

func (m *PTYMgr) Cancel(sessionID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if session, exists := m.sessions[sessionID]; exists {
		close(session.done)
		delete(m.sessions, sessionID)
	}
}

func NewPTYMgr() app.ShellPTYMgr { return &PTYMgr{sessions: make(map[string]*ptySession)} }
