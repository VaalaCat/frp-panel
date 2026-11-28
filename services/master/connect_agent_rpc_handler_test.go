package master

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"testing"
	"time"

	bizagent "github.com/VaalaCat/frp-panel/biz/agent"
	"github.com/VaalaCat/frp-panel/biz/master/agent"
	frpclient "github.com/VaalaCat/frp-panel/biz/master/frp/client"
	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/internal/testutil/frptest"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/VaalaCat/frp-panel/services/rpc"
	"github.com/VaalaCat/frp-panel/services/workerd"
	"github.com/glebarez/sqlite"
	"github.com/samber/lo"
	"github.com/sourcegraph/conc"
	"github.com/sourcegraph/conc/pool"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/peer"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
	"google.golang.org/protobuf/proto"
	"gorm.io/gorm"
)

func TestAgentDeletionRejectsRegistrationAlreadyAuthenticated(t *testing.T) {
	instance := newFRPRPCTestApp(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stream := &controlServerTestStream{ctx: ctx, request: agentRegistration("a1", "secret", 1), started: make(chan struct{}), release: make(chan struct{})}
	result := make(chan error, 1)
	workers := conc.NewWaitGroup()
	workers.Go(func() { result <- (&server{appInstance: instance}).Connect(stream) })
	<-stream.started
	owner := &models.UserEntity{UserID: 1, TenantID: 1}
	requestCtx := app.NewContext(context.WithValue(ctx, defs.UserInfoKey, owner), instance)
	_, err := agent.DeleteAgent(requestCtx, &pb.DeleteAgentRequest{AgentId: "a1", ExpectedVersion: 1})
	require.NoError(t, err)
	close(stream.release)
	select {
	case err := <-result:
		require.Error(t, err)
	case <-time.After(time.Second):
		t.Fatal("deleted Agent established an authenticated control session")
	}
	workers.Wait()
	require.Nil(t, instance.GetControlConnections().Get("a1"))
	_, err = agent.ValidateAgentRequest(requestCtx, &pb.AgentBase{AgentId: "a1", Secret: "secret"})
	require.Equal(t, codes.Unauthenticated, status.Code(err))
}

func TestAgentRegistrationAndHeartbeatPersistLastSeen(t *testing.T) {
	instance := newControlServerTestApp(t)
	db := instance.GetDBManager().GetDefaultDB()
	require.NoError(t, db.Model(&models.Agent{}).Where("agent_id = ?", "a1").Updates(map[string]any{
		"ephemeral":      true,
		"last_seen_at":   time.Now().Add(-time.Hour),
		"last_remote_ip": "8.8.8.8",
	}).Error)
	stream, ack := registerAgent(t, agentControlClientForServer(t, instance))
	defer stream.CloseSend()
	require.Eventually(t, func() bool {
		var saved models.Agent
		return db.First(&saved, "agent_id = ?", "a1").Error == nil && time.Since(saved.LastSeenAt) < time.Minute
	}, time.Second, time.Millisecond)
	require.NoError(t, db.Model(&models.Agent{}).Where("agent_id = ?", "a1").Update("last_seen_at", time.Now().Add(-time.Hour)).Error)
	require.NoError(t, stream.Send(agentPing(ack)))
	_, err := stream.Recv()
	require.NoError(t, err)
	var saved models.Agent
	require.NoError(t, db.First(&saved, "agent_id = ?", "a1").Error)
	require.Less(t, time.Since(saved.LastSeenAt), time.Minute)
	require.Equal(t, "8.8.8.8", saved.LastRemoteIP)
	require.EqualValues(t, 1, saved.Version)
}

func TestAgentRegistrationPersistsRemoteIP(t *testing.T) {
	for _, scenario := range []struct {
		name string
		addr net.Addr
		want string
	}{
		{
			name: "IPv4",
			addr: &net.TCPAddr{
				IP:   net.ParseIP("1.1.1.1"),
				Port: 1234,
			},
			want: "1.1.1.1",
		},
		{
			name: "IPv6",
			addr: &net.TCPAddr{
				IP:   net.ParseIP("fe80::1"),
				Port: 1234,
				Zone: "eth0",
			},
			want: "fe80::1",
		},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			instance := newControlServerTestApp(t)
			ctx, cancel := context.WithCancel(peer.NewContext(context.Background(), &peer.Peer{Addr: scenario.addr}))
			release := make(chan struct{})
			close(release)
			stream := &controlServerTestStream{
				ctx:     ctx,
				request: agentRegistration("a1", "secret", 1),
				started: make(chan struct{}),
				release: release,
			}
			result := make(chan error, 1)
			go func() { result <- (&server{appInstance: instance}).Connect(stream) }()
			defer func() {
				cancel()
				<-result
			}()
			db := instance.GetDBManager().GetDefaultDB()
			require.Eventually(t, func() bool {
				var saved models.Agent
				return db.First(&saved, "agent_id = ?", "a1").Error == nil &&
					saved.ToPB().GetRemoteIp() == scenario.want && !saved.LastSeenAt.IsZero()
			}, time.Second, time.Millisecond)
		})
	}
}

