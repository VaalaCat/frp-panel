package agentrpc

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	bizcommon "github.com/VaalaCat/frp-panel/biz/common"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/utils/logger"
	"github.com/sirupsen/logrus"
	"github.com/sourcegraph/conc"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
)

const agentControlTestTimeout = time.Second

type agentControlRecvResult struct {
	message  *pb.MasterMessage
	err      error
	observed chan struct{}
}

type agentControlTestStream struct {
	grpc.ClientStream
	ctx               context.Context
	registrationID    string
	rawMessages       bool
	recv              chan agentControlRecvResult
	sent              chan *pb.AgentMessage
	sendFunc          func(*pb.AgentMessage) error
	closeCount        atomic.Int32
	closeCalled       chan struct{}
	closeOnce         sync.Once
	closeWhileSending atomic.Bool
	recvCanceled      chan struct{}
	recvCanceledOnce  sync.Once
	recvWaiting       chan struct{}
	currentSend       atomic.Int32
	maxConcurrentSend atomic.Int32
	currentRecv       atomic.Int32
	maxConcurrentRecv atomic.Int32
}

func (s *agentControlTestStream) Send(message *pb.AgentMessage) error {
	current := s.currentSend.Add(1)
	defer s.currentSend.Add(-1)
	updateAtomicMax(&s.maxConcurrentSend, current)
	if message.GetEvent() == pb.Event_EVENT_REGISTER_AGENT {
		s.registrationID = message.GetRequestId()
	}
	s.sent <- message
	if s.sendFunc != nil {
		return s.sendFunc(message)
	}
	return nil
}

func (s *agentControlTestStream) Recv() (*pb.MasterMessage, error) {
	current := s.currentRecv.Add(1)
	defer s.currentRecv.Add(-1)
	updateAtomicMax(&s.maxConcurrentRecv, current)
	select {
	case result := <-s.recv:
		if result.observed != nil {
			close(result.observed)
		}
		return s.prepareRegistrationAck(result.message), result.err
	default:
	}
	select {
	case s.recvWaiting <- struct{}{}:
	default:
	}
	select {
	case result := <-s.recv:
		if result.observed != nil {
			close(result.observed)
		}
		return s.prepareRegistrationAck(result.message), result.err
	case <-s.ctx.Done():
		s.recvCanceledOnce.Do(func() { close(s.recvCanceled) })
		return nil, s.ctx.Err()
	}
}

func (s *agentControlTestStream) CloseSend() error {
	if s.currentSend.Load() != 0 {
		s.closeWhileSending.Store(true)
	}
	s.closeCount.Add(1)
	s.closeOnce.Do(func() { close(s.closeCalled) })
	return nil
}

func (s *agentControlTestStream) Context() context.Context { return s.ctx }

type agentControlPBClient struct {
	pb.MasterClient
	stream *agentControlTestStream
	calls  atomic.Int32
}

func (c *agentControlPBClient) Connect(ctx context.Context, _ ...grpc.CallOption) (pb.Master_ConnectClient, error) {
	c.calls.Add(1)
	c.stream.ctx = ctx
	return c.stream, nil
}

type agentControlAppMasterClient struct{ client pb.MasterClient }

func (c *agentControlAppMasterClient) Call() pb.MasterClient { return c.client }

type queuedAgentControlAttempt struct {
	stream   *agentControlTestStream
	err      error
	observed chan struct{}
}

type queuedAgentControlPBClient struct {
	pb.MasterClient
	attempts chan queuedAgentControlAttempt
	called   chan int
	calls    atomic.Int32
}

func (c *queuedAgentControlPBClient) Connect(ctx context.Context, _ ...grpc.CallOption) (pb.Master_ConnectClient, error) {
	call := int(c.calls.Add(1))
	c.called <- call
	attempt := <-c.attempts
	if attempt.observed != nil {
		close(attempt.observed)
	}
	if attempt.stream != nil {
		attempt.stream.ctx = ctx
		return attempt.stream, attempt.err
	}
	return nil, attempt.err
}

