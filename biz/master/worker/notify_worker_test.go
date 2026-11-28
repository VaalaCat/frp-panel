package worker

import (
	"errors"
	"fmt"
	v1 "github.com/fatedier/frp/pkg/config/v1"
	"gorm.io/datatypes"
	"sync"
	"testing"
	"time"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/VaalaCat/frp-panel/services/rpc"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
)

type workerNotificationStream struct {
	pb.Master_ConnectServer
	sent chan *pb.MasterMessage
	err  error
}

func (s *workerNotificationStream) Send(message *pb.MasterMessage) error {
	s.sent <- message
	return s.err
}

func newWorkerNotificationContext(t *testing.T, stream *workerNotificationStream) (*app.Context, *models.UserEntity) {
	t.Helper()
	ctx, owner := newWorkerV2TestContext(t)
	ctx.GetApp().SetControlConnections(rpc.NewControlConnections())
	ctx.GetApp().SetAgentRecvMap(&sync.Map{})
	for _, agentID := range []string{"agent-a", "agent-b"} {
		connector := defs.NewConnector(agentID, "session-"+agentID, stream)
		ctx.GetApp().GetControlConnections().Publish(connector)
		t.Cleanup(func() { connector.Terminate(nil) })
	}
	return ctx, owner
}

func receiveWorkerChanges(t *testing.T, stream *workerNotificationStream, count int, workerID string, version int64) []string {
	t.Helper()
	agentIDs := make([]string, 0, count)
	for range count {
		select {
		case message := <-stream.sent:
			require.Equal(t, pb.Event_EVENT_WORKER_CHANGED, message.GetEvent())
			require.Equal(t, pb.MessageKind_MESSAGE_KIND_REQUEST, message.GetKind())
			change := &pb.WorkerChanged{}
			require.NoError(t, proto.Unmarshal(message.GetData(), change))
			require.Equal(t, workerID, change.GetWorkerId())
			require.Equal(t, version, change.GetVersion())
			agentIDs = append(agentIDs, message.GetAgentId())
		case <-time.After(time.Second):
			t.Fatal("worker notification not sent")
		}
	}
	return agentIDs
}

func TestWorkerNotificationsFollowAssignmentsAndDeletion(t *testing.T) {
	stream := &workerNotificationStream{sent: make(chan *pb.MasterMessage, 16)}
	ctx, _ := newWorkerNotificationContext(t, stream)

	created, err := CreateWorkerV2(ctx, &pb.CreateWorkerRequest{
		AgentIds: []string{"agent-b", "agent-a"},
		Worker:   &pb.Worker{Name: proto.String("worker"), Code: proto.String("version-1")},
	})
	require.NoError(t, err)
	workerID := created.GetWorkerId()
	require.ElementsMatch(t, []string{"agent-a", "agent-b"}, receiveWorkerChanges(t, stream, 2, workerID, 1))

	_, err = UpdateWorkerV2(ctx, &pb.UpdateWorkerRequest{
		ExpectedVersion: 1,
		AgentIds:        []string{"agent-a", "agent-b"},
		Worker:          &pb.Worker{WorkerId: &workerID, Code: proto.String("version-2")},
	})
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"agent-a", "agent-b"}, receiveWorkerChanges(t, stream, 2, workerID, 2))

	_, err = UpdateWorkerV2(ctx, &pb.UpdateWorkerRequest{
		ExpectedVersion: 2,
		AgentIds:        []string{"agent-b"},
		Worker:          &pb.Worker{WorkerId: &workerID},
	})
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"agent-a", "agent-b"}, receiveWorkerChanges(t, stream, 2, workerID, 3))

	_, err = DeleteWorkerV2(ctx, &pb.RemoveWorkerRequest{WorkerId: &workerID, ExpectedVersion: 3})
	require.NoError(t, err)
	require.Equal(t, []string{"agent-b"}, receiveWorkerChanges(t, stream, 1, workerID, 4))
}

func TestWorkerNotificationFailureDoesNotChangePersistenceResult(t *testing.T) {
	stream := &workerNotificationStream{sent: make(chan *pb.MasterMessage, 2), err: errors.New("send failed")}
	ctx, owner := newWorkerNotificationContext(t, stream)
	created, err := CreateWorkerV2(ctx, &pb.CreateWorkerRequest{
		AgentIds: []string{"agent-a"}, Worker: &pb.Worker{Name: proto.String("worker")},
	})
	require.NoError(t, err)
	receiveWorkerChanges(t, stream, 1, created.GetWorkerId(), 1)
	saved, err := dao.NewQuery(ctx).GetWorkerForOwner(owner, created.GetWorkerId())
	require.NoError(t, err)
	require.EqualValues(t, 1, saved.Version)
}