func TestAgentDeletionClosesOnlineControlAndRejectsReconnect(t *testing.T) {
	instance := newFRPRPCTestApp(t)
	client := agentControlClientForServer(t, instance)
	stream, ack := registerAgent(t, client)
	require.NoError(t, stream.Send(agentPing(ack)))
	_, err := stream.Recv()
	require.NoError(t, err)
	owner := &models.UserEntity{UserID: 1, TenantID: 1}
	ctx := app.NewContext(context.WithValue(context.Background(), defs.UserInfoKey, owner), instance)
	_, err = agent.DeleteAgent(ctx, &pb.DeleteAgentRequest{AgentId: "a1", ExpectedVersion: 1})
	require.NoError(t, err)
	_, err = stream.Recv()
	require.Equal(t, codes.Canceled, status.Code(err), "existing control stream is closed by deletion")
	require.Nil(t, instance.GetControlConnections().Get("a1"))
	reconnect := openAgentControlTestStream(t, client)
	require.NoError(t, reconnect.Send(agentRegistration("a1", "secret", 1)))
	_, err = reconnect.Recv()
	require.Equal(t, codes.Unauthenticated, status.Code(err))
}

func newFRPRPCTestApp(t *testing.T) app.Application {
	t.Helper()
	instance := newControlServerTestApp(t)
	manager := instance.GetDBManager()
	require.NoError(t, manager.GetDefaultDB().AutoMigrate(
		&models.FRPClient{}, &models.FRPServer{}, &models.FRPClientProxy{}, &models.FRPClientVisitor{}, &models.Worker{},
		&models.Network{}, &models.WireGuard{}, &models.Endpoint{}, &models.WireGuardLink{},
	))
	frptest.AddTrafficDB(t, manager)
	return instance
}