func TestRunAgentRPCAttemptSerializesConcurrentResponsesAndCorrelatesSessions(t *testing.T) {
	stream := newAgentControlTestStream()
	stream.recv <- agentControlRecvResult{message: registrationAck("client-1")}
	for i := 1; i <= 3; i++ {
		stream.recv <- agentControlRecvResult{message: &pb.MasterMessage{
			Event: pb.Event_EVENT_PING, AgentId: "client-1", SessionId: "session-1", Kind: pb.MessageKind_MESSAGE_KIND_REQUEST, RequestId: string(rune('0' + i)),
		}}
	}
	// 先收到全部响应，再模拟对端结束；断线后的 handler 现在会被立即取消。
	responses := 0
	stream.sendFunc = func(message *pb.AgentMessage) error {
		if message.GetKind() == pb.MessageKind_MESSAGE_KIND_RESPONSE {
			responses++
			if responses == 3 {
				stream.recv <- agentControlRecvResult{err: io.EOF}
			}
		}
		return nil
	}
	handlerReady := make(chan struct{}, 3)
	handlerRelease := make(chan struct{})

	result := make(chan error, 1)
	var worker conc.WaitGroup
	worker.Go(func() {
		result <- runAgentRPCAttempt(
			context.Background(), new(atomic.Pointer[agentSession]), app.NewApp(), &agentControlPBClient{stream: stream},
			"client-1", "secret",
			func(*app.Context, *pb.MasterMessage) *pb.AgentMessage {
				handlerReady <- struct{}{}
				<-handlerRelease
				return &pb.AgentMessage{Event: pb.Event_EVENT_PING}
			},
		)
	})
	for range 3 {
		receiveAgentControlEvent(t, handlerReady, "handler start")
	}
	close(handlerRelease)

	require.ErrorIs(t, receiveAgentControlError(t, result), io.EOF)
	worker.Wait()

	require.Equal(t, int32(1), stream.maxConcurrentSend.Load())
	require.Equal(t, int32(1), stream.maxConcurrentRecv.Load())
	require.Equal(t, int32(1), stream.closeCount.Load())
	registration := receiveAgentControlMessage(t, stream.sent)
	require.Equal(t, pb.Event_EVENT_REGISTER_AGENT, registration.GetEvent())
	sessions := make(map[string]struct{}, 3)
	for range 3 {
		response := receiveAgentControlMessage(t, stream.sent)
		require.Equal(t, "client-1", response.GetAgentId())
		require.NotEmpty(t, response.GetRequestId())
		sessions[response.GetRequestId()] = struct{}{}
	}
	require.Equal(t, map[string]struct{}{"1": {}, "2": {}, "3": {}}, sessions)
}

func TestRunAgentRPCAttemptBoundsHandlersAtEight(t *testing.T) {
	stream := newAgentControlTestStream()
	stream.recv <- agentControlRecvResult{message: registrationAck("client-1")}
	for i := 1; i <= 9; i++ {
		stream.recv <- agentControlRecvResult{message: &pb.MasterMessage{
			Event: pb.Event_EVENT_PING, AgentId: "client-1", SessionId: "session-1", Kind: pb.MessageKind_MESSAGE_KIND_REQUEST, RequestId: string(rune('0' + i)),
		}}
	}
	// 先收到全部响应，再模拟对端结束；断线后的 handler 现在会被立即取消。
	responses := 0
	stream.sendFunc = func(message *pb.AgentMessage) error {
		if message.GetKind() == pb.MessageKind_MESSAGE_KIND_RESPONSE {
			responses++
			if responses == 9 {
				stream.recv <- agentControlRecvResult{err: io.EOF}
			}
		}
		return nil
	}
	started := make(chan struct{}, 9)
	release := make(chan struct{}, 9)
	var current atomic.Int32
	var maximum atomic.Int32
	result := make(chan error, 1)
	var worker conc.WaitGroup
	worker.Go(func() {
		result <- runAgentRPCAttempt(
			context.Background(), new(atomic.Pointer[agentSession]), app.NewApp(), &agentControlPBClient{stream: stream},
			"client-1", "secret",
			func(*app.Context, *pb.MasterMessage) *pb.AgentMessage {
				running := current.Add(1)
				defer current.Add(-1)
				updateAtomicMax(&maximum, running)
				started <- struct{}{}
				<-release
				return nil
			},
		)
	})
	for range 8 {
		receiveAgentControlEvent(t, started, "one of first eight handlers")
	}
	select {
	case <-started:
		t.Fatal("ninth handler started before a pool slot was released")
	default:
	}
	release <- struct{}{}
	receiveAgentControlEvent(t, started, "ninth handler after slot release")
	for range 8 {
		release <- struct{}{}
	}
	require.ErrorIs(t, receiveAgentControlError(t, result), io.EOF)
	worker.Wait()
	require.Equal(t, int32(8), maximum.Load())
}

func TestAgentRPCHandlerStopWaitsForHandlerBeforeCloseSend(t *testing.T) {
	stream := newAgentControlTestStream()
	stream.recv <- agentControlRecvResult{message: registrationAck("client-1")}
	stream.recv <- agentControlRecvResult{message: &pb.MasterMessage{
		Event: pb.Event_EVENT_PING, AgentId: "client-1", SessionId: "session-1", Kind: pb.MessageKind_MESSAGE_KIND_REQUEST, RequestId: "blocked-session",
	}}
	handlerStarted := make(chan struct{})
	handlerRelease := make(chan struct{})
	handlerReturned := make(chan struct{})
	appInstance := app.NewApp()
	appInstance.SetMasterCli(&agentControlAppMasterClient{client: &agentControlPBClient{stream: stream}})
	service := NewAgentRPCHandler(
		appInstance, "client-1", "secret",
		func(*app.Context, *pb.MasterMessage) *pb.AgentMessage {
			close(handlerStarted)
			<-handlerRelease
			close(handlerReturned)
			return &pb.AgentMessage{Event: pb.Event_EVENT_PING}
		},
	)
	runReturned := make(chan struct{})
	var worker conc.WaitGroup
	worker.Go(func() {
		service.Run()
		close(runReturned)
	})
	receiveAgentControlEvent(t, handlerStarted, "blocking handler")
	service.Stop()
	service.Stop()
	receiveAgentControlEvent(t, stream.recvCanceled, "Recv cancellation")
	require.Equal(t, int32(0), stream.closeCount.Load(), "CloseSend ran while handler was blocked")
	select {
	case <-runReturned:
		t.Fatal("Run returned before the blocked handler was released")
	default:
	}

	close(handlerRelease)
	receiveAgentControlEvent(t, handlerReturned, "handler return")
	receiveAgentControlEvent(t, stream.closeCalled, "CloseSend after handler")
	receiveAgentControlEvent(t, runReturned, "Run return")
	worker.Wait()
	require.Equal(t, int32(1), stream.closeCount.Load())
	require.False(t, stream.closeWhileSending.Load())
	require.Len(t, stream.sent, 1, "response Send must be skipped after attempt cancellation")
}

