package rpc

import (
	"context"
	"errors"
	"io"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/glebarez/sqlite"
	"github.com/sourcegraph/conc"
	"github.com/sourcegraph/conc/pool"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"gorm.io/gorm"
)

func TestCallAgentTypedDecodesResponse(t *testing.T) {
	data, err := proto.Marshal(&pb.CommonResponse{Status: &pb.Status{Message: "agent response"}})
	require.NoError(t, err)
	failure, err := proto.Marshal(&pb.ControlError{Code: int32(codes.Unimplemented), Message: "unsupported"})
	require.NoError(t, err)
	for _, tc := range []struct {
		name        string
		event       pb.Event
		data        []byte
		wantMessage string
		wantError   bool
	}{
		{"success", pb.Event_EVENT_PONG, data, "agent response", false},
		{"empty protobuf", pb.Event_EVENT_PONG, nil, "", false},
		{"malformed protobuf", pb.Event_EVENT_PONG, []byte{0xff}, "", true},
		{"control error", pb.Event_EVENT_ERROR, failure, "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel, stream := newCallAgentTestContext(t)
			defer cancel()
			result := make(chan error, 1)
			response := &pb.CommonResponse{}
			var workers conc.WaitGroup
			workers.Go(func() { result <- CallAgentTyped(ctx, "client-1", pb.Event_EVENT_PING, &pb.CommonRequest{}, response) })
			request := receiveCallAgentRequest(t, stream.sent)
			stream.recv <- callAgentRecvResult{message: &pb.AgentMessage{
				AgentId: request.GetAgentId(), SessionId: request.GetSessionId(), RequestId: request.GetRequestId(),
				Kind: pb.MessageKind_MESSAGE_KIND_RESPONSE, Event: tc.event, Data: tc.data,
			}}
			stream.recv <- callAgentRecvResult{err: io.EOF}
			require.ErrorIs(t, Recv(ctx.GetApp(), ctx.GetApp().GetControlConnections().Get("client-1")), io.EOF)
			err := receiveCallAgentError(t, result)
			workers.Wait()
			if tc.wantError {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
				require.Equal(t, tc.wantMessage, response.GetStatus().GetMessage())
			}
			if tc.event == pb.Event_EVENT_ERROR {
				require.Equal(t, codes.Unimplemented, status.Code(err))
			}
			assertPendingResponseDeleted(t, ctx.GetApp(), request.GetRequestId())
		})
	}
}

func TestCallAgentConnectorKeepsCapturedConnection(t *testing.T) {
	ctx, _, stream := newCallAgentTestContext(t)
	old := ctx.GetApp().GetControlConnections().Get("client-1")
	replacementStream := newCallAgentTestStream()
	replacement := defs.NewConnector("client-1", "replacement", replacementStream)
	ctx.GetApp().GetControlConnections().Publish(replacement)
	_, err := CallAgentConnector(ctx, old, pb.Event_EVENT_PING, &pb.CommonRequest{})
	require.Error(t, err)
	require.Empty(t, stream.sent)
	require.Empty(t, replacementStream.sent)
	require.Same(t, replacement, ctx.GetApp().GetControlConnections().Get("client-1"))
	_, err = CallAgentConnector(ctx, nil, pb.Event_EVENT_PING, &pb.CommonRequest{})
	require.ErrorIs(t, err, defs.ErrConnectorStreamUnavailable)
}

const callAgentTestTimeout = time.Second

type callAgentRecvResult struct {
	message *pb.AgentMessage
	err     error
}

type callAgentTestStream struct {
	grpc.ServerStream
	sendErr error
	sent    chan *pb.MasterMessage
	recv    chan callAgentRecvResult
}

type blockingErrorStream struct {
	grpc.ServerStream
	started chan struct{}
	release chan struct{}
	err     error
}

type failAfterFirstSendStream struct {
	grpc.ServerStream
	wantErr   error
	sent      chan *pb.MasterMessage
	sendCount atomic.Int32
}

func (s *failAfterFirstSendStream) Send(message *pb.MasterMessage) error {
	s.sent <- message
	if s.sendCount.Add(1) > 1 {
		return s.wantErr
	}
	return nil
}