func TestFRPClientChangedNotificationAfterSave(t *testing.T) {
	instance := newFRPRPCTestApp(t)
	client := agentControlClientForServer(t, instance)
	stream, ack := registerAgent(t, client)
	require.Eventually(t, func() bool { return instance.GetControlConnections().Get("a1") != nil }, time.Second, time.Millisecond)
	owner := &models.UserEntity{UserID: 1, TenantID: 1}
	ctx := app.NewContext(context.WithValue(context.Background(), defs.UserInfoKey, owner), instance)
	created, err := frpclient.CreateFRPClient(ctx, &pb.CreateFRPClientRequest{ConfigMode: pb.FRPConfigMode_FRP_CONFIG_MODE_RAW, Name: "one", AgentId: lo.ToPtr("a1"), RawConfig: []byte("original"), ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_TOML, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING})
	require.NoError(t, err)
	check := func(version int64, raw string) {
		t.Helper()
		msg, err := stream.Recv()
		require.NoError(t, err)
		require.Equal(t, pb.Event_EVENT_FRPCLIENT_CHANGED, msg.GetEvent())
		require.Equal(t, pb.MessageKind_MESSAGE_KIND_REQUEST, msg.GetKind())
		require.NotEmpty(t, msg.GetRequestId())
		require.Equal(t, ack.GetSessionId(), msg.GetSessionId())
		require.Equal(t, "a1", msg.GetAgentId())
		change := &pb.FRPClientChanged{}
		require.NoError(t, proto.Unmarshal(msg.GetData(), change))
		require.Equal(t, created.GetClient().GetFrpClientId(), change.GetFrpClientId())
		require.Equal(t, version, change.GetVersion())
		saved, err := client.PullFRPClientConfig(context.Background(), &pb.PullFRPClientConfigRequest{Base: &pb.AgentBase{AgentId: "a1", Secret: "secret"}, FrpClientId: change.GetFrpClientId()})
		require.NoError(t, err)
		require.Equal(t, version, saved.GetClient().GetVersion())
		require.Equal(t, raw, string(saved.GetClient().GetRawConfig()))
		device := app.NewApp()
		device.SetAgentController(bizagent.NewAgentController(device))
		response := bizagent.HandleMasterMessage(app.NewContext(context.Background(), device), msg)
		require.Equal(t, pb.Event_EVENT_FRPCLIENT_CHANGED, response.GetEvent())
		received := &pb.CommonResponse{}
		require.NoError(t, proto.Unmarshal(response.Data, received))
		require.Equal(t, pb.RespCode_RESP_CODE_SUCCESS, received.GetStatus().GetCode())
		response.AgentId = msg.AgentId
		response.SessionId = msg.SessionId
		response.RequestId = msg.RequestId
		response.Kind = pb.MessageKind_MESSAGE_KIND_RESPONSE
		require.NoError(t, stream.Send(response))
		require.Eventually(t, func() bool { _, pending := instance.GetAgentRecvMap().Load(msg.RequestId); return !pending }, time.Second, time.Millisecond)

	}
	check(1, "original")
	_, err = frpclient.UpdateFRPClient(ctx, &pb.UpdateFRPClientRequest{FrpClientId: created.Client.FrpClientId, ExpectedVersion: 1, RawConfig: []byte("updated")})
	require.NoError(t, err)
	check(2, "updated")
	instance.GetControlConnections().RemoveIfCurrent("a1", instance.GetControlConnections().Get("a1"))
	_, err = frpclient.UpdateFRPClient(ctx, &pb.UpdateFRPClientRequest{FrpClientId: created.Client.FrpClientId, ExpectedVersion: 2, Name: lo.ToPtr("offline")})
	require.NoError(t, err)
	saved, err := dao.NewQuery(ctx).GetFRPClient(owner, created.Client.FrpClientId)
	require.NoError(t, err)
	require.EqualValues(t, 3, saved.Version)
	require.Equal(t, "offline", saved.Name)
}

func TestMasterExposesAgentControlStream(t *testing.T) {
	service := pb.File_rpc_master_proto.Services().ByName("Master")
	require.NotNil(t, service.Methods().ByName("Connect"), "Agent control must evolve the existing Master service")
	require.Nil(t, service.Methods().ByName("ServerSend"), "the old control method must be removed")
}

func agentRegistration(id, secret string, version uint32) *pb.AgentMessage {
	data, _ := proto.Marshal(&pb.AgentRegistration{ProtocolVersion: version})
	return &pb.AgentMessage{Event: pb.Event_EVENT_REGISTER_AGENT, Kind: pb.MessageKind_MESSAGE_KIND_REQUEST, AgentId: id, Secret: secret, RequestId: "registration", Data: data}
}

func agentControlClientForServer(t *testing.T, instance app.Application) pb.MasterClient {
	t.Helper()
	listener := bufconn.Listen(1024 * 1024)
	server := newRpcServer(instance, insecure.NewCredentials())
	workers := conc.NewWaitGroup()
	workers.Go(func() { _ = server.Serve(listener) })
	t.Cleanup(func() { server.Stop(); _ = listener.Close(); workers.Wait() })
	conn, err := grpc.NewClient("passthrough:///agent-test", grpc.WithTransportCredentials(insecure.NewCredentials()), grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return listener.DialContext(ctx) }))
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	return pb.NewMasterClient(conn)
}

