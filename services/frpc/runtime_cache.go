package frpc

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

type frpClientRuntimeKey struct{ agentID, clientID string }

type frpClientRuntimeCacheImpl struct {
	mu            sync.Mutex
	connections   app.ControlConnections
	records       map[frpClientRuntimeKey]*defs.FRPClientRuntimeRecord
	resourceLocks utils.KeyedLocker[string]
	now           func() time.Time
}

func NewFRPClientRuntimeCache(connections app.ControlConnections) app.FRPClientRuntimeCache {
	return &frpClientRuntimeCacheImpl{
		connections: connections,
		records:     make(map[frpClientRuntimeKey]*defs.FRPClientRuntimeRecord),
		now:         time.Now,
	}
}

func (c *frpClientRuntimeCacheImpl) LockResource(clientID string) func() {
	return c.resourceLocks.Lock(clientID)
}

func (c *frpClientRuntimeCacheImpl) Save(agentID, sessionID string, sequence uint64, runtime *pb.FRPClientRuntimeInfo) error {
	if agentID == "" || sessionID == "" || sequence == 0 || runtime.GetFrpClientId() == "" {
		return status.Error(codes.InvalidArgument, "invalid frp client runtime report")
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
	key := frpClientRuntimeKey{agentID, runtime.GetFrpClientId()}
	if previous := c.records[key]; previous != nil && previous.SessionID == sessionID {
		if sequence <= previous.Sequence {
			return nil
		}
		if runtime.GetAttemptedVersion() < previous.Runtime.GetAttemptedVersion() || runtime.GetAppliedVersion() < previous.Runtime.GetAppliedVersion() {
			return status.Error(codes.InvalidArgument, "frp client runtime version regressed")
		}
	}
	// 会话和序号在同一个更新临界区检查，旧报告不能覆盖已保存的新会话报告。
	c.records[key] = &defs.FRPClientRuntimeRecord{SessionID: sessionID, Sequence: sequence, ReceivedAt: c.now(), Runtime: proto.Clone(runtime).(*pb.FRPClientRuntimeInfo)}
	return nil
}

func (c *frpClientRuntimeCacheImpl) Get(agentID, clientID string) *defs.FRPClientRuntimeRecord {
	c.mu.Lock()
	defer c.mu.Unlock()
	record := c.records[frpClientRuntimeKey{agentID, clientID}]
	if record == nil {
		return nil
	}
	copied := *record
	copied.Runtime = proto.Clone(record.Runtime).(*pb.FRPClientRuntimeInfo)
	return &copied
}

func (c *frpClientRuntimeCacheImpl) Delete(agentID, clientID string) {
	if agentID == "" || clientID == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.records, frpClientRuntimeKey{agentID, clientID})
}