func (*failAfterFirstSendStream) Recv() (*pb.AgentMessage, error) {
	return nil, context.Canceled
}

func (s *blockingErrorStream) Send(*pb.MasterMessage) error {
	close(s.started)
	<-s.release
	return s.err
}

func (*blockingErrorStream) Recv() (*pb.AgentMessage, error) {
	return nil, context.Canceled
}

func newCallAgentTestStream() *callAgentTestStream {
	return &callAgentTestStream{
		sent: make(chan *pb.MasterMessage, 4),
		recv: make(chan callAgentRecvResult, 4),
	}
}

func (s *callAgentTestStream) Send(message *pb.MasterMessage) error {
	s.sent <- message
	return s.sendErr
}

func (s *callAgentTestStream) Recv() (*pb.AgentMessage, error) {
	result := <-s.recv
	return result.message, result.err
}

func TestCallAgentContextCancelReturnsAndDeletesPendingResponse(t *testing.T) {
	ctx, cancel, stream := newCallAgentTestContext(t)
	result := make(chan error, 1)
	var waitGroup conc.WaitGroup
	waitGroup.Go(func() {
		_, err := CallAgent(ctx, "client-1", pb.Event_EVENT_PING, &pb.CommonRequest{})
		result <- err
	})

	request := receiveCallAgentRequest(t, stream.sent)
	pending := loadPendingResponse(t, ctx.GetApp(), request.GetRequestId())
	cancel()

	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("CallAgent() error = %v, want context.Canceled", err)
		}
	case <-time.After(callAgentTestTimeout):
		pending <- &pb.AgentMessage{RequestId: request.GetRequestId()}
		<-result
		t.Fatal("CallAgent() did not return after request context cancellation")
	}
	waitGroup.Wait()
	assertPendingResponseDeleted(t, ctx.GetApp(), request.GetRequestId())
}

func TestCallAgentSendErrorDeletesPendingResponse(t *testing.T) {
	ctx, _, stream := newCallAgentTestContext(t)
	stream.sendErr = errors.New("send failed")

	_, err := CallAgent(ctx, "client-1", pb.Event_EVENT_PING, &pb.CommonRequest{})
	if !errors.Is(err, stream.sendErr) {
		t.Fatalf("CallAgent() error = %v, want %v", err, stream.sendErr)
	}
	request := receiveCallAgentRequest(t, stream.sent)
	assertPendingResponseDeleted(t, ctx.GetApp(), request.GetRequestId())
	require.Nil(t, ctx.GetApp().GetControlConnections().Get("client-1"),
		"an immediate terminal send error must remove the current connector")
}

func TestCallAgentOldSendErrorDoesNotRemoveReplacementConnector(t *testing.T) {
	appInstance := app.NewApp()
	clientsManager := NewControlConnections()
	oldStream := &blockingErrorStream{
		started: make(chan struct{}), release: make(chan struct{}), err: errors.New("old send failed"),
	}
	replacementStream := newCallAgentTestStream()
	oldConnector := defs.NewConnector("client-1", "session-1", oldStream)
	clientsManager.Publish(oldConnector)
	appInstance.SetControlConnections(clientsManager)
	appInstance.SetAgentRecvMap(&sync.Map{})
	ctx := app.NewContext(context.Background(), appInstance)

	result := make(chan error, 1)
	var waitGroup conc.WaitGroup
	waitGroup.Go(func() {
		_, err := CallAgent(ctx, "client-1", pb.Event_EVENT_PING, &pb.CommonRequest{})
		result <- err
	})
	<-oldStream.started
	replacement := defs.NewConnector("client-1", "session-1", replacementStream)
	clientsManager.Publish(replacement)
	close(oldStream.release)

	require.ErrorIs(t, <-result, oldStream.err)
	waitGroup.Wait()
	require.Same(t, replacement, clientsManager.Get("client-1"),
		"an old connector failure must not remove its replacement")
}

