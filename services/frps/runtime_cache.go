package frps

import (
	"sync"
	"time"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/utils"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
)

type frpServerRuntimeKey struct{ agentID, serverID string }

type frpServerRuntimeCacheImpl struct {
	mu            sync.Mutex
	connections   app.ControlConnections
	records       map[frpServerRuntimeKey]*defs.FRPServerRuntimeRecord
	resourceLocks utils.KeyedLocker[string]
	now           func() time.Time
}

func NewFRPServerRuntimeCache(connections app.ControlConnections) app.FRPServerRuntimeCache {
	return &frpServerRuntimeCacheImpl{
		connections: connections,
		records:     make(map[frpServerRuntimeKey]*defs.FRPServerRuntimeRecord),
		now:         time.Now,
	}
}

func (c *frpServerRuntimeCacheImpl) LockResource(serverID string) func() {
	return c.resourceLocks.Lock(serverID)
}

func (c *frpServerRuntimeCacheImpl) Save(agentID, sessionID string, sequence uint64, runtime *pb.FRPServerRuntimeInfo) error {
	if agentID == "" || sessionID == "" || sequence == 0 || runtime.GetFrpServerId() == "" {
		return status.Error(codes.InvalidArgument, "invalid frp server runtime report")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.connections == nil {
		return status.Error(codes.Unavailable, "agent control connection unavailable")
	}
	connection := c.connections.AgentConnection(agentID)
	if !connection.GetOnline() || connection.GetSessionId() != sessionID {
		return status.Error(codes.FailedPrecondition, "agent control session changed")
	}
	key := frpServerRuntimeKey{agentID, runtime.GetFrpServerId()}
	if previous := c.records[key]; previous != nil && previous.SessionID == sessionID {
		if sequence <= previous.Sequence {
			return nil
		}
		if runtime.GetAttemptedVersion() < previous.Runtime.GetAttemptedVersion() || runtime.GetAppliedVersion() < previous.Runtime.GetAppliedVersion() {
			return status.Error(codes.InvalidArgument, "frp server runtime version regressed")
		}
	}
	// 会话和序号在同一个更新临界区检查，旧报告不能覆盖已保存的新会话报告。
	c.records[key] = &defs.FRPServerRuntimeRecord{
		SessionID:  sessionID,
		Sequence:   sequence,
		ReceivedAt: c.now(),
		Runtime:    proto.Clone(runtime).(*pb.FRPServerRuntimeInfo),
	}
	return nil
}

func (c *frpServerRuntimeCacheImpl) Get(agentID, serverID string) *defs.FRPServerRuntimeRecord {
	c.mu.Lock()
	defer c.mu.Unlock()
	record := c.records[frpServerRuntimeKey{agentID, serverID}]
	if record == nil {
		return nil
	}
	copied := *record
	copied.Runtime = proto.Clone(record.Runtime).(*pb.FRPServerRuntimeInfo)
	return &copied
}

func (c *frpServerRuntimeCacheImpl) Delete(agentID, serverID string) {
	if agentID == "" || serverID == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.records, frpServerRuntimeKey{agentID, serverID})
}
