package rpc

import (
	"time"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/utils"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/peer"
	"google.golang.org/grpc/status"
)

type controlConnectionsImpl struct {
	senders       utils.SyncMap[string, *defs.Connector]
	registrations utils.KeyedLocker[string]
}

func (c *controlConnectionsImpl) Get(agentID string) *defs.Connector {
	connector, _ := c.senders.Load(agentID)
	return connector
}

func (c *controlConnectionsImpl) Publish(connector *defs.Connector) {
	if connector == nil || connector.AgentID == "" || connector.SessionID == "" {
		return
	}
	// 每个已认证 Agent 只保留一条当前控制连接。
	previous, _ := c.senders.Swap(connector.AgentID, connector)
	if previous != nil && previous != connector {
		previous.Terminate(nil)
	}
}

// Register 保留已有有效连接；同一节点的注册确认完成后才发布控制连接。
func (c *controlConnectionsImpl) Register(connector *defs.Connector, acknowledge func() error) error {
	unlock := c.registrations.Lock(connector.AgentID)
	defer unlock()
	if current := c.Get(connector.AgentID); current != nil && current.TerminalError() == nil {
		return status.Error(codes.AlreadyExists, "agent already connected")
	}
	if err := acknowledge(); err != nil {
		return err
	}
	c.Publish(connector)
	return nil
}

func (c *controlConnectionsImpl) RemoveIfCurrent(agentID string, expected *defs.Connector) bool {
	return c.senders.DeleteIf(agentID, func(current *defs.Connector) bool {
		return current == expected
	})
}

func (c *controlConnectionsImpl) AgentAddr(agentID string) string {
	return ConnectorAddr(c.Get(agentID))
}

func ConnectorAddr(connector *defs.Connector) string {
	if connector == nil {
		return ""
	}
	p, ok := peer.FromContext(connector.Context())
	if !ok || p == nil || p.Addr == nil {
		return ""
	}
	return p.Addr.String()
}

func (c *controlConnectionsImpl) ConnectTime(agentID string) (time.Time, bool) {
	connector := c.Get(agentID)
	if connector == nil {
		return time.Time{}, false
	}
	return connector.ConnectedAt, true
}

func (c *controlConnectionsImpl) GetLastSeenAt(agentID string) (time.Time, bool) {
	connector := c.Get(agentID)
	if connector == nil {
		return time.Time{}, false
	}
	return connector.GetLastSeenAt()
}

func (c *controlConnectionsImpl) AgentConnection(agentID string) *pb.AgentConnectionInfo {
	connector := c.Get(agentID)
	if connector == nil || connector.TerminalError() != nil {
		return &pb.AgentConnectionInfo{}
	}
	seen, _ := connector.GetLastSeenAt()
	return &pb.AgentConnectionInfo{Online: true, SessionId: connector.SessionID, LastSeenAtMs: seen.UnixMilli(), ProgramVersion: connector.ProgramVersion}
}

func NewControlConnections() app.ControlConnections {
	return &controlConnectionsImpl{}
}