func TestAgentRPCHandlerStopInterruptsPermanentRecvAndIsSafeBeforeRun(t *testing.T) {
	t.Run("during permanent Recv", func(t *testing.T) {
		stream := newAgentControlTestStream()
		stream.recv <- agentControlRecvResult{message: registrationAck("client-1")}
		appInstance := app.NewApp()
		appInstance.SetMasterCli(&agentControlAppMasterClient{client: &agentControlPBClient{stream: stream}})
		service := NewAgentRPCHandler(appInstance, "client-1", "secret", nil)
		runReturned := make(chan struct{})
		var worker conc.WaitGroup
		worker.Go(func() {
			service.Run()
			close(runReturned)
		})
		receiveAgentControlEvent(t, stream.recvWaiting, "permanent Recv")
		service.Stop()
		service.Stop()
		receiveAgentControlEvent(t, runReturned, "Run return after Stop")
		worker.Wait()
		require.Equal(t, int32(1), stream.closeCount.Load())
	})

	t.Run("before Run", func(t *testing.T) {
		stream := newAgentControlTestStream()
		client := &agentControlPBClient{stream: stream}
		appInstance := app.NewApp()
		appInstance.SetMasterCli(&agentControlAppMasterClient{client: client})
		service := NewAgentRPCHandler(appInstance, "client-1", "secret", nil)
		service.Stop()
		service.Stop()
		service.Run()
		require.Equal(t, int32(0), client.calls.Load())
		require.Equal(t, int32(0), stream.closeCount.Load())
	})
}

func TestAgentRPCHandlerPanicClosesAttemptBeforeRetry(t *testing.T) {
	first := newAgentControlTestStream()
	first.recv <- agentControlRecvResult{message: registrationAck("client-1")}
	first.recv <- agentControlRecvResult{message: &pb.MasterMessage{
		Event: pb.Event_EVENT_STOP_AGENT, AgentId: "client-1", SessionId: "session-1", Kind: pb.MessageKind_MESSAGE_KIND_REQUEST, RequestId: "panic-session",
	}}
	second := newAgentControlTestStream()
	second.recv <- agentControlRecvResult{message: registrationAck("client-1")}
	client := newQueuedAgentControlPBClient(
		queuedAgentControlAttempt{stream: first}, queuedAgentControlAttempt{stream: second},
	)
	appInstance := app.NewApp()
	appInstance.SetMasterCli(&agentControlAppMasterClient{client: client})
	service := NewAgentRPCHandler(
		appInstance, "client-1", "secret",
		func(ctx *app.Context, message *pb.MasterMessage) *pb.AgentMessage {
			panic("handler panic")
		},
	)
	t.Cleanup(service.Stop)
	originalRetryDelay := agentRPCRetryDelay
	agentRPCRetryDelay = 0
	t.Cleanup(func() { agentRPCRetryDelay = originalRetryDelay })

	log := logger.Instance()
	originalExit := log.ExitFunc
	var exitCalls atomic.Int32
	log.ExitFunc = func(int) { exitCalls.Add(1) }
	t.Cleanup(func() { log.ExitFunc = originalExit })

	runReturned := make(chan struct{})
	var worker conc.WaitGroup
	worker.Go(func() {
		service.Run()
		close(runReturned)
	})
	require.Equal(t, 1, receiveAgentControlCall(t, client.called))
	select {
	case attempt := <-client.called:
		require.Equal(t, 2, attempt)
	case <-time.After(agentControlTestTimeout):
		service.Stop()
		receiveAgentControlEvent(t, runReturned, "Run return after swallowed real handler panic")
		worker.Wait()
		t.Fatal("control handler panic did not trigger a replacement attempt")
	}
	require.Equal(t, int32(1), first.closeCount.Load())
	// Connect 被调用时，注册和 Recv 不一定已经开始。
	receiveAgentControlEvent(t, second.recvWaiting, "replacement Recv start")
	service.Stop()
	receiveAgentControlEvent(t, second.recvCanceled, "replacement Recv cancellation")
	receiveAgentControlEvent(t, runReturned, "Run return after Stop")
	worker.Wait()
	require.Equal(t, int32(1), second.closeCount.Load())
	require.Equal(t, int32(0), exitCalls.Load(), "handler panic must not request process exit")
}