func TestCallAgentRemovesDelayedTerminalConnectorOnNextCall(t *testing.T) {
	appInstance := app.NewApp()
	clientsManager := NewControlConnections()
	stream := &blockingErrorStream{
		started: make(chan struct{}), release: make(chan struct{}), err: errors.New("delayed transport failure"),
	}
	connector := defs.NewConnector("client-1", "session-1", stream)
	clientsManager.Publish(connector)
	appInstance.SetControlConnections(clientsManager)
	appInstance.SetAgentRecvMap(&sync.Map{})

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	firstResult := make(chan error, 1)
	var workers conc.WaitGroup
	workers.Go(func() {
		_, err := CallAgent(app.NewContext(ctx, appInstance), "client-1", pb.Event_EVENT_PING, &pb.CommonRequest{})
		firstResult <- err
	})
	receiveCallAgentEvent(t, stream.started, "delayed transport Send start")

	returnedBeforeRelease := false
	var firstErr error
	select {
	case firstErr = <-firstResult:
		returnedBeforeRelease = true
	case <-time.After(100 * time.Millisecond):
	}
	close(stream.release)
	if !returnedBeforeRelease {
		firstErr = receiveCallAgentError(t, firstResult)
	}
	workers.Wait()
	require.True(t, returnedBeforeRelease, "CallAgent must return at its deadline while transport Send is blocked")
	require.ErrorIs(t, firstErr, context.DeadlineExceeded)
	receiveCallAgentEvent(t, connector.Done(), "delayed connector termination")
	require.Same(t, connector, clientsManager.Get("client-1"))

	_, secondErr := CallAgent(app.NewContext(context.Background(), appInstance), "client-1", pb.Event_EVENT_PING, &pb.CommonRequest{})
	require.ErrorIs(t, secondErr, defs.ErrConnectorGenerationEnded)
	require.Nil(t, clientsManager.Get("client-1"),
		"a later not-attempted call must remove the already-terminal connector")
}

func TestCallAgentEventErrorDeletesPendingResponse(t *testing.T) {
	ctx, _, stream := newCallAgentTestContext(t)
	result := make(chan error, 1)
	var waitGroup conc.WaitGroup
	waitGroup.Go(func() {
		_, err := CallAgent(ctx, "client-1", pb.Event_EVENT_PING, &pb.CommonRequest{})
		result <- err
	})

	request := receiveCallAgentRequest(t, stream.sent)
	pending := loadPendingResponse(t, ctx.GetApp(), request.GetRequestId())
	pending <- &pb.AgentMessage{
		Event:     pb.Event_EVENT_ERROR,
		RequestId: request.GetRequestId(),
		Data:      []byte("client failed"),
	}

	select {
	case err := <-result:
		if err == nil {
			t.Fatal("CallAgent() returned nil error for EVENT_ERROR")
		}
	case <-time.After(callAgentTestTimeout):
		t.Fatal("CallAgent() did not return client EVENT_ERROR")
	}
	waitGroup.Wait()
	assertPendingResponseDeleted(t, ctx.GetApp(), request.GetRequestId())
}

func TestCallAgentPendingResponseAllowsLateNonBlockingDelivery(t *testing.T) {
	ctx, cancel, stream := newCallAgentTestContext(t)
	result := make(chan error, 1)
	var waitGroup conc.WaitGroup
	waitGroup.Go(func() {
		_, err := CallAgent(ctx, "client-1", pb.Event_EVENT_PING, &pb.CommonRequest{})
		result <- err
	})

	request := receiveCallAgentRequest(t, stream.sent)
	pending := loadPendingResponse(t, ctx.GetApp(), request.GetRequestId())
	if cap(pending) != 1 {
		pending <- &pb.AgentMessage{RequestId: request.GetRequestId()}
		<-result
		waitGroup.Wait()
		t.Fatalf("pending response channel capacity = %d, want 1", cap(pending))
	}

	cancel()
	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("CallAgent() error = %v, want context.Canceled", err)
		}
	case <-time.After(callAgentTestTimeout):
		t.Fatal("CallAgent() did not return after cancellation")
	}
	waitGroup.Wait()

	select {
	case pending <- &pb.AgentMessage{RequestId: request.GetRequestId()}:
	default:
		t.Fatal("late response delivery blocked after CallAgent cancellation")
	}
}

