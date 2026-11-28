package master

import (
	"sync"
	"time"

	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
)

const agentMetricsWindow = 60

type agentMetricsRing struct {
	samples  [agentMetricsWindow]*pb.AgentMetricsSample
	next     int
	count    int
	sequence uint64
}

type agentMetricsCache struct {
	mu          sync.RWMutex
	connections app.ControlConnections
	rings       map[string]*agentMetricsRing
}

// NewAgentMetricsCache 初始化与 Master 控制会话关联的节点指标窗口。
func NewAgentMetricsCache(connections app.ControlConnections) app.AgentMetricsCache {
	return &agentMetricsCache{connections: connections, rings: make(map[string]*agentMetricsRing)}
}

// Save 校验报告和在线会话，按接收顺序保存新样本。
func (c *agentMetricsCache) Save(agentID, sessionID string, seq uint64, metrics *pb.AgentMetrics) error {
	// 1. 校验报告字段。
	if agentID == "" || sessionID == "" || seq == 0 || metrics == nil {
		return status.Error(codes.InvalidArgument, "invalid agent metrics report")
	}

	// 2. 在写锁内确认会话有效，并忽略同会话的重复或迟到报告。
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.connections == nil {
		return status.Error(codes.Unavailable, "agent control connection unavailable")
	}
	connection := c.connections.AgentConnection(agentID)
	if !connection.GetOnline() || connection.GetSessionId() != sessionID {
		return status.Error(codes.FailedPrecondition, "agent control session changed")
	}
	ring := c.rings[agentID]
	if ring == nil {
		ring = &agentMetricsRing{}
		c.rings[agentID] = ring
	} else if latest := ring.samples[(ring.next+agentMetricsWindow-1)%agentMetricsWindow]; latest.GetSessionId() == sessionID && seq <= ring.sequence {
		return nil
	}

	// 3. 写入独立副本，队列写满后覆盖最旧一份。
	ring.samples[ring.next] = &pb.AgentMetricsSample{
		Metrics:      proto.Clone(metrics).(*pb.AgentMetrics),
		ReceivedAtMs: time.Now().UnixMilli(),
		SessionId:    sessionID,
	}
	ring.next = (ring.next + 1) % agentMetricsWindow
	ring.count = min(ring.count+1, agentMetricsWindow)
	ring.sequence = seq
	return nil
}

// Latest 返回指定节点最新样本的副本。
func (c *agentMetricsCache) Latest(agentID string) *pb.AgentMetricsSample {
	c.mu.RLock()
	defer c.mu.RUnlock()
	ring := c.rings[agentID]
	if ring == nil {
		return nil
	}
	return proto.Clone(ring.samples[(ring.next+agentMetricsWindow-1)%agentMetricsWindow]).(*pb.AgentMetricsSample)
}

// Samples 按接收顺序从旧到新复制指定节点的样本。
func (c *agentMetricsCache) Samples(agentID string) []*pb.AgentMetricsSample {
	c.mu.RLock()
	defer c.mu.RUnlock()
	ring := c.rings[agentID]
	if ring == nil {
		return []*pb.AgentMetricsSample{}
	}
	samples := make([]*pb.AgentMetricsSample, ring.count)
	start := ring.next + agentMetricsWindow - ring.count
	for i := range samples {
		samples[i] = proto.Clone(ring.samples[(start+i)%agentMetricsWindow]).(*pb.AgentMetricsSample)
	}
	return samples
}

// Delete 释放指定节点的指标窗口。
func (c *agentMetricsCache) Delete(agentID string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.rings, agentID)
}