func TestRunAgentRPCAttemptSkipsNilMessagesAndNilResponses(t *testing.T) {
	stream := newAgentControlTestStream()
	stream.recv <- agentControlRecvResult{message: registrationAck("client-1")}
	stream.recv <- agentControlRecvResult{message: nil}
	stream.recv <- agentControlRecvResult{message: &pb.MasterMessage{
		Event: pb.Event_EVENT_PING, AgentId: "client-1", SessionId: "session-1", Kind: pb.MessageKind_MESSAGE_KIND_NOTIFICATION,
	}}
	stream.recv <- agentControlRecvResult{err: io.EOF}
	handled := atomic.Int32{}

	err := runAgentRPCAttempt(
		context.Background(), new(atomic.Pointer[agentSession]), app.NewApp(), &agentControlPBClient{stream: stream},
		"client-1", "secret",
		func(*app.Context, *pb.MasterMessage) *pb.AgentMessage {
			handled.Add(1)
			return nil
		},
	)
	require.ErrorIs(t, err, io.EOF)
	require.Equal(t, int32(1), handled.Load())
	require.Len(t, stream.sent, 1)
	require.Equal(t, int32(1), stream.closeCount.Load())
}

func TestStartAgentRPCHandlerStopInterruptsEveryRetryPath(t *testing.T) {
	wantErr := errors.New("attempt failed")
	tests := []struct {
		name    string
		attempt func() (queuedAgentControlAttempt, <-chan struct{})
	}{
		{
			name: "stream creation",
			attempt: func() (queuedAgentControlAttempt, <-chan struct{}) {
				observed := make(chan struct{})
				return queuedAgentControlAttempt{err: wantErr, observed: observed}, observed
			},
		},
		{
			name: "registration Send",
			attempt: func() (queuedAgentControlAttempt, <-chan struct{}) {
				observed := make(chan struct{})
				stream := newAgentControlTestStream()
				stream.sendFunc = func(*pb.AgentMessage) error {
					close(observed)
					return wantErr
				}
				return queuedAgentControlAttempt{stream: stream}, observed
			},
		},
		{
			name: "registration Recv",
			attempt: func() (queuedAgentControlAttempt, <-chan struct{}) {
				observed := make(chan struct{})
				stream := newAgentControlTestStream()
				stream.recv <- agentControlRecvResult{err: wantErr, observed: observed}
				return queuedAgentControlAttempt{stream: stream}, observed
			},
		},
		{
			name: "normal Recv",
			attempt: func() (queuedAgentControlAttempt, <-chan struct{}) {
				observed := make(chan struct{})
				stream := newAgentControlTestStream()
				stream.recv <- agentControlRecvResult{message: registrationAck("client-1")}
				stream.recv <- agentControlRecvResult{err: wantErr, observed: observed}
				return queuedAgentControlAttempt{stream: stream}, observed
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			attempt, observed := test.attempt()
			client := newQueuedAgentControlPBClient(attempt)
			ctx, cancel := context.WithCancel(context.Background())
			result := make(chan struct{})
			var worker conc.WaitGroup
			worker.Go(func() {
				startAgentRPCHandler(
					ctx, new(atomic.Pointer[agentSession]), app.NewApp(), &agentControlAppMasterClient{client: client},
					"client-1", "secret", 3*time.Second, nil,
				)
				close(result)
			})
			receiveAgentControlEvent(t, observed, "attempt failure")
			cancel()
			receiveAgentControlEvent(t, result, "retry cancellation")
			worker.Wait()
			require.Equal(t, int32(1), client.calls.Load())
		})
	}
}

func TestStartAgentRPCHandlerRetriesWithNewStreamAfterFailure(t *testing.T) {
	first := newAgentControlTestStream()
	firstFailed := make(chan struct{})
	first.sendFunc = func(*pb.AgentMessage) error {
		close(firstFailed)
		return errors.New("registration send failed")
	}
	second := newAgentControlTestStream()
	second.recv <- agentControlRecvResult{message: registrationAck("client-1")}
	client := newQueuedAgentControlPBClient(
		queuedAgentControlAttempt{stream: first}, queuedAgentControlAttempt{stream: second},
	)
	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan struct{})
	var worker conc.WaitGroup
	worker.Go(func() {
		startAgentRPCHandler(
			ctx, new(atomic.Pointer[agentSession]), app.NewApp(), &agentControlAppMasterClient{client: client},
			"client-1", "secret", 0, nil,
		)
		close(result)
	})
	receiveAgentControlEvent(t, firstFailed, "first registration failure")
	require.Equal(t, 1, receiveAgentControlCall(t, client.called))
	require.Equal(t, 2, receiveAgentControlCall(t, client.called))
	cancel()
	receiveAgentControlEvent(t, result, "Run return after retry Stop")
	worker.Wait()
	require.Equal(t, int32(1), first.closeCount.Load())
	require.Equal(t, int32(1), second.closeCount.Load())
}