func TestCallAgentReturnsWhenConnectorRecvEndsAndDeletesPendingResponse(t *testing.T) {
	appInstance := app.NewApp()
	clientsManager := NewControlConnections()
	stream := newCallAgentTestStream()
	connector := defs.NewConnector("client-1", "session-1", stream)
	clientsManager.Publish(connector)
	appInstance.SetControlConnections(clientsManager)
	appInstance.SetAgentRecvMap(&sync.Map{})
	ctx := app.NewContext(context.Background(), appInstance)

	callResult := make(chan error, 1)
	recvResult := make(chan error, 1)
	var workers conc.WaitGroup
	workers.Go(func() {
		_, err := CallAgent(ctx, "client-1", pb.Event_EVENT_PING, &pb.CommonRequest{})
		callResult <- err
	})
	request := receiveCallAgentRequest(t, stream.sent)
	pending := loadPendingResponse(t, appInstance, request.GetRequestId())
	workers.Go(func() { recvResult <- Recv(appInstance, connector) })
	stream.recv <- callAgentRecvResult{err: io.EOF}
	require.ErrorIs(t, receiveCallAgentError(t, recvResult), io.EOF)

	select {
	case err := <-callResult:
		require.ErrorIs(t, err, defs.ErrConnectorGenerationEnded)
		require.ErrorIs(t, err, io.EOF)
	case <-time.After(callAgentTestTimeout):
		pending <- &pb.AgentMessage{RequestId: request.GetRequestId()}
		<-callResult
		workers.Wait()
		t.Fatal("CallAgent() did not return after connector Recv ended")
	}
	workers.Wait()
	assertPendingResponseDeleted(t, appInstance, request.GetRequestId())
}

func TestConnectorAttemptedSendFailureWakesOtherPendingCall(t *testing.T) {
	appInstance := app.NewApp()
	clientsManager := NewControlConnections()
	wantErr := errors.New("send failed")
	stream := &failAfterFirstSendStream{
		wantErr: wantErr, sent: make(chan *pb.MasterMessage, 2),
	}
	connector := defs.NewConnector("client-1", "session-1", stream)
	clientsManager.Publish(connector)
	appInstance.SetControlConnections(clientsManager)
	appInstance.SetAgentRecvMap(&sync.Map{})
	ctx := app.NewContext(context.Background(), appInstance)

	firstResult := make(chan error, 1)
	secondResult := make(chan error, 1)
	var workers conc.WaitGroup
	workers.Go(func() {
		_, err := CallAgent(ctx, "client-1", pb.Event_EVENT_PING, &pb.CommonRequest{})
		firstResult <- err
	})
	firstRequest := receiveCallAgentRequest(t, stream.sent)
	loadPendingResponse(t, appInstance, firstRequest.GetRequestId())
	workers.Go(func() {
		_, err := CallAgentConnector(ctx, connector, pb.Event_EVENT_PING, &pb.CommonRequest{})
		secondResult <- err
	})
	secondRequest := receiveCallAgentRequest(t, stream.sent)

	require.ErrorIs(t, receiveCallAgentError(t, secondResult), wantErr)
	firstErr := receiveCallAgentError(t, firstResult)
	require.ErrorIs(t, firstErr, defs.ErrConnectorGenerationEnded)
	require.ErrorIs(t, firstErr, wantErr)
	workers.Wait()
	assertPendingResponseDeleted(t, appInstance, firstRequest.GetRequestId())
	assertPendingResponseDeleted(t, appInstance, secondRequest.GetRequestId())
}