func openAgentControlTestStream(t *testing.T, client pb.MasterClient) pb.Master_ConnectClient {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	t.Cleanup(cancel)
	stream, err := client.Connect(ctx)
	require.NoError(t, err)
	return stream
}

func registerAgent(t *testing.T, client pb.MasterClient) (pb.Master_ConnectClient, *pb.MasterMessage) {
	t.Helper()
	stream := openAgentControlTestStream(t, client)
	require.NoError(t, stream.Send(agentRegistration("a1", "secret", 1)))
	ack, err := stream.Recv()
	require.NoError(t, err)
	require.Equal(t, pb.Event_EVENT_REGISTER_AGENT, ack.GetEvent())
	require.Equal(t, pb.MessageKind_MESSAGE_KIND_RESPONSE, ack.GetKind())
	require.Equal(t, "registration", ack.GetRequestId())
	require.Equal(t, "a1", ack.GetAgentId())
	require.NotEmpty(t, ack.GetSessionId())
	registered := &pb.AgentRegistered{}
	require.NoError(t, proto.Unmarshal(ack.GetData(), registered))
	require.EqualValues(t, 1, registered.GetProtocolVersion())
	return stream, ack
}

func agentPing(ack *pb.MasterMessage) *pb.AgentMessage {
	return &pb.AgentMessage{AgentId: ack.GetAgentId(), SessionId: ack.GetSessionId(), RequestId: "ping", Kind: pb.MessageKind_MESSAGE_KIND_REQUEST, Event: pb.Event_EVENT_PING}
}

func TestAgentControlConnectAndHeartbeat(t *testing.T) {
	instance := newControlServerTestApp(t)
	stream, ack := registerAgent(t, agentControlClientForServer(t, instance))
	require.NoError(t, stream.Send(agentPing(ack)))
	pong, err := stream.Recv()
	require.NoError(t, err)
	require.Equal(t, pb.Event_EVENT_PONG, pong.GetEvent())
	require.Equal(t, "ping", pong.GetRequestId())
	require.Equal(t, ack.GetSessionId(), pong.GetSessionId())
	info := instance.GetControlConnections().AgentConnection("a1")
	require.True(t, info.GetOnline())
	require.Positive(t, info.GetLastSeenAtMs())
	require.NoError(t, stream.CloseSend())
	_, err = stream.Recv()
	require.ErrorIs(t, err, io.EOF)
	require.False(t, instance.GetControlConnections().AgentConnection("a1").GetOnline())
}

func TestAgentControlRejectsInvalidRegistration(t *testing.T) {
	oldRegistration := func(event pb.Event) *pb.AgentMessage {
		message := agentRegistration("a1", "secret", 1)
		message.Event = event
		return message
	}
	instance := newControlServerTestApp(t)
	client := agentControlClientForServer(t, instance)
	for _, tc := range []struct {
		name    string
		message *pb.AgentMessage
		code    codes.Code
	}{
		{"wrong secret", agentRegistration("a1", "wrong", 1), codes.Unauthenticated},
		{"unknown identity", agentRegistration("missing", "secret", 1), codes.Unauthenticated},
		{"empty secret", agentRegistration("a1", "", 1), codes.Unauthenticated},
		{"empty identity", agentRegistration("", "secret", 1), codes.Unauthenticated},
		{"empty frame", &pb.AgentMessage{}, codes.InvalidArgument},
		{"old client registration", oldRegistration(pb.Event(1)), codes.InvalidArgument},
		{"old server registration", oldRegistration(pb.Event(2)), codes.InvalidArgument},
		{"ping first", &pb.AgentMessage{Event: pb.Event_EVENT_PING}, codes.InvalidArgument},
		{"wrong version", agentRegistration("a1", "secret", 2), codes.FailedPrecondition},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stream := openAgentControlTestStream(t, client)
			require.NoError(t, stream.Send(tc.message))
			message, err := stream.Recv()
			require.Equal(t, tc.code, status.Code(err))
			require.Nil(t, message)
			require.False(t, instance.GetControlConnections().AgentConnection("a1").GetOnline())
		})
	}
}