func TestStartAgentRPCHandlerResponseSendErrorClosesBeforeNewAttempt(t *testing.T) {
	first := newAgentControlTestStream()
	first.recv <- agentControlRecvResult{message: registrationAck("client-1")}
	first.recv <- agentControlRecvResult{message: &pb.MasterMessage{
		Event: pb.Event_EVENT_PING, AgentId: "client-1", SessionId: "session-1", Kind: pb.MessageKind_MESSAGE_KIND_REQUEST, RequestId: "send-error",
	}}
	responseFailed := make(chan struct{})
	first.sendFunc = func(message *pb.AgentMessage) error {
		if message.GetEvent() == pb.Event_EVENT_REGISTER_AGENT {
			return nil
		}
		close(responseFailed)
		return errors.New("response send failed")
	}
	second := newAgentControlTestStream()
	second.recv <- agentControlRecvResult{message: registrationAck("client-1")}
	client := newQueuedAgentControlPBClient(
		queuedAgentControlAttempt{stream: first}, queuedAgentControlAttempt{stream: second},
	)
	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan struct{})
	var worker conc.WaitGroup
	worker.Go(func() {
		startAgentRPCHandler(
			ctx, new(atomic.Pointer[agentSession]), app.NewApp(), &agentControlAppMasterClient{client: client},
			"client-1", "secret", 0,
			func(*app.Context, *pb.MasterMessage) *pb.AgentMessage {
				return &pb.AgentMessage{Event: pb.Event_EVENT_PING}
			},
		)
		close(result)
	})
	require.Equal(t, 1, receiveAgentControlCall(t, client.called))
	receiveAgentControlEvent(t, responseFailed, "first response Send failure")
	receiveAgentControlEvent(t, first.recvCanceled, "first Recv cancellation")
	require.Equal(t, 2, receiveAgentControlCall(t, client.called))
	require.Equal(t, int32(1), first.closeCount.Load(), "new attempt started before old CloseSend")
	cancel()
	receiveAgentControlEvent(t, result, "Run return after retry")
	worker.Wait()
	require.Equal(t, int32(1), second.closeCount.Load())
}

func TestAgentControlStreamCanceledWhileWaitingDoesNotCallUnderlyingSend(t *testing.T) {
	stream := newAgentControlTestStream()
	firstStarted := make(chan struct{})
	firstRelease := make(chan struct{})
	stream.sendFunc = func(*pb.AgentMessage) error {
		select {
		case <-firstStarted:
		default:
			close(firstStarted)
			<-firstRelease
		}
		return nil
	}
	sender := newAgentControlStream(stream)
	firstResult := make(chan error, 1)
	var workers conc.WaitGroup
	workers.Go(func() { firstResult <- sender.Send(context.Background(), &pb.AgentMessage{}) })
	receiveAgentControlEvent(t, firstStarted, "first client Send")

	waitCtx, cancel := context.WithCancel(context.Background())
	waitResult := make(chan error, 1)
	waitStarted := make(chan struct{})
	workers.Go(func() {
		close(waitStarted)
		waitResult <- sender.Send(waitCtx, &pb.AgentMessage{})
	})
	receiveAgentControlEvent(t, waitStarted, "waiting client Send")
	cancel()
	require.ErrorIs(t, receiveAgentControlError(t, waitResult), context.Canceled)
	require.Equal(t, int32(1), stream.currentSend.Load())
	require.Len(t, stream.sent, 1)

	close(firstRelease)
	require.NoError(t, receiveAgentControlError(t, firstResult))
	workers.Wait()
	require.Equal(t, int32(1), stream.maxConcurrentSend.Load())
}

func TestAgentControlStreamReleasesPermitAfterUnderlyingSendError(t *testing.T) {
	stream := newAgentControlTestStream()
	wantErr := errors.New("send failed")
	var calls atomic.Int32
	stream.sendFunc = func(*pb.AgentMessage) error {
		if calls.Add(1) == 1 {
			return wantErr
		}
		return nil
	}
	sender := newAgentControlStream(stream)
	require.ErrorIs(t, sender.Send(context.Background(), &pb.AgentMessage{}), wantErr)
	require.NoError(t, sender.Send(context.Background(), nil))
	require.Equal(t, int32(2), calls.Load())
	require.Equal(t, int32(1), stream.maxConcurrentSend.Load())
}

func TestRunAgentRPCAttemptSendErrorCancelsBlockingRecv(t *testing.T) {
	stream := newAgentControlTestStream()
	stream.recv <- agentControlRecvResult{message: registrationAck("client-1")}
	stream.recv <- agentControlRecvResult{message: &pb.MasterMessage{
		Event: pb.Event_EVENT_PING, AgentId: "client-1", SessionId: "session-1", Kind: pb.MessageKind_MESSAGE_KIND_REQUEST, RequestId: "session-1",
	}}
	wantErr := errors.New("response send failed")
	stream.sendFunc = func(message *pb.AgentMessage) error {
		if message.GetEvent() == pb.Event_EVENT_REGISTER_AGENT {
			return nil
		}
		return wantErr
	}

	err := runAgentRPCAttempt(
		context.Background(), new(atomic.Pointer[agentSession]), app.NewApp(), &agentControlPBClient{stream: stream},
		"client-1", "secret",
		func(*app.Context, *pb.MasterMessage) *pb.AgentMessage {
			return &pb.AgentMessage{Event: pb.Event_EVENT_PING}
		},
	)
	require.ErrorIs(t, err, wantErr)
	receiveAgentControlEvent(t, stream.recvCanceled, "Recv context cancellation")
	require.Equal(t, int32(1), stream.closeCount.Load())
}