func TestCallAgentUsesDeliveredResponseWhenRecvThenEnds(t *testing.T) {
	appInstance := app.NewApp()
	clientsManager := NewControlConnections()
	stream := newCallAgentTestStream()
	connector := defs.NewConnector("client-1", "session-1", stream)
	clientsManager.Publish(connector)
	appInstance.SetControlConnections(clientsManager)
	appInstance.SetAgentRecvMap(&sync.Map{})
	ctx := app.NewContext(context.Background(), appInstance)

	callResult := make(chan callAgentRecvResult, 1)
	recvResult := make(chan error, 1)
	var workers conc.WaitGroup
	workers.Go(func() {
		response, err := CallAgent(ctx, "client-1", pb.Event_EVENT_PING, &pb.CommonRequest{})
		callResult <- callAgentRecvResult{message: response, err: err}
	})
	request := receiveCallAgentRequest(t, stream.sent)
	response := &pb.AgentMessage{AgentId: request.GetAgentId(), SessionId: request.GetSessionId(), Kind: pb.MessageKind_MESSAGE_KIND_RESPONSE, Event: pb.Event_EVENT_PONG, RequestId: request.GetRequestId(), Data: []byte("response")}
	workers.Go(func() { recvResult <- Recv(appInstance, connector) })
	stream.recv <- callAgentRecvResult{message: response}
	stream.recv <- callAgentRecvResult{err: io.EOF}
	require.ErrorIs(t, receiveCallAgentError(t, recvResult), io.EOF)

	call := receiveCallAgentResult(t, callResult)
	require.NoError(t, call.err)
	require.Same(t, response, call.message)
	require.ErrorIs(t, connector.TerminalError(), io.EOF)
	workers.Wait()
	assertPendingResponseDeleted(t, appInstance, request.GetRequestId())
}

func TestRecvDoesNotBlockOnLateResponseToFullPendingChannel(t *testing.T) {
	ctx, _, stream := newCallAgentTestContext(t)
	pending := make(chan *pb.AgentMessage, 1)
	pending <- &pb.AgentMessage{RequestId: "already-delivered"}
	ctx.GetApp().GetAgentRecvMap().Store("late-session", &pendingAgentRequest{connector: ctx.GetApp().GetControlConnections().Get("client-1"), event: pb.Event_EVENT_PONG, response: pending})
	stream.recv <- callAgentRecvResult{message: &pb.AgentMessage{AgentId: "client-1", SessionId: "session-1", Kind: pb.MessageKind_MESSAGE_KIND_RESPONSE, Event: pb.Event_EVENT_PONG, RequestId: "late-session"}}
	stream.recv <- callAgentRecvResult{err: io.EOF}

	require.ErrorIs(t, Recv(ctx.GetApp(), ctx.GetApp().GetControlConnections().Get("client-1")), io.EOF)
}

func TestConcurrentCallAgentSerializesSendsAndCorrelatesResponses(t *testing.T) {
	appInstance := app.NewApp()
	clientsManager := NewControlConnections()
	stream := newTrackingCallAgentStream(t)
	connector := defs.NewConnector("client-1", "session-1", stream)
	clientsManager.Publish(connector)
	appInstance.SetControlConnections(clientsManager)
	appInstance.SetAgentRecvMap(&sync.Map{})
	ctx := app.NewContext(context.Background(), appInstance)

	var receiver conc.WaitGroup
	receiver.Go(func() {
		require.ErrorIs(t, Recv(appInstance, connector), io.EOF)
	})
	results := pool.NewWithResults[*pb.AgentMessage]().WithErrors().WithMaxGoroutines(8)
	for range 3 {
		results.Go(func() (*pb.AgentMessage, error) {
			return CallAgent(ctx, "client-1", pb.Event_EVENT_PING, &pb.CommonRequest{})
		})
	}
	responses, err := results.Wait()
	require.NoError(t, err)
	stream.finish()
	receiver.Wait()
	require.Equal(t, int32(1), stream.maxConcurrentSend.Load())
	require.Len(t, responses, 3)
	sessions := make(map[string]struct{}, 3)
	for _, response := range responses {
		require.NotEmpty(t, response.GetRequestId())
		require.Equal(t, response.GetRequestId(), string(response.GetData()))
		sessions[response.GetRequestId()] = struct{}{}
	}
	require.Len(t, sessions, 3)
}

