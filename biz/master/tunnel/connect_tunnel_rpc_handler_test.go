package tunnel

import (
	"context"
	"errors"
	"io"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/glebarez/sqlite"
	"github.com/sourcegraph/conc"
	"google.golang.org/grpc/metadata"
	"google.golang.org/protobuf/proto"
	"gorm.io/gorm"
)

const tunnelConnectTestTimeout = time.Second

type fakeTunnelServer struct {
	ctx         context.Context
	recvMessage *pb.TunnelMessage
	recvErr     error
	sendErr     error
	sent        chan *pb.TunnelMessage
	recvCalls   atomic.Int32
	sendCalls   atomic.Int32
}

func newFakeTunnelServer(ctx context.Context, message *pb.TunnelMessage) *fakeTunnelServer {
	return &fakeTunnelServer{
		ctx:         ctx,
		recvMessage: message,
		sent:        make(chan *pb.TunnelMessage, 2),
	}
}

func (s *fakeTunnelServer) Recv() (*pb.TunnelMessage, error) {
	if s.recvCalls.Add(1) == 1 {
		return s.recvMessage, s.recvErr
	}
	return nil, io.EOF
}

func (s *fakeTunnelServer) Send(message *pb.TunnelMessage) error {
	s.sendCalls.Add(1)
	s.sent <- message
	return s.sendErr
}

func (s *fakeTunnelServer) SetHeader(metadata.MD) error { return nil }

func (s *fakeTunnelServer) SendHeader(metadata.MD) error { return nil }

func (s *fakeTunnelServer) SetTrailer(metadata.MD) {}

func (s *fakeTunnelServer) Context() context.Context { return s.ctx }

func (s *fakeTunnelServer) SendMsg(message any) error {
	tunnelMessage, ok := message.(*pb.TunnelMessage)
	if !ok {
		return io.ErrUnexpectedEOF
	}
	return s.Send(tunnelMessage)
}

func (s *fakeTunnelServer) RecvMsg(message any) error {
	tunnelMessage, ok := message.(*pb.TunnelMessage)
	if !ok {
		return io.ErrUnexpectedEOF
	}
	received, err := s.Recv()
	if err != nil {
		return err
	}
	proto.Reset(tunnelMessage)
	proto.Merge(tunnelMessage, received)
	return nil
}

func TestTunnelConnectAuthenticatesAttachesAcknowledgesExactlyOnceAndWaits(t *testing.T) {
	ctx, manager, _ := newTunnelConnectTestContext(t)
	if err := manager.Reserve("session-1", "client-1"); err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	stream := newFakeTunnelServer(context.Background(), validTunnelMessage("client-1", "secret-1", "session-1"))
	result := make(chan error, 1)
	var waitGroup conc.WaitGroup
	waitGroup.Go(func() { result <- TunnelConnect(ctx, stream) })
	t.Cleanup(func() {
		manager.Cancel("session-1")
		waitGroup.Wait()
	})

	ack := receiveSentMessage(t, stream)
	wantAck := &pb.TunnelMessage{Data: []byte("ok")}
	if !proto.Equal(ack, wantAck) {
		t.Fatalf("ack = %v, want exact %v", ack, wantAck)
	}
	if calls := stream.sendCalls.Load(); calls != 1 {
		t.Fatalf("Send() calls = %d, want 1", calls)
	}
	attached, err := manager.WaitForStream(context.Background(), "session-1")
	if err != nil {
		t.Fatalf("WaitForStream() error = %v", err)
	}
	if attached != stream {
		t.Fatal("TunnelConnect() attached a different stream")
	}
	select {
	case err := <-result:
		t.Fatalf("TunnelConnect() returned before Cancel(): %v", err)
	default:
	}

	manager.Cancel("session-1")
	if err := receiveTunnelConnectResult(t, result); err != nil {
		t.Fatalf("TunnelConnect() error = %v, want nil", err)
	}
	waitGroup.Wait()
	if calls := stream.recvCalls.Load(); calls != 1 {
		t.Fatalf("Recv() calls = %d, want 1", calls)
	}
}

func TestTunnelConnectRejectsUnsolicitedStreamWithoutAck(t *testing.T) {
	ctx, manager, _ := newTunnelConnectTestContext(t)
	stream := newFakeTunnelServer(context.Background(), validTunnelMessage("client-1", "secret-1", "missing"))

	if err := TunnelConnect(ctx, stream); err == nil {
		t.Fatal("TunnelConnect() unsolicited stream error = nil")
	}
	assertNoAck(t, stream)
	manager.Cancel("missing")
	if err := manager.Reserve("missing", "client-1"); err != nil {
		t.Fatalf("unsolicited stream created a reservation: %v", err)
	}
}