func TestRunAgentRPCAttemptRejectsNilStreamWithoutPanicking(t *testing.T) {
	client := newQueuedAgentControlPBClient(queuedAgentControlAttempt{})
	require.Error(t, runAgentRPCAttempt(
		context.Background(), new(atomic.Pointer[agentSession]), app.NewApp(), client,
		"client-1", "secret", nil,
	))
}

func TestRunAgentRPCAttemptTreatsNilParentAsBackground(t *testing.T) {
	stream := newAgentControlTestStream()
	stream.recv <- agentControlRecvResult{message: registrationAck("client-1")}
	stream.recv <- agentControlRecvResult{err: io.EOF}
	require.ErrorIs(t, runAgentRPCAttempt(
		nil, new(atomic.Pointer[agentSession]), app.NewApp(), &agentControlPBClient{stream: stream},
		"client-1", "secret", nil,
	), io.EOF)
	require.Equal(t, int32(1), stream.closeCount.Load())
}

func newAgentControlTestStream() *agentControlTestStream {
	return &agentControlTestStream{
		ctx: context.Background(), recv: make(chan agentControlRecvResult, 16),
		sent: make(chan *pb.AgentMessage, 16), recvCanceled: make(chan struct{}),
		closeCalled: make(chan struct{}), recvWaiting: make(chan struct{}, 1),
	}
}

func newQueuedAgentControlPBClient(attempts ...queuedAgentControlAttempt) *queuedAgentControlPBClient {
	client := &queuedAgentControlPBClient{
		attempts: make(chan queuedAgentControlAttempt, len(attempts)),
		called:   make(chan int, len(attempts)+1),
	}
	for _, attempt := range attempts {
		client.attempts <- attempt
	}
	return client
}

func registrationAck(clientID string) *pb.MasterMessage {
	data, _ := proto.Marshal(&pb.AgentRegistered{ProtocolVersion: 1})
	return &pb.MasterMessage{Event: pb.Event_EVENT_REGISTER_AGENT, Kind: pb.MessageKind_MESSAGE_KIND_RESPONSE,
		AgentId: clientID, SessionId: "session-1", Data: data}
}

func (s *agentControlTestStream) prepareRegistrationAck(message *pb.MasterMessage) *pb.MasterMessage {
	if message == nil || s.rawMessages {
		return message
	}
	if message.GetEvent() == pb.Event_EVENT_REGISTER_AGENT {
		message.RequestId = s.registrationID
	}
	return message
}

func updateAtomicMax(max *atomic.Int32, current int32) {
	for {
		previous := max.Load()
		if current <= previous || max.CompareAndSwap(previous, current) {
			return
		}
	}
}

func receiveAgentControlEvent(t *testing.T, event <-chan struct{}, name string) {
	t.Helper()
	select {
	case <-event:
	case <-time.After(agentControlTestTimeout):
		t.Fatalf("timed out waiting for %s", name)
	}
}

func receiveAgentControlError(t *testing.T, result <-chan error) error {
	t.Helper()
	select {
	case err := <-result:
		return err
	case <-time.After(agentControlTestTimeout):
		t.Fatal("timed out waiting for agent control result")
		return io.ErrUnexpectedEOF
	}
}

func receiveAgentControlMessage(t *testing.T, messages <-chan *pb.AgentMessage) *pb.AgentMessage {
	t.Helper()
	select {
	case message := <-messages:
		return message
	case <-time.After(agentControlTestTimeout):
		t.Fatal("timed out waiting for client message")
		return nil
	}
}

func receiveAgentControlCall(t *testing.T, calls <-chan int) int {
	t.Helper()
	select {
	case call := <-calls:
		return call
	case <-time.After(agentControlTestTimeout):
		t.Fatal("timed out waiting for ServerSend call")
		return 0
	}
}

func TestAgentRegistrationRejectsInvalidAcknowledgements(t *testing.T) {
	for _, name := range []string{"nil", "identity", "session", "request", "kind", "event", "version", "payload"} {
		t.Run(name, func(t *testing.T) {
			stream := newAgentControlTestStream()
			control := newAgentControlStream(stream)
			ack := registrationAck("agent-1")
			ack.RequestId = control.registrationID
			switch name {
			case "nil":
				ack = nil
			case "identity":
				ack.AgentId = "other"
			case "session":
				ack.SessionId = ""
			case "request":
				ack.RequestId = "other"
			case "kind":
				ack.Kind = pb.MessageKind_MESSAGE_KIND_REQUEST
			case "event":
				ack.Event = pb.Event_EVENT_PONG
			case "version":
				ack.Data, _ = proto.Marshal(&pb.AgentRegistered{ProtocolVersion: 2})
			case "payload":
				ack.Data = []byte{0xff}
			}
			stream.rawMessages = true
			stream.recv <- agentControlRecvResult{message: ack}
			require.Error(t, receiveAgentRegistrationAck(control, "agent-1"))
		})
	}
}