func TestCallAgentCanceledWhileWaitingForSendKeepsCurrentConnector(t *testing.T) {
	appInstance := app.NewApp()
	clientsManager := NewControlConnections()
	stream := newBlockingCallAgentStream(t)
	connector := defs.NewConnector("client-1", "session-1", stream)
	clientsManager.Publish(connector)
	appInstance.SetControlConnections(clientsManager)
	appInstance.SetAgentRecvMap(&sync.Map{})

	firstCtx, firstCancel := context.WithCancel(context.Background())
	defer firstCancel()
	firstResult := make(chan error, 1)
	var workers conc.WaitGroup
	workers.Go(func() {
		_, err := CallAgent(app.NewContext(firstCtx, appInstance), "client-1", pb.Event_EVENT_PING, &pb.CommonRequest{})
		firstResult <- err
	})
	stream.waitStarted(t)

	waitCtx, waitCancel := context.WithCancel(context.Background())
	waitResult := make(chan error, 1)
	waitStarted := make(chan struct{})
	workers.Go(func() {
		close(waitStarted)
		_, err := CallAgent(app.NewContext(waitCtx, appInstance), "client-1", pb.Event_EVENT_PING, &pb.CommonRequest{})
		waitResult <- err
	})
	receiveCallAgentEvent(t, waitStarted, "waiting CallAgent start")
	waitCancel()
	require.ErrorIs(t, receiveCallAgentError(t, waitResult), context.Canceled)
	require.Equal(t, int32(1), stream.sendCount.Load())
	require.Same(t, connector, clientsManager.Get("client-1"))

	stream.release()
	firstCancel()
	require.ErrorIs(t, receiveCallAgentError(t, firstResult), context.Canceled)
	workers.Wait()
}

func newCallAgentTestContext(t *testing.T) (*app.Context, context.CancelFunc, *callAgentTestStream) {
	t.Helper()

	appInstance := app.NewApp()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	require.NoError(t, db.AutoMigrate(&models.Agent{}))
	require.NoError(t, db.Create([]models.Agent{
		{AgentID: "client-1", Name: "client", Secret: "secret"},
		{AgentID: "a1", Name: "agent", Secret: "secret"},
	}).Error)
	manager := models.NewDBManager(defs.DBTypeSQLite3)
	manager.SetDB(defs.DBTypeSQLite3, defs.DBRoleDefault, db)
	appInstance.SetDBManager(manager)
	clientsManager := NewControlConnections()
	stream := newCallAgentTestStream()
	clientsManager.Publish(defs.NewConnector("client-1", "session-1", stream))
	appInstance.SetControlConnections(clientsManager)
	appInstance.SetAgentRecvMap(&sync.Map{})
	requestCtx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	return app.NewContext(requestCtx, appInstance), cancel, stream
}

type trackingCallAgentStream struct {
	grpc.ServerStream
	ctx               context.Context
	cancel            context.CancelFunc
	responses         chan callAgentRecvResult
	currentSend       atomic.Int32
	maxConcurrentSend atomic.Int32
}

func newTrackingCallAgentStream(t *testing.T) *trackingCallAgentStream {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	return &trackingCallAgentStream{
		ctx: ctx, cancel: cancel, responses: make(chan callAgentRecvResult, 4),
	}
}

func (s *trackingCallAgentStream) Send(message *pb.MasterMessage) error {
	current := s.currentSend.Add(1)
	defer s.currentSend.Add(-1)
	for {
		max := s.maxConcurrentSend.Load()
		if current <= max || s.maxConcurrentSend.CompareAndSwap(max, current) {
			break
		}
	}
	s.responses <- callAgentRecvResult{message: &pb.AgentMessage{
		AgentId: message.GetAgentId(), SessionId: message.GetSessionId(), Kind: pb.MessageKind_MESSAGE_KIND_RESPONSE, Event: pb.Event_EVENT_PONG, RequestId: message.GetRequestId(), Data: []byte(message.GetRequestId()),
	}}
	return nil
}

func (s *trackingCallAgentStream) Recv() (*pb.AgentMessage, error) {
	result := <-s.responses
	return result.message, result.err
}

func (s *trackingCallAgentStream) Context() context.Context { return s.ctx }
func (s *trackingCallAgentStream) finish()                  { s.responses <- callAgentRecvResult{err: io.EOF} }

type blockingCallAgentStream struct {
	grpc.ServerStream
	ctx       context.Context
	started   chan struct{}
	releaseCh chan struct{}
	sendCount atomic.Int32
}

func newBlockingCallAgentStream(t *testing.T) *blockingCallAgentStream {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	return &blockingCallAgentStream{
		ctx: ctx, started: make(chan struct{}), releaseCh: make(chan struct{}),
	}
}

func (s *blockingCallAgentStream) Send(*pb.MasterMessage) error {
	s.sendCount.Add(1)
	close(s.started)
	<-s.releaseCh
	return nil
}