func TestAgentControlRejectsDuplicateAcrossServersAndAllowsReconnect(t *testing.T) {
	instance := newControlServerTestApp(t)
	old, oldAck := registerAgent(t, agentControlClientForServer(t, instance))
	otherServer := agentControlClientForServer(t, instance)
	duplicate := openAgentControlTestStream(t, otherServer)
	require.NoError(t, duplicate.Send(agentRegistration("a1", "secret", 1)))
	ack, err := duplicate.Recv()
	require.Equal(t, codes.AlreadyExists, status.Code(err))
	require.Nil(t, ack)
	require.NoError(t, old.Send(agentPing(oldAck)))
	pong, err := old.Recv()
	require.NoError(t, err)
	require.Equal(t, oldAck.GetSessionId(), pong.GetSessionId())
	require.Equal(t, oldAck.GetSessionId(), instance.GetControlConnections().AgentConnection("a1").GetSessionId())

	require.NoError(t, old.CloseSend())
	_, err = old.Recv()
	require.ErrorIs(t, err, io.EOF)
	current, ack := registerAgent(t, otherServer)
	require.NoError(t, current.Send(agentPing(ack)))
	_, err = current.Recv()
	require.NoError(t, err)
	require.NotEqual(t, oldAck.GetSessionId(), ack.GetSessionId())
	require.Equal(t, ack.GetSessionId(), instance.GetControlConnections().AgentConnection("a1").GetSessionId())
}

func TestAgentControlRejectsCrossIdentityAndSession(t *testing.T) {
	for _, tc := range []string{"identity", "session", "kind", "request id"} {
		t.Run(tc, func(t *testing.T) {
			instance := newControlServerTestApp(t)
			stream, ack := registerAgent(t, agentControlClientForServer(t, instance))
			message := agentPing(ack)
			switch tc {
			case "identity":
				message.AgentId = "other"
			case "session":
				message.SessionId = "old"
			case "kind":
				message.Kind = pb.MessageKind_MESSAGE_KIND_UNSPECIFIED
			case "request id":
				message.RequestId = ""
			}
			require.NoError(t, stream.Send(message))
			_, err := stream.Recv()
			require.Equal(t, codes.InvalidArgument, status.Code(err))
		})
	}
}

func TestAgentControlDatabaseFailure(t *testing.T) {
	instance := newControlServerTestApp(t)
	client := agentControlClientForServer(t, instance)
	require.NoError(t, instance.GetDBManager().GetDefaultDB().Migrator().DropTable(&models.Agent{}))
	stream := openAgentControlTestStream(t, client)
	require.NoError(t, stream.Send(agentRegistration("a1", "secret", 1)))
	message, err := stream.Recv()
	require.Equal(t, codes.Internal, status.Code(err))
	require.Nil(t, message)
}

func TestAgentControlConcurrentRequestsAndUnknownEvent(t *testing.T) {
	instance := newControlServerTestApp(t)
	stream, ack := registerAgent(t, agentControlClientForServer(t, instance))
	unknown := agentPing(ack)
	unknown.Event = pb.Event(9999)
	require.NoError(t, stream.Send(unknown))
	failure, err := stream.Recv()
	require.NoError(t, err)
	require.Equal(t, pb.Event_EVENT_ERROR, failure.GetEvent())
	controlErr := &pb.ControlError{}
	require.NoError(t, proto.Unmarshal(failure.GetData(), controlErr))
	require.EqualValues(t, codes.Unimplemented, controlErr.GetCode())
	workers := pool.New().WithMaxGoroutines(8).WithErrors()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	for i := 0; i < 16; i++ {
		workers.Go(func() error {
			return instance.GetControlConnections().Get("a1").Send(ctx, &pb.MasterMessage{AgentId: "a1", SessionId: ack.GetSessionId(), Kind: pb.MessageKind_MESSAGE_KIND_NOTIFICATION, Event: pb.Event_EVENT_DATA, Data: []byte{byte(i)}})
		})
	}
	require.NoError(t, workers.Wait())
	seen := map[byte]bool{}
	for i := 0; i < 16; i++ {
		message, err := stream.Recv()
		require.NoError(t, err)
		require.Equal(t, pb.MessageKind_MESSAGE_KIND_NOTIFICATION, message.GetKind())
		require.False(t, seen[message.GetData()[0]])
		seen[message.GetData()[0]] = true
	}
}