func TestAgentRejectsInvalidSessionMessages(t *testing.T) {
	for name, message := range map[string]*pb.MasterMessage{
		"identity":             {AgentId: "other", SessionId: "session-1"},
		"session":              {AgentId: "agent-1", SessionId: "other"},
		"kind":                 {AgentId: "agent-1", SessionId: "session-1"},
		"request without id":   {AgentId: "agent-1", SessionId: "session-1", Kind: pb.MessageKind_MESSAGE_KIND_REQUEST},
		"response without id":  {AgentId: "agent-1", SessionId: "session-1", Kind: pb.MessageKind_MESSAGE_KIND_RESPONSE},
		"notification with id": {AgentId: "agent-1", SessionId: "session-1", Kind: pb.MessageKind_MESSAGE_KIND_NOTIFICATION, RequestId: "invalid"},
	} {
		t.Run(name, func(t *testing.T) {
			stream := newAgentControlTestStream()
			stream.rawMessages = true
			stream.sendFunc = func(registration *pb.AgentMessage) error {
				ack := registrationAck("agent-1")
				ack.RequestId = registration.GetRequestId()
				stream.recv <- agentControlRecvResult{message: ack}
				stream.recv <- agentControlRecvResult{message: message}
				return nil
			}
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			require.Error(t, runAgentRPCAttempt(ctx, new(atomic.Pointer[agentSession]), app.NewApp(), &agentControlPBClient{stream: stream}, "agent-1", "secret", nil))
			require.NoError(t, ctx.Err())
		})
	}
}

func TestAgentHeartbeatAndRegistrationTimeout(t *testing.T) {
	oldInterval, oldTimeout := agentHeartbeatInterval, agentControlTimeout
	agentHeartbeatInterval, agentControlTimeout = 5*time.Millisecond, 30*time.Millisecond
	defer func() { agentHeartbeatInterval, agentControlTimeout = oldInterval, oldTimeout }()
	for _, name := range []string{"success", "missing pong", "missing ack", "wrong pong id"} {
		t.Run(name, func(t *testing.T) {
			stream := newAgentControlTestStream()
			stream.rawMessages = true
			pings := 0
			stream.sendFunc = func(message *pb.AgentMessage) error {
				if message.GetEvent() == pb.Event_EVENT_REGISTER_AGENT {
					if name != "missing ack" {
						ack := registrationAck("agent-1")
						ack.RequestId = message.GetRequestId()
						stream.recv <- agentControlRecvResult{message: ack}
					}
					return nil
				}
				pings++
				if name == "success" || name == "wrong pong id" {
					id := message.GetRequestId()
					if name == "wrong pong id" {
						id = "unrelated"
					}
					stream.recv <- agentControlRecvResult{message: &pb.MasterMessage{AgentId: "agent-1", SessionId: "session-1", RequestId: id, Kind: pb.MessageKind_MESSAGE_KIND_RESPONSE, Event: pb.Event_EVENT_PONG}}
					if pings == 3 {
						stream.recv <- agentControlRecvResult{err: io.EOF}
					}
				}
				return nil
			}
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			err := runAgentRPCAttempt(ctx, new(atomic.Pointer[agentSession]), app.NewApp(), &agentControlPBClient{stream: stream}, "agent-1", "secret", nil)
			if name == "success" {
				require.ErrorIs(t, err, io.EOF)
				require.Equal(t, 3, pings)
			} else {
				require.ErrorIs(t, err, context.Canceled)
			}
			require.NoError(t, ctx.Err())
			require.Equal(t, int32(1), stream.closeCount.Load())
			registration := receiveAgentControlMessage(t, stream.sent)
			require.Equal(t, "secret", registration.GetSecret())
			for len(stream.sent) > 0 {
				require.Empty(t, receiveAgentControlMessage(t, stream.sent).GetSecret())
			}
		})
	}
}

func TestAgentRPCHandlerKeepsFixedRetryDelay(t *testing.T) {
	require.Equal(t, 3*time.Second, agentRPCRetryDelay)
	ctx, cancel := context.WithCancel(context.Background())
	var worker conc.WaitGroup
	done := make(chan struct{})
	worker.Go(func() { require.False(t, waitAgentRPCRetry(ctx, agentRPCRetryDelay)); close(done) })
	cancel()
	receiveAgentControlEvent(t, done, "retry cancellation")
	worker.Wait()
}

type registrationSyncController struct{ calls, reports int }

func (c *registrationSyncController) Run(context.Context) {}
func (c *registrationSyncController) RequestReport()      { c.reports++ }

func (c *registrationSyncController) RequestSync() { c.calls++ }