func (s *blockingCallAgentStream) Recv() (*pb.AgentMessage, error) { return nil, io.EOF }
func (s *blockingCallAgentStream) Context() context.Context        { return s.ctx }
func (s *blockingCallAgentStream) waitStarted(t *testing.T) {
	receiveCallAgentEvent(t, s.started, "Send start")
}
func (s *blockingCallAgentStream) release() { close(s.releaseCh) }

func receiveCallAgentEvent(t *testing.T, event <-chan struct{}, name string) {
	t.Helper()
	select {
	case <-event:
	case <-time.After(callAgentTestTimeout):
		t.Fatalf("timed out waiting for %s", name)
	}
}

func receiveCallAgentError(t *testing.T, result <-chan error) error {
	t.Helper()
	select {
	case err := <-result:
		return err
	case <-time.After(callAgentTestTimeout):
		t.Fatal("timed out waiting for CallAgent")
		return nil
	}
}

func receiveCallAgentResult(t *testing.T, result <-chan callAgentRecvResult) callAgentRecvResult {
	t.Helper()
	select {
	case call := <-result:
		return call
	case <-time.After(callAgentTestTimeout):
		t.Fatal("timed out waiting for CallAgent response")
		return callAgentRecvResult{}
	}
}

func receiveCallAgentRequest(t *testing.T, sent <-chan *pb.MasterMessage) *pb.MasterMessage {
	t.Helper()
	select {
	case request := <-sent:
		return request
	case <-time.After(callAgentTestTimeout):
		t.Fatal("timed out waiting for CallAgent request")
		return nil
	}
}

func loadPendingResponse(t *testing.T, appInstance app.Application, sessionID string) chan *pb.AgentMessage {
	t.Helper()
	pendingAny, ok := appInstance.GetAgentRecvMap().Load(sessionID)
	if !ok {
		t.Fatalf("pending response %q not found", sessionID)
	}
	pending, ok := pendingAny.(*pendingAgentRequest)
	if !ok {
		t.Fatalf("pending response %q has type %T", sessionID, pendingAny)
	}
	return pending.response
}

func assertPendingResponseDeleted(t *testing.T, appInstance app.Application, sessionID string) {
	t.Helper()
	if _, ok := appInstance.GetAgentRecvMap().Load(sessionID); ok {
		t.Fatalf("pending response %q was not deleted", sessionID)
	}
}

func (s *callAgentTestStream) Context() context.Context { return context.Background() }

func TestAgentResponsesBindConnectionRequestAndEvent(t *testing.T) {
	ctx, _, stream := newCallAgentTestContext(t)
	connector := ctx.GetApp().GetControlConnections().Get("client-1")
	pending := &pendingAgentRequest{connector: connector, event: pb.Event_EVENT_PONG, response: make(chan *pb.AgentMessage, 1)}
	ctx.GetApp().GetAgentRecvMap().Store("request", pending)
	response := &pb.AgentMessage{AgentId: connector.AgentID, SessionId: connector.SessionID, RequestId: "request", Kind: pb.MessageKind_MESSAGE_KIND_RESPONSE, Event: pb.Event_EVENT_PONG}
	other := defs.NewConnector("other", "other-session", nil)
	require.NoError(t, handleAgentResponse(ctx, ctx.GetApp(), other, response))
	require.Empty(t, pending.response)
	wrongEvent := proto.Clone(response).(*pb.AgentMessage)
	wrongEvent.Event = pb.Event_EVENT_DATA
	require.NoError(t, dispatchAgentMessage(ctx, ctx.GetApp(), connector, wrongEvent, agentHeartbeatTimeout))
	require.Empty(t, pending.response)
	request := proto.Clone(response).(*pb.AgentMessage)
	request.Kind = pb.MessageKind_MESSAGE_KIND_REQUEST
	request.Event = pb.Event_EVENT_PING
	require.NoError(t, dispatchAgentMessage(ctx, ctx.GetApp(), connector, request, agentHeartbeatTimeout))
	require.Empty(t, pending.response)
	require.Equal(t, pb.Event_EVENT_PONG, (<-stream.sent).GetEvent())
	require.NoError(t, dispatchAgentMessage(ctx, ctx.GetApp(), connector, response, agentHeartbeatTimeout))
	require.NoError(t, dispatchAgentMessage(ctx, ctx.GetApp(), connector, response, agentHeartbeatTimeout))
	require.Len(t, pending.response, 1)
	require.Same(t, response, <-pending.response)
	replacement := defs.NewConnector(connector.AgentID, "replacement", nil)
	ctx.GetApp().GetControlConnections().Publish(replacement)
	before, _ := replacement.GetLastSeenAt()
	require.Equal(t, codes.Canceled, status.Code(dispatchAgentMessage(ctx, ctx.GetApp(), connector, request, agentHeartbeatTimeout)))
	after, _ := replacement.GetLastSeenAt()
	require.Equal(t, before, after)
}

