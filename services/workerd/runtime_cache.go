package workerd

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

type workerRuntimeKey struct{ agentID, workerID string }

type workerRuntimeCacheImpl struct {
	mu            sync.Mutex
	connections   app.ControlConnections
	records       map[workerRuntimeKey]*defs.WorkerRuntimeRecord
	resourceLocks utils.KeyedLocker[string]
	now           func() time.Time
}

func NewWorkerRuntimeCache(connections app.ControlConnections) app.WorkerRuntimeCache {
	return &workerRuntimeCacheImpl{
		connections: connections,
		records:     make(map[workerRuntimeKey]*defs.WorkerRuntimeRecord),
		now:         time.Now,
	}
}

func (c *workerRuntimeCacheImpl) LockResource(workerID string) func() {
	return c.resourceLocks.Lock(workerID)
}

func (c *workerRuntimeCacheImpl) Save(agentID, sessionID string, sequence uint64, runtimeInfo *pb.WorkerRuntimeInfo) error {
	if agentID == "" || sessionID == "" || sequence == 0 || runtimeInfo.GetWorkerId() == "" {
		return status.Error(codes.InvalidArgument, "invalid worker runtime report")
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
	key := workerRuntimeKey{agentID, runtimeInfo.GetWorkerId()}
	if previous := c.records[key]; previous != nil && previous.SessionID == sessionID {
		if sequence <= previous.Sequence {
			return nil
		}
		if runtimeInfo.GetAttemptedVersion() < previous.Runtime.GetAttemptedVersion() || runtimeInfo.GetAppliedVersion() < previous.Runtime.GetAppliedVersion() {
			return status.Error(codes.InvalidArgument, "worker runtime version regressed")
		}
	}
	c.records[key] = &defs.WorkerRuntimeRecord{
		SessionID:  sessionID,
		Sequence:   sequence,
		ReceivedAt: c.now(),
		Runtime:    proto.Clone(runtimeInfo).(*pb.WorkerRuntimeInfo),
	}
	return nil
}

func (c *workerRuntimeCacheImpl) Get(agentID, workerID string) *defs.WorkerRuntimeRecord {
	c.mu.Lock()
	defer c.mu.Unlock()
	record := c.records[workerRuntimeKey{agentID, workerID}]
	if record == nil {
		return nil
	}
	copied := *record
	copied.Runtime = proto.Clone(record.Runtime).(*pb.WorkerRuntimeInfo)
	return &copied
}

func (c *workerRuntimeCacheImpl) Delete(agentID, workerID string) {
	if agentID == "" || workerID == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.records, workerRuntimeKey{agentID, workerID})
}