func TestTunnelConnectWrongAuthenticatedAgentDoesNotConsumeReservation(t *testing.T) {
	ctx, manager, _ := newTunnelConnectTestContext(t)
	if err := manager.Reserve("session-1", "client-1"); err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	wrong := newFakeTunnelServer(context.Background(), validTunnelMessage("client-2", "secret-2", "session-1"))
	if err := TunnelConnect(ctx, wrong); err == nil {
		t.Fatal("TunnelConnect() wrong-client error = nil")
	}
	assertNoAck(t, wrong)

	correct := newFakeTunnelServer(context.Background(), validTunnelMessage("client-1", "secret-1", "session-1"))
	result := make(chan error, 1)
	var waitGroup conc.WaitGroup
	waitGroup.Go(func() { result <- TunnelConnect(ctx, correct) })
	receiveSentMessage(t, correct)
	manager.Cancel("session-1")
	if err := receiveTunnelConnectResult(t, result); err != nil {
		t.Fatalf("correct TunnelConnect() after wrong client error = %v", err)
	}
	waitGroup.Wait()
}

func TestTunnelConnectRejectsDuplicateStreamWithoutAffectingOriginal(t *testing.T) {
	ctx, manager, _ := newTunnelConnectTestContext(t)
	if err := manager.Reserve("session-1", "client-1"); err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	original := newFakeTunnelServer(context.Background(), validTunnelMessage("client-1", "secret-1", "session-1"))
	originalResult := make(chan error, 1)
	var waitGroup conc.WaitGroup
	waitGroup.Go(func() { originalResult <- TunnelConnect(ctx, original) })
	receiveSentMessage(t, original)

	duplicate := newFakeTunnelServer(context.Background(), validTunnelMessage("client-1", "secret-1", "session-1"))
	if err := TunnelConnect(ctx, duplicate); err == nil {
		t.Fatal("TunnelConnect() duplicate error = nil")
	}
	assertNoAck(t, duplicate)
	attached, err := manager.WaitForStream(context.Background(), "session-1")
	if err != nil {
		t.Fatalf("WaitForStream() after duplicate error = %v", err)
	}
	if attached != original {
		t.Fatal("duplicate stream replaced original")
	}

	manager.Cancel("session-1")
	if err := receiveTunnelConnectResult(t, originalResult); err != nil {
		t.Fatalf("original TunnelConnect() error = %v", err)
	}
	waitGroup.Wait()
}

func TestTunnelConnectRejectsCanceledAndExpiredReservationsWithoutAck(t *testing.T) {
	tests := []struct {
		name    string
		prepare func(*testing.T, *TunnelMgr, *manualScheduler)
	}{
		{
			name: "canceled",
			prepare: func(t *testing.T, manager *TunnelMgr, _ *manualScheduler) {
				t.Helper()
				manager.Cancel("session-1")
			},
		},
		{
			name: "expired",
			prepare: func(t *testing.T, _ *TunnelMgr, scheduler *manualScheduler) {
				t.Helper()
				scheduler.fire(t, 0, false)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, manager, scheduler := newTunnelConnectTestContext(t)
			if err := manager.Reserve("session-1", "client-1"); err != nil {
				t.Fatalf("Reserve() error = %v", err)
			}
			tt.prepare(t, manager, scheduler)
			stream := newFakeTunnelServer(context.Background(), validTunnelMessage("client-1", "secret-1", "session-1"))
			if err := TunnelConnect(ctx, stream); err == nil {
				t.Fatalf("TunnelConnect() %s reservation error = nil", tt.name)
			}
			assertNoAck(t, stream)
		})
	}
}

func TestTunnelConnectAckSendErrorCancelsAttachedSession(t *testing.T) {
	ctx, manager, _ := newTunnelConnectTestContext(t)
	if err := manager.Reserve("session-1", "client-1"); err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	sendErr := errors.New("send failed")
	stream := newFakeTunnelServer(context.Background(), validTunnelMessage("client-1", "secret-1", "session-1"))
	stream.sendErr = sendErr

	if err := TunnelConnect(ctx, stream); err != sendErr {
		t.Fatalf("TunnelConnect() error = %v, want exact %v", err, sendErr)
	}
	if calls := stream.sendCalls.Load(); calls != 1 {
		t.Fatalf("Send() calls = %d, want 1", calls)
	}
	if _, err := manager.WaitForStream(context.Background(), "session-1"); err == nil {
		t.Fatal("ack Send error left attached stream available")
	}
	if sessionStream(t, manager, "session-1") != nil {
		t.Fatal("ack Send error retained gRPC stream")
	}
	if _, err := manager.Attach("session-1", "client-1", stream); err == nil {
		t.Fatal("ack Send error did not leave canceled tombstone")
	}
}

func TestTunnelConnectStreamContextCancelCancelsSession(t *testing.T) {
	ctx, manager, _ := newTunnelConnectTestContext(t)
	if err := manager.Reserve("session-1", "client-1"); err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	streamContext, cancelStream := context.WithCancel(context.Background())
	stream := newFakeTunnelServer(streamContext, validTunnelMessage("client-1", "secret-1", "session-1"))
	result := make(chan error, 1)
	var waitGroup conc.WaitGroup
	waitGroup.Go(func() { result <- TunnelConnect(ctx, stream) })
	receiveSentMessage(t, stream)

	cancelStream()
	if err := receiveTunnelConnectResult(t, result); !errors.Is(err, context.Canceled) {
		t.Fatalf("TunnelConnect() error = %v, want context.Canceled", err)
	}
	waitGroup.Wait()
	if _, err := manager.WaitForStream(context.Background(), "session-1"); err == nil {
		t.Fatal("stream context cancellation left stream available")
	}
	if _, err := manager.Attach("session-1", "client-1", stream); err == nil {
		t.Fatal("stream context cancellation allowed late Attach()")
	}
}