type controlServerTestStream struct {
	grpc.ServerStream
	ctx     context.Context
	request *pb.AgentMessage
	started chan struct{}
	release chan struct{}
	err     error
}

func (s *controlServerTestStream) Context() context.Context { return s.ctx }

func (s *controlServerTestStream) Send(*pb.MasterMessage) error {
	close(s.started)
	<-s.release
	return s.err
}

func (s *controlServerTestStream) Recv() (*pb.AgentMessage, error) {
	if s.request != nil {
		request := s.request
		s.request = nil
		return request, nil
	}
	<-s.ctx.Done()
	return nil, s.ctx.Err()
}

func newControlServerTestApp(t *testing.T) app.Application {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	require.NoError(t, db.AutoMigrate(&models.Agent{}))
	require.NoError(t, db.Create(&models.Agent{AgentID: "a1", Name: "home", Secret: "secret", TenantID: 1, OwnerUserID: 1}).Error)
	manager := models.NewDBManager(defs.DBTypeSQLite3)
	manager.SetDB(defs.DBTypeSQLite3, defs.DBRoleDefault, db)
	instance := app.NewApp()
	instance.SetDBManager(manager)
	instance.SetControlConnections(rpc.NewControlConnections())
	instance.SetAgentRecvMap(&sync.Map{})
	return instance
}

func TestConnectPublishesOnlyAfterAcknowledgement(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(fmt.Sprint(fail), func(t *testing.T) {
			instance := newControlServerTestApp(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			stream := &controlServerTestStream{ctx: ctx, request: agentRegistration("a1", "secret", 1), started: make(chan struct{}), release: make(chan struct{})}
			if fail {
				stream.err = errors.New("ack failed")
			}
			result := make(chan error, 1)
			workers := conc.NewWaitGroup()
			workers.Go(func() { result <- (&server{appInstance: instance}).Connect(stream) })
			<-stream.started
			require.Nil(t, instance.GetControlConnections().Get("a1"))
			close(stream.release)
			if fail {
				require.ErrorIs(t, <-result, stream.err)
				require.Nil(t, instance.GetControlConnections().Get("a1"))
				_, _ = registerAgent(t, agentControlClientForServer(t, instance))
			} else {
				require.Eventually(t, func() bool { return instance.GetControlConnections().Get("a1") != nil }, time.Second, time.Millisecond)
				cancel()
				require.Error(t, <-result)
				require.Nil(t, instance.GetControlConnections().Get("a1"))
			}
			workers.Wait()
		})
	}
}

func newWorkerRuntimeTestApp(t *testing.T) (app.Application, *models.UserEntity) {
	t.Helper()
	instance := newControlServerTestApp(t)
	require.NoError(t, instance.GetDBManager().GetDefaultDB().AutoMigrate(&models.Worker{}, &models.FRPClient{}, &models.FRPClientProxy{}, &models.FRPClientVisitor{}))
	instance.SetWorkerRuntimeCache(workerd.NewWorkerRuntimeCache(instance.GetControlConnections()))
	owner := &models.UserEntity{UserID: 1, TenantID: 1}
	ctx := app.NewContext(context.WithValue(context.Background(), defs.UserInfoKey, owner), instance)
	require.NoError(t, dao.NewMutation(ctx).CreateAgent(owner, &models.Agent{
		AgentID: "a2", Name: "a2", Secret: "secret-2",
	}))
	require.NoError(t, dao.NewMutation(ctx).CreateWorkerForAgents(owner, &models.Worker{
		WorkerEntity: &models.WorkerEntity{ID: "worker", Name: "worker"},
		Agents:       []models.Agent{{AgentID: "a1"}, {AgentID: "a2"}},
	}))
	instance.GetControlConnections().Publish(defs.NewConnector("a1", "session-1", nil))
	instance.GetControlConnections().Publish(defs.NewConnector("a2", "session-2", nil))
	return instance, owner
}