func TestRegistrationTriggersSyncOnEachSuccessfulConnection(t *testing.T) {
	instance := app.NewApp()
	controller := &registrationSyncController{}
	instance.SetAgentController(controller)
	for n := 1; n <= 2; n++ {
		stream := newAgentControlTestStream()
		stream.recv <- agentControlRecvResult{message: registrationAck("agent")}
		stream.recv <- agentControlRecvResult{err: io.EOF}
		require.ErrorIs(t, runAgentRPCAttempt(context.Background(), new(atomic.Pointer[agentSession]), instance, &agentControlPBClient{stream: stream}, "agent", "secret", nil), io.EOF)
		require.Equal(t, n, controller.calls)
		require.Equal(t, n, controller.reports)
	}
	stream := newAgentControlTestStream()
	stream.recv <- agentControlRecvResult{message: registrationAck("foreign")}
	require.Error(t, runAgentRPCAttempt(context.Background(), new(atomic.Pointer[agentSession]), instance, &agentControlPBClient{stream: stream}, "agent", "secret", nil))
	require.Equal(t, 2, controller.calls)
	require.Equal(t, 2, controller.reports)
}

func TestAgentLogHistoryStartsOnlyAfterAcceptedRegistration(t *testing.T) {
	for _, accepted := range []bool{false, true} {
		t.Run(map[bool]string{false: "duplicate rejected", true: "registration accepted"}[accepted], func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "logs")
			history, err := logger.OpenLogHistory(dir, 64<<20)
			require.NoError(t, err)
			_, err = history.Append(logger.LogRecord{Raw: "existing history"})
			require.NoError(t, err)
			require.NoError(t, history.Close())
			log := logrus.New()
			log.SetOutput(io.Discard)
			manager := bizcommon.NewHookMgrWithHistory(log, dir, 64<<20)
			defer manager.Close()
			instance := app.NewApp()
			instance.SetStreamLogHookMgr(manager)
			stream := newAgentControlTestStream()
			if accepted {
				stream.recv <- agentControlRecvResult{message: registrationAck("agent")}
				stream.recv <- agentControlRecvResult{err: io.EOF}
			} else {
				stream.recv <- agentControlRecvResult{err: status.Error(codes.AlreadyExists, "agent already connected")}
			}
			err = runAgentRPCAttempt(context.Background(), new(atomic.Pointer[agentSession]), instance, &agentControlPBClient{stream: stream}, "agent", "secret", nil)
			if accepted {
				require.ErrorIs(t, err, io.EOF)
			} else {
				require.Equal(t, codes.AlreadyExists, status.Code(err))
			}
			log.Info("after registration attempt")
			manager.Close()
			history, err = logger.OpenLogHistory(dir, 64<<20)
			require.NoError(t, err)
			defer history.Close()
			page, err := history.Read(context.Background(), logger.LogQuery{})
			require.NoError(t, err)
			require.Equal(t, "existing history", page.Entries[0].Raw)
			if accepted {
				require.Len(t, page.Entries, 2)
				require.Contains(t, page.Entries[1].Raw, "after registration attempt")
			} else {
				require.Len(t, page.Entries, 1)
			}
		})
	}
}

func TestAgentControlDisconnectCancelsHandler(t *testing.T) {
	stream := newAgentControlTestStream()
	stream.recv <- agentControlRecvResult{message: registrationAck("agent")}
	stream.recv <- agentControlRecvResult{message: &pb.MasterMessage{AgentId: "agent", SessionId: "session-1", RequestId: "pty", Kind: pb.MessageKind_MESSAGE_KIND_REQUEST, Event: pb.Event_EVENT_START_PTY_CONNECT}}
	started, exited := make(chan struct{}), make(chan struct{})
	result := make(chan error, 1)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		result <- runAgentRPCAttempt(ctx, new(atomic.Pointer[agentSession]), app.NewApp(), &agentControlPBClient{stream: stream}, "agent", "secret", func(ctx *app.Context, _ *pb.MasterMessage) *pb.AgentMessage {
			close(started)
			<-ctx.Done()
			close(exited)
			return nil
		})
	}()
	receiveAgentControlEvent(t, started, "handler start")
	stream.recv <- agentControlRecvResult{err: io.EOF}
	receiveAgentControlEvent(t, exited, "handler cancellation")
	require.Error(t, receiveAgentControlError(t, result))
}

func TestRegistrationContinuesWhenHistoryCannotOpen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "not-a-directory")
	require.NoError(t, os.WriteFile(path, nil, 0600))
	instance := app.NewApp()
	controller := &registrationSyncController{}
	instance.SetAgentController(controller)
	hook := bizcommon.NewHookMgrWithHistory(logrus.New(), path, 64<<20)
	t.Cleanup(hook.Close)
	instance.SetStreamLogHookMgr(hook)
	stream := newAgentControlTestStream()
	stream.recv <- agentControlRecvResult{message: registrationAck("agent")}
	stream.recv <- agentControlRecvResult{err: io.EOF}
	err := runAgentRPCAttempt(context.Background(), new(atomic.Pointer[agentSession]), instance,
		&agentControlPBClient{stream: stream}, "agent", "secret", nil)
	require.ErrorIs(t, err, io.EOF)
	require.Equal(t, 1, controller.calls)
}