func TestWorkerDatabaseFailureDoesNotNotify(t *testing.T) {
	stream := &workerNotificationStream{sent: make(chan *pb.MasterMessage, 1)}
	ctx, _ := newWorkerNotificationContext(t, stream)
	require.NoError(t, ctx.GetApp().GetDBManager().GetDefaultDB().Exec(
		"CREATE TRIGGER reject_worker_create BEFORE INSERT ON workers BEGIN SELECT RAISE(ABORT, 'write failed'); END",
	).Error)
	_, err := CreateWorkerV2(ctx, &pb.CreateWorkerRequest{
		AgentIds: []string{"agent-a"}, Worker: &pb.Worker{Name: proto.String("worker")},
	})
	require.Error(t, err)
	select {
	case message := <-stream.sent:
		t.Fatalf("unexpected notification: %v", message)
	case <-time.After(30 * time.Millisecond):
	}
}

func TestWorkerIngressCascadeNotifiesCommittedClients(t *testing.T) {
	for _, sendError := range []error{nil, errors.New("offline")} {
		t.Run(fmt.Sprint(sendError), func(t *testing.T) {
			stream := &workerNotificationStream{sent: make(chan *pb.MasterMessage, 16), err: sendError}
			ctx, owner := newWorkerNotificationContext(t, stream)
			worker := &models.Worker{WorkerEntity: &models.WorkerEntity{ID: "worker", Name: "worker", Socket: models.JSON[*pb.Socket]{Data: &pb.Socket{Address: proto.String("unix-abstract:before")}}}, Agents: []models.Agent{{AgentID: "agent-a"}}}
			mutation := dao.NewMutation(ctx)
			require.NoError(t, mutation.CreateWorkerForAgents(owner, worker))
			client := &models.FRPClient{FRPClientID: "client", Name: "client", AgentID: proto.String("agent-a"), ConfigMode: models.FRPConfigModeStructured, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED}
			require.NoError(t, mutation.CreateFRPClient(owner, client))
			config, err := models.NewFRPClientProxyConfig(&v1.HTTPProxyConfig{ProxyBaseConfig: v1.ProxyBaseConfig{Name: "http", Type: "http"}, DomainConfig: v1.DomainConfig{CustomDomains: []string{"example.test"}}})
			require.NoError(t, err)
			_, err = mutation.CreateWorkerIngress(owner, worker.ID, client.FRPClientID, 1, &models.FRPClientProxy{FRPClientProxyID: "proxy", Name: config.Name(), ProxyType: config.Type(), TypedConfig: datatypes.NewJSONType(config)})
			require.NoError(t, err)
			updated, err := UpdateWorkerV2(ctx, &pb.UpdateWorkerRequest{ExpectedVersion: 1, AgentIds: []string{"agent-a"}, Worker: &pb.Worker{WorkerId: proto.String(worker.ID), Socket: &pb.Socket{Address: proto.String("unix-abstract:after")}}})
			require.NoError(t, err)
			require.Equal(t, "unix-abstract:after", updated.GetWorker().GetSocket().GetAddress())
			if sendError == nil {
				events := map[pb.Event]bool{}
				for range 2 {
					select {
					case message := <-stream.sent:
						require.Equal(t, "agent-a", message.GetAgentId())
						events[message.GetEvent()] = true
						if message.GetEvent() == pb.Event_EVENT_FRPCLIENT_CHANGED {
							change := &pb.FRPClientChanged{}
							require.NoError(t, proto.Unmarshal(message.GetData(), change))
							require.Equal(t, "client", change.GetFrpClientId())
							require.EqualValues(t, 3, change.GetVersion())
						} else {
							change := &pb.WorkerChanged{}
							require.NoError(t, proto.Unmarshal(message.GetData(), change))
							require.Equal(t, worker.ID, change.GetWorkerId())
							require.EqualValues(t, 2, change.GetVersion())
						}
					case <-time.After(time.Second):
						t.Fatal("cascade notification not sent")
					}
				}
				require.True(t, events[pb.Event_EVENT_WORKER_CHANGED])
				require.True(t, events[pb.Event_EVENT_FRPCLIENT_CHANGED])
			} else {
				select {
				case <-stream.sent:
				case <-time.After(time.Second):
					t.Fatal("notification not attempted")
				}
			}
			saved, err := dao.NewQuery(ctx).GetFRPClient(owner, client.FRPClientID)
			require.NoError(t, err)
			require.EqualValues(t, 3, saved.Version)
			// 未传 Socket 时保留已有地址，删除时依然清理关联配置。
			updated, err = UpdateWorkerV2(ctx, &pb.UpdateWorkerRequest{ExpectedVersion: 2, AgentIds: []string{"agent-a"}, Worker: &pb.Worker{WorkerId: proto.String(worker.ID), Code: proto.String("updated")}})
			require.NoError(t, err)
			require.Equal(t, "unix-abstract:after", updated.GetWorker().GetSocket().GetAddress())
			_, err = DeleteWorkerV2(ctx, &pb.RemoveWorkerRequest{WorkerId: proto.String(worker.ID), ExpectedVersion: 3})
			require.NoError(t, err)
			saved, err = dao.NewQuery(ctx).GetFRPClient(owner, client.FRPClientID)
			require.NoError(t, err)
			require.EqualValues(t, 4, saved.Version)
			proxies, err := dao.NewQuery(ctx).ListFRPClientProxies(owner, client.FRPClientID)
			require.NoError(t, err)
			require.Empty(t, proxies)
		})
	}
}