func TestTunnelConnectValidatesFirstFrameBeforeAttach(t *testing.T) {
	tests := []struct {
		name     string
		message  *pb.TunnelMessage
		recvErr  error
		wantNil  bool
		contains string
	}{
		{name: "EOF", recvErr: io.EOF, wantNil: true},
		{name: "receive error", recvErr: errors.New("receive failed"), contains: "receive failed"},
		{name: "missing base", message: &pb.TunnelMessage{SessionId: "session-1"}, contains: "base"},
		{name: "empty client id", message: validTunnelMessage("", "secret-1", "session-1"), contains: "invalid"},
		{name: "empty client secret", message: validTunnelMessage("client-1", "", "session-1"), contains: "invalid"},
		{name: "wrong client secret", message: validTunnelMessage("client-1", "wrong-secret", "session-1")},
		{name: "empty session", message: validTunnelMessage("client-1", "secret-1", ""), contains: "session"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, manager, _ := newTunnelConnectTestContext(t)
			if err := manager.Reserve("session-1", "client-1"); err != nil {
				t.Fatalf("Reserve() error = %v", err)
			}
			stream := newFakeTunnelServer(context.Background(), tt.message)
			stream.recvErr = tt.recvErr
			err := TunnelConnect(ctx, stream)
			if tt.wantNil {
				if err != nil {
					t.Fatalf("TunnelConnect() error = %v, want nil", err)
				}
			} else if err == nil {
				t.Fatal("TunnelConnect() error = nil")
			} else if tt.contains != "" && !strings.Contains(strings.ToLower(err.Error()), tt.contains) {
				t.Fatalf("TunnelConnect() error = %q, want %q", err, tt.contains)
			}
			assertNoAck(t, stream)
			if _, attachErr := manager.Attach("session-1", "client-1", &tunnelServerStub{}); attachErr != nil {
				t.Fatalf("invalid first frame consumed reservation: %v", attachErr)
			}
		})
	}
}

func newTunnelConnectTestContext(t *testing.T) (*app.Context, *TunnelMgr, *manualScheduler) {
	t.Helper()

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if sqlDB, dbErr := db.DB(); dbErr != nil {
		t.Fatalf("get sql.DB: %v", dbErr)
	} else {
		sqlDB.SetMaxOpenConns(1)
	}
	if err := db.AutoMigrate(&models.Agent{}); err != nil {
		t.Fatalf("automigrate client: %v", err)
	}

	dbManager := models.NewDBManager(defs.DBTypeSQLite3)
	dbManager.SetDB(defs.DBTypeSQLite3, defs.DBRoleDefault, db)
	appInstance := app.NewApp()
	appInstance.SetDBManager(dbManager)
	manager, scheduler := newManualTunnelMgr(t)
	appInstance.SetTunnelMgr(manager)
	ctx := app.NewContext(context.Background(), appInstance)
	for _, record := range []models.Agent{
		{AgentID: "client-1", Secret: "secret-1", OwnerUserID: 1, TenantID: 1, DesiredState: pb.AgentDesiredState_AGENT_DESIRED_STATE_STOPPED},
		{AgentID: "client-2", Secret: "secret-2", OwnerUserID: 1, TenantID: 1},
	} {
		if err := db.Create(&record).Error; err != nil {
			t.Fatal(err)
		}
	}
	return ctx, manager, scheduler
}

func validTunnelMessage(clientID, secret, sessionID string) *pb.TunnelMessage {
	return &pb.TunnelMessage{
		Base: &pb.AgentBase{
			AgentId: clientID,
			Secret:  secret,
		},
		SessionId: sessionID,
	}
}

func receiveSentMessage(t *testing.T, stream *fakeTunnelServer) *pb.TunnelMessage {
	t.Helper()
	select {
	case message := <-stream.sent:
		return message
	case <-time.After(tunnelConnectTestTimeout):
		t.Fatal("stream did not send a message")
		return nil
	}
}

func receiveTunnelConnectResult(t *testing.T, result <-chan error) error {
	t.Helper()
	select {
	case err := <-result:
		return err
	case <-time.After(tunnelConnectTestTimeout):
		t.Fatal("TunnelConnect() did not return")
		return nil
	}
}

func assertNoAck(t *testing.T, stream *fakeTunnelServer) {
	t.Helper()
	if calls := stream.sendCalls.Load(); calls != 0 {
		t.Fatalf("Send() calls = %d, want 0", calls)
	}
	select {
	case message := <-stream.sent:
		t.Fatalf("unexpected ack: %v", message)
	default:
	}
}