func TestAgentHeartbeatExpiresWithoutMessages(t *testing.T) {
	ctx, _, stream := newCallAgentTestContext(t)
	connector := ctx.GetApp().GetControlConnections().Get("client-1")
	defer func() { stream.recv <- callAgentRecvResult{err: context.Canceled} }()
	err := receiveAgentMessages(ctx.GetApp(), connector, 10*time.Millisecond)
	require.Equal(t, codes.DeadlineExceeded, status.Code(err))
	require.Error(t, connector.TerminalError())
}

type blockedPongStream struct {
	*callAgentTestStream
	started chan struct{}
	release chan struct{}
}

func (s *blockedPongStream) Send(*pb.MasterMessage) error { close(s.started); <-s.release; return nil }

func TestAgentReplacementEndsBlockedPong(t *testing.T) {
	ctx, _, _ := newCallAgentTestContext(t)
	stream := &blockedPongStream{callAgentTestStream: newCallAgentTestStream(), started: make(chan struct{}), release: make(chan struct{})}
	connector := defs.NewConnector("a1", "session", stream)
	ctx.GetApp().GetControlConnections().Publish(connector)
	stream.recv <- callAgentRecvResult{message: &pb.AgentMessage{AgentId: "a1", SessionId: "session", RequestId: "ping", Kind: pb.MessageKind_MESSAGE_KIND_REQUEST, Event: pb.Event_EVENT_PING}}
	result := make(chan error, 1)
	workers := conc.NewWaitGroup()
	workers.Go(func() { result <- Recv(ctx.GetApp(), connector) })
	<-stream.started
	connector.Terminate(nil)
	var ended bool
	select {
	case <-result:
		ended = true
	case <-time.After(100 * time.Millisecond):
	}
	close(stream.release)
	stream.recv <- callAgentRecvResult{err: context.Canceled}
	if !ended {
		<-result
	}
	workers.Wait()
	require.True(t, ended, "replacement must release the handler even when Pong Send is blocked")
}

func TestAgentRepliesRespectHeartbeatTimeout(t *testing.T) {
	for _, event := range []pb.Event{pb.Event_EVENT_PING, pb.Event(9999)} {
		t.Run(event.String(), func(t *testing.T) {
			ctx, _, _ := newCallAgentTestContext(t)
			stream := &blockedPongStream{callAgentTestStream: newCallAgentTestStream(), started: make(chan struct{}), release: make(chan struct{})}
			connector := defs.NewConnector("a1", "session", stream)
			ctx.GetApp().GetControlConnections().Publish(connector)
			stream.recv <- callAgentRecvResult{message: &pb.AgentMessage{AgentId: "a1", SessionId: "session", RequestId: "request", Kind: pb.MessageKind_MESSAGE_KIND_REQUEST, Event: event}}
			result := make(chan error, 1)
			workers := conc.NewWaitGroup()
			workers.Go(func() { result <- receiveAgentMessages(ctx.GetApp(), connector, 10*time.Millisecond) })
			<-stream.started
			var ended bool
			select {
			case err := <-result:
				require.ErrorIs(t, err, context.DeadlineExceeded)
				ended = true
			case <-time.After(150 * time.Millisecond):
			}
			close(stream.release)
			stream.recv <- callAgentRecvResult{err: context.Canceled}
			if !ended {
				<-result
			}
			workers.Wait()
			require.True(t, ended, "reply Send must be bounded by heartbeat timeout for every event")
		})
	}
}
