package common

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/VaalaCat/frp-panel/pb"
	"github.com/sourcegraph/conc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
	"google.golang.org/protobuf/proto"
)

const tunnelClientTestTimeout = time.Second

type tunnelRecvResult struct {
	message *pb.TunnelMessage
	err     error
}

type fakeTunnelClientStream struct {
	ctx             context.Context
	recv            chan tunnelRecvResult
	sent            chan *pb.TunnelMessage
	sendErr         error
	sendErrAt       int32
	sendCalls       atomic.Int32
	terminalSends   atomic.Int32
	recvCalls       atomic.Int32
	activeRecvs     atomic.Int32
	maxRecvs        atomic.Int32
	closeSendCalls  atomic.Int32
	closeSendCalled chan struct{}
	recvReturned    chan struct{}
}

func newFakeTunnelClientStream(ctx context.Context) *fakeTunnelClientStream {
	return &fakeTunnelClientStream{
		ctx:             ctx,
		recv:            make(chan tunnelRecvResult, 8),
		sent:            make(chan *pb.TunnelMessage, 8),
		closeSendCalled: make(chan struct{}),
	}
}

func (s *fakeTunnelClientStream) Send(message *pb.TunnelMessage) error {
	call := s.sendCalls.Add(1)
	if message.GetClose() {
		s.terminalSends.Add(1)
	}
	select {
	case s.sent <- proto.Clone(message).(*pb.TunnelMessage):
	case <-s.ctx.Done():
		return s.ctx.Err()
	}
	if s.sendErr != nil && (s.sendErrAt == 0 || s.sendErrAt == call) {
		return s.sendErr
	}
	return nil
}

func (s *fakeTunnelClientStream) Context() context.Context {
	return s.ctx
}

func (s *fakeTunnelClientStream) Recv() (*pb.TunnelMessage, error) {
	active := s.activeRecvs.Add(1)
	defer func() {
		s.activeRecvs.Add(-1)
		if s.recvReturned != nil {
			s.recvReturned <- struct{}{}
		}
	}()
	for maximum := s.maxRecvs.Load(); active > maximum; maximum = s.maxRecvs.Load() {
		if s.maxRecvs.CompareAndSwap(maximum, active) {
			break
		}
	}
	select {
	case result := <-s.recv:
		s.recvCalls.Add(1)
		return result.message, result.err
	case <-s.ctx.Done():
		return nil, s.ctx.Err()
	}
}

func (s *fakeTunnelClientStream) CloseSend() error {
	if s.closeSendCalls.Add(1) == 1 {
		close(s.closeSendCalled)
	}
	return nil
}

func (s *fakeTunnelClientStream) queue(message *pb.TunnelMessage, err error) {
	s.recv <- tunnelRecvResult{message: message, err: err}
}

func TestHandleTunnelRealTransportKeepsStreamAliveUntilRemoteCompletion(t *testing.T) {
	tests := []struct {
		name    string
		payload []byte
	}{
		{name: "25 byte response", payload: bytes.Repeat([]byte{0x25}, 25)},
		{name: "43 byte response", payload: bytes.Repeat([]byte{0x43}, 43)},
		{name: "buffer boundary response", payload: bytes.Repeat([]byte{0x7f}, 2*tunnelBufferSize+1)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			target := newTerminalReadTunnelConn(tt.payload, io.EOF)
			fixture := newRealTunnelLifecycleFixture(t, target, nil)
			fixture.start(handleTunnel)

			result := receiveTunnelTransportResult(t, fixture.server.result)
			if result.err != nil {
				t.Fatalf("server receive tunnel frames: %v", result.err)
			}
			if !bytes.Equal(result.payload, tt.payload) {
				t.Fatalf("server payload length = %d, want exact %d-byte payload", len(result.payload), len(tt.payload))
			}
			if !result.terminalClose || len(result.closeData) != 0 {
				t.Fatalf("server terminal = close:%t data:%q, want clean Close", result.terminalClose, result.closeData)
			}
			assertRealTunnelWaitingForRemote(t, fixture, target)

			fixture.releaseRemote()
			waitTunnelDone(t, fixture.tunnelDone)
			assertRealTunnelFinishedOnce(t, fixture, target)
		})
	}
}

func TestHandleTunnelBoundsRemoteCompletionWait(t *testing.T) {
	timerStarted := make(chan struct{})
	timerFired := make(chan time.Time, 1)
	var timerStopCalls atomic.Int32
	target := newTerminalReadTunnelConn([]byte("response before remote blackhole"), io.EOF)
	fixture := newRealTunnelLifecycleFixture(t, target, nil)
	fixture.start(func(
		ctx context.Context,
		cancel context.CancelFunc,
		stream tunnelClientStream,
		results <-chan tunnelReceiveResult,
		target net.Conn,
		sessionID string,
	) {
		handleTunnelWithRemoteCompletionTimerFactory(
			ctx,
			cancel,
			stream,
			results,
			target,
			sessionID,
			func() (<-chan time.Time, func()) {
				close(timerStarted)
				return timerFired, func() { timerStopCalls.Add(1) }
			},
		)
	})

	result := receiveTunnelTransportResult(t, fixture.server.result)
	if result.err != nil || !result.terminalClose || len(result.closeData) != 0 {
		t.Fatalf("server terminal = %+v, want clean Close held behind remote gate", result)
	}
	waitTunnelDone(t, timerStarted)
	if err := fixture.streamContext.Err(); err != nil {
		t.Fatalf("stream context canceled before drain timer fired: %v", err)
	}
	if calls := fixture.stream.closeSendCalls.Load(); calls != 0 {
		t.Fatalf("CloseSend() calls before drain timer fired = %d, want 0", calls)
	}
	if calls := target.closeCalls.Load(); calls != 0 {
		t.Fatalf("target Close() calls before drain timer fired = %d, want 0", calls)
	}
	select {
	case <-fixture.tunnelDone:
		t.Fatal("tunnel stopped before remote completion drain timer fired")
	default:
	}

	timerFired <- time.Now()
	waitTunnelDone(t, fixture.tunnelDone)
	assertContextCanceled(t, fixture.streamContext)
	if calls := fixture.stream.closeSendCalls.Load(); calls != 1 {
		t.Fatalf("CloseSend() calls after drain timeout = %d, want 1", calls)
	}
	if calls := target.closeCalls.Load(); calls != 1 {
		t.Fatalf("target Close() calls after drain timeout = %d, want 1", calls)
	}
	if calls := timerStopCalls.Load(); calls != 1 {
		t.Fatalf("drain timer stop calls = %d, want 1", calls)
	}
}

func TestHandleTunnelRealTransportWaitsAfterTargetReadError(t *testing.T) {
	payload := []byte("partial target response")
	targetErr := errors.New("target read failed")
	target := newTerminalReadTunnelConn(payload, targetErr)
	fixture := newRealTunnelLifecycleFixture(t, target, nil)
	fixture.start(handleTunnel)

	result := receiveTunnelTransportResult(t, fixture.server.result)
	if result.err != nil {
		t.Fatalf("server receive target error frames: %v", result.err)
	}
	if !bytes.Equal(result.payload, payload) {
		t.Fatalf("server payload = %q, want %q", result.payload, payload)
	}
	if got, want := string(result.closeData), targetErr.Error(); !result.terminalClose || got != want {
		t.Fatalf("server terminal = close:%t data:%q, want Close+Data %q", result.terminalClose, got, want)
	}
	assertRealTunnelWaitingForRemote(t, fixture, target)

	fixture.releaseRemote()
	waitTunnelDone(t, fixture.tunnelDone)
	assertRealTunnelFinishedOnce(t, fixture, target)
}

func TestHandleTunnelRealTransportFinishesOnRemoteStatusError(t *testing.T) {
	target := newTerminalReadTunnelConn([]byte("response before remote error"), io.EOF)
	remoteErr := status.Error(codes.Unavailable, "remote tunnel completion failed")
	fixture := newRealTunnelLifecycleFixture(t, target, remoteErr)
	fixture.start(handleTunnel)

	result := receiveTunnelTransportResult(t, fixture.server.result)
	if result.err != nil || !result.terminalClose {
		t.Fatalf("server terminal = %+v, want terminal before remote status error", result)
	}
	assertRealTunnelWaitingForRemote(t, fixture, target)

	fixture.releaseRemote()
	recvErr := receiveRealTunnelError(t, fixture.stream.recvErrors, "remote status error")
	if got, want := status.Code(recvErr), codes.Unavailable; got != want {
		t.Fatalf("stream Recv status = %v, want %v: %v", got, want, recvErr)
	}
	waitTunnelDone(t, fixture.tunnelDone)
	assertRealTunnelFinishedOnce(t, fixture, target)
}

func TestHandleTunnelRealTransportFinishesOnTeardownDuringTerminalSend(t *testing.T) {
	target := newTerminalReadTunnelConn(nil, io.EOF)
	fixture := newRealTunnelLifecycleFixture(t, target, nil)
	terminalSendStarted := make(chan struct{})
	allowTerminalSend := make(chan struct{})
	var terminalSendOnce sync.Once
	fixture.stream.beforeSend = func(message *pb.TunnelMessage) {
		if !message.GetClose() {
			return
		}
		terminalSendOnce.Do(func() { close(terminalSendStarted) })
		<-allowTerminalSend
	}
	fixture.start(handleTunnel)
	var allowSendOnce sync.Once
	t.Cleanup(func() { allowSendOnce.Do(func() { close(allowTerminalSend) }) })

	waitTunnelDone(t, fixture.server.started)
	waitTunnelDone(t, terminalSendStarted)
	fixture.stopTransport()
	allowSendOnce.Do(func() { close(allowTerminalSend) })

	_ = receiveRealTunnelError(t, fixture.stream.sendResults, "terminal Send result after transport teardown")
	recvErr := receiveRealTunnelError(t, fixture.stream.recvErrors, "transport teardown Recv error")
	if recvErr == nil {
		t.Fatal("stream Recv error = nil after transport teardown")
	}
	waitTunnelDone(t, fixture.tunnelDone)
	assertRealTunnelFinishedOnce(t, fixture, target)
}

func TestHandleTunnelFinishesWhenTerminalCloseSendFails(t *testing.T) {
	streamContext, cancel := context.WithCancel(context.Background())
	stream := newFakeTunnelClientStream(streamContext)
	stream.sendErr = errors.New("terminal send failed")
	target := newTerminalReadTunnelConn(nil, io.EOF)
	tunnelDone := make(chan struct{})
	var waitGroup conc.WaitGroup
	waitGroup.Go(func() {
		handleTunnel(streamContext, cancel, stream, receiveTunnelResults(stream), target, "terminal-send-error")
		close(tunnelDone)
	})
	t.Cleanup(func() {
		cancel()
		waitGroup.Wait()
	})

	terminal := receiveTunnelMessage(t, stream.sent)
	if !terminal.GetClose() || len(terminal.GetData()) != 0 {
		t.Fatalf("attempted terminal = %v, want clean Close", terminal)
	}
	waitTunnelDone(t, tunnelDone)
	assertContextCanceled(t, streamContext)
	if calls := target.closeCalls.Load(); calls != 1 {
		t.Fatalf("target Close() calls after terminal Send failure = %d, want 1", calls)
	}
	assertCloseSendOnce(t, stream)
}

func TestHandleTunnelParentCancellationFinishes(t *testing.T) {
	target := newTerminalReadTunnelConn([]byte("response before parent cancellation"), io.EOF)
	fixture := newRealTunnelLifecycleFixture(t, target, nil)
	fixture.start(handleTunnel)

	result := receiveTunnelTransportResult(t, fixture.server.result)
	if result.err != nil || !result.terminalClose {
		t.Fatalf("server terminal = %+v, want terminal before parent cancellation", result)
	}
	assertRealTunnelWaitingForRemote(t, fixture, target)

	fixture.cancelParent()
	waitTunnelDone(t, fixture.tunnelDone)
	assertRealTunnelFinishedOnce(t, fixture, target)
}

func TestHandleTunnelCopiesTargetBytesAndReportsEOF(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	stream := newFakeTunnelClientStream(ctx)
	target, peer := net.Pipe()
	done := make(chan struct{})
	t.Cleanup(func() {
		cancel()
		_ = peer.Close()
		waitTunnelDone(t, done)
	})

	go func() {
		handleTunnel(ctx, cancel, stream, receiveTunnelResults(stream), target, "session-target")
		close(done)
	}()

	want := []byte{0x00, 0x01, 0xfe, 0xff, 'x'}
	writeDone := make(chan error, 1)
	go func() {
		_, err := peer.Write(want)
		writeDone <- err
	}()
	message := receiveTunnelMessage(t, stream.sent)
	if !proto.Equal(message, &pb.TunnelMessage{SessionId: "session-target", Data: want}) {
		t.Fatalf("target payload = %v, want %v", message, want)
	}
	if err := <-writeDone; err != nil {
		t.Fatalf("write target peer: %v", err)
	}

	if err := peer.Close(); err != nil {
		t.Fatalf("close target peer: %v", err)
	}
	closeMessage := receiveTunnelMessage(t, stream.sent)
	if !closeMessage.GetClose() || closeMessage.GetSessionId() != "session-target" || len(closeMessage.GetData()) != 0 {
		t.Fatalf("target EOF message = %v, want clean close", closeMessage)
	}
	stream.queue(nil, io.EOF)
	waitTunnelDone(t, done)
	assertCloseSendOnce(t, stream)
}

func TestHandleTunnelCopiesStreamBytesAndStopsOnTerminalClose(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	stream := newFakeTunnelClientStream(ctx)
	target, peer := net.Pipe()
	done := make(chan struct{})
	t.Cleanup(func() {
		cancel()
		_ = peer.Close()
		waitTunnelDone(t, done)
	})

	go func() {
		handleTunnel(ctx, cancel, stream, receiveTunnelResults(stream), target, "session-stream")
		close(done)
	}()

	want := []byte{0x00, 0x80, 0xff, 'y'}
	stream.queue(&pb.TunnelMessage{SessionId: "session-stream", Data: want}, nil)
	got := make([]byte, len(want))
	if _, err := io.ReadFull(peer, got); err != nil {
		t.Fatalf("read target peer: %v", err)
	}
	if string(got) != string(want) {
		t.Fatalf("stream payload = %v, want %v", got, want)
	}

	stream.queue(&pb.TunnelMessage{
		SessionId: "session-stream",
		Close:     true,
		Data:      []byte("terminal tunnel error"),
	}, nil)
	waitTunnelDone(t, done)
	assertCloseSendOnce(t, stream)
	if _, err := peer.Write([]byte("after close")); err == nil {
		t.Fatal("target remained writable after stream close")
	}
}

func TestHandleTunnelHalfClosesTCPWriteAndPreservesResponse(t *testing.T) {
	listener, err := net.ListenTCP("tcp", &net.TCPAddr{IP: net.ParseIP("127.0.0.1")})
	if err != nil {
		t.Fatalf("listen target TCP: %v", err)
	}
	t.Cleanup(func() { _ = listener.Close() })

	allowResponse := make(chan struct{})
	targetRequest := make(chan []byte, 1)
	targetResult := make(chan error, 1)
	var waitGroup conc.WaitGroup
	waitGroup.Go(func() {
		conn, acceptErr := listener.AcceptTCP()
		if acceptErr != nil {
			targetResult <- acceptErr
			return
		}
		defer conn.Close()
		request, readErr := io.ReadAll(conn)
		if readErr != nil {
			targetResult <- readErr
			return
		}
		targetRequest <- request
		<-allowResponse
		_, writeErr := conn.Write([]byte("response-after-eof"))
		targetResult <- writeErr
	})

	rawTarget, err := net.DialTCP("tcp", nil, listener.Addr().(*net.TCPAddr))
	if err != nil {
		t.Fatalf("dial target TCP: %v", err)
	}
	target := &trackingTunnelTCPConn{TCPConn: rawTarget}
	ctx, cancel := context.WithCancel(context.Background())
	stream := newFakeTunnelClientStream(ctx)
	done := make(chan struct{})
	waitGroup.Go(func() {
		handleTunnel(ctx, cancel, stream, receiveTunnelResults(stream), target, "session-half-close")
		close(done)
	})
	t.Cleanup(func() {
		cancel()
		_ = target.Close()
		select {
		case <-allowResponse:
		default:
			close(allowResponse)
		}
		waitGroup.Wait()
	})

	stream.queue(&pb.TunnelMessage{SessionId: "session-half-close", Data: []byte("request-before-eof")}, nil)
	stream.queue(&pb.TunnelMessage{SessionId: "session-half-close", Close: true}, nil)

	select {
	case request := <-targetRequest:
		if got, want := string(request), "request-before-eof"; got != want {
			t.Fatalf("target request = %q, want %q", got, want)
		}
	case <-time.After(tunnelClientTestTimeout):
		t.Fatal("target did not observe EOF after tunnel half-close")
	}
	stream.queue(&pb.TunnelMessage{SessionId: "session-half-close", Close: true}, nil)
	waitForCondition(t, func() bool { return stream.recvCalls.Load() >= 3 }, "duplicate half-close consumption")
	if calls := target.closeWriteCalls.Load(); calls != 1 {
		t.Fatalf("target CloseWrite() calls = %d, want 1", calls)
	}
	if calls := target.closeCalls.Load(); calls != 0 {
		t.Fatalf("target Close() calls before response = %d, want 0", calls)
	}

	close(allowResponse)
	response := receiveTunnelMessage(t, stream.sent)
	if got, want := string(response.GetData()), "response-after-eof"; got != want || response.GetClose() {
		t.Fatalf("target response = %v, want data %q", response, want)
	}
	terminal := receiveTunnelMessage(t, stream.sent)
	if !terminal.GetClose() || len(terminal.GetData()) != 0 {
		t.Fatalf("target terminal = %v, want clean close", terminal)
	}
	stream.queue(nil, io.EOF)
	waitTunnelDone(t, done)
	if err := <-targetResult; err != nil {
		t.Fatalf("target server error: %v", err)
	}
	assertCloseSendOnce(t, stream)
}

func TestHandleTunnelReportsWriteHalfCloseErrors(t *testing.T) {
	unsupportedTarget, unsupportedPeer := net.Pipe()
	closeWriteTarget := newErrorTunnelConn(nil, nil)
	closeWriteTarget.closeWriteErr = errors.New("target close-write failed")
	tests := []struct {
		name       string
		target     net.Conn
		peer       net.Conn
		want       string
		closeWrite *atomic.Int32
	}{
		{
			name:   "unsupported target",
			target: unsupportedTarget,
			peer:   unsupportedPeer,
			want:   "does not support CloseWrite",
		},
		{
			name:       "CloseWrite error",
			target:     closeWriteTarget,
			want:       "target close-write failed",
			closeWrite: &closeWriteTarget.closeWriteCalls,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			stream := newFakeTunnelClientStream(ctx)
			done := make(chan struct{})
			var waitGroup conc.WaitGroup
			waitGroup.Go(func() {
				handleTunnel(ctx, cancel, stream, receiveTunnelResults(stream), tt.target, "session-close-write-error")
				close(done)
			})
			t.Cleanup(func() {
				cancel()
				_ = tt.target.Close()
				if tt.peer != nil {
					_ = tt.peer.Close()
				}
				waitGroup.Wait()
			})

			stream.queue(&pb.TunnelMessage{SessionId: "session-close-write-error", Close: true}, nil)
			terminal := receiveTunnelMessage(t, stream.sent)
			if !terminal.GetClose() || !strings.Contains(string(terminal.GetData()), tt.want) {
				t.Fatalf("terminal = %v, want close containing %q", terminal, tt.want)
			}
			waitTunnelDone(t, done)
			if tt.closeWrite != nil && tt.closeWrite.Load() != 1 {
				t.Fatalf("CloseWrite() calls = %d, want 1", tt.closeWrite.Load())
			}
			assertCloseSendOnce(t, stream)
		})
	}
}

func TestHandleTunnelTreatsCloseDataAsTerminalAfterHalfClose(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	stream := newFakeTunnelClientStream(ctx)
	target := newErrorTunnelConn(nil, nil)
	done := make(chan struct{})
	var waitGroup conc.WaitGroup
	waitGroup.Go(func() {
		handleTunnel(ctx, cancel, stream, receiveTunnelResults(stream), target, "session-terminal-after-half-close")
		close(done)
	})
	t.Cleanup(func() {
		cancel()
		_ = target.Close()
		waitGroup.Wait()
	})

	stream.queue(&pb.TunnelMessage{SessionId: "session-terminal-after-half-close", Close: true}, nil)
	waitForCondition(t, func() bool { return target.closeWriteCalls.Load() == 1 }, "target write half-close")
	stream.queue(&pb.TunnelMessage{
		SessionId: "session-terminal-after-half-close",
		Close:     true,
		Data:      []byte("terminal tunnel error"),
	}, nil)

	waitTunnelDone(t, done)
	if !target.closed.Load() {
		t.Fatal("terminal Close+Data did not fully close target")
	}
	if calls := target.closeWriteCalls.Load(); calls != 1 {
		t.Fatalf("target CloseWrite() calls = %d, want 1", calls)
	}
	assertCloseSendOnce(t, stream)
}

func TestHandleTunnelRejectsDataAfterWriteHalfClose(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	stream := newFakeTunnelClientStream(ctx)
	target := newErrorTunnelConn(nil, nil)
	done := make(chan struct{})
	var waitGroup conc.WaitGroup
	waitGroup.Go(func() {
		handleTunnel(ctx, cancel, stream, receiveTunnelResults(stream), target, "session-data-after-half-close")
		close(done)
	})
	t.Cleanup(func() {
		cancel()
		_ = target.Close()
		waitGroup.Wait()
	})

	stream.queue(&pb.TunnelMessage{SessionId: "session-data-after-half-close", Close: true}, nil)
	waitForCondition(t, func() bool { return target.closeWriteCalls.Load() == 1 }, "target write half-close")
	stream.queue(&pb.TunnelMessage{
		SessionId: "session-data-after-half-close",
		Data:      []byte("late data"),
	}, nil)

	terminal := receiveTunnelMessage(t, stream.sent)
	if !terminal.GetClose() || !strings.Contains(string(terminal.GetData()), "after target write half-close") {
		t.Fatalf("late data terminal = %v, want protocol error", terminal)
	}
	waitTunnelDone(t, done)
	if !target.closed.Load() {
		t.Fatal("late data did not fully close target")
	}
	assertCloseSendOnce(t, stream)
}

func TestHandleTunnelReportsTargetReadAndWriteErrors(t *testing.T) {
	tests := []struct {
		name       string
		connection *errorTunnelConn
		queueData  bool
		want       string
	}{
		{
			name:       "target read error",
			connection: newErrorTunnelConn(errors.New("target read failed"), nil),
			want:       "target read failed",
		},
		{
			name:       "target write error",
			connection: newErrorTunnelConn(nil, errors.New("target write failed")),
			queueData:  true,
			want:       "target write failed",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			stream := newFakeTunnelClientStream(ctx)
			done := make(chan struct{})
			go func() {
				handleTunnel(ctx, cancel, stream, receiveTunnelResults(stream), tt.connection, "session-error")
				close(done)
			}()
			if tt.queueData {
				stream.queue(&pb.TunnelMessage{SessionId: "session-error", Data: []byte("payload")}, nil)
			}

			message := receiveTunnelMessage(t, stream.sent)
			if !message.GetClose() || !strings.Contains(string(message.GetData()), tt.want) {
				t.Fatalf("terminal message = %v, want close containing %q", message, tt.want)
			}
			if !tt.queueData {
				stream.queue(nil, io.EOF)
			}
			waitTunnelDone(t, done)
			if !tt.connection.closed.Load() {
				t.Fatal("target was not closed")
			}
			assertCloseSendOnce(t, stream)
		})
	}
}

func TestHandleTunnelExitsOnStreamSendAndReceiveErrors(t *testing.T) {
	t.Run("send error", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		stream := newFakeTunnelClientStream(ctx)
		stream.sendErr = errors.New("stream send failed")
		target, peer := net.Pipe()
		done := make(chan struct{})
		go func() {
			handleTunnel(ctx, cancel, stream, receiveTunnelResults(stream), target, "session-send-error")
			close(done)
		}()

		writeDone := make(chan error, 1)
		go func() {
			_, err := peer.Write([]byte("payload"))
			writeDone <- err
		}()
		_ = receiveTunnelMessage(t, stream.sent)
		waitTunnelDone(t, done)
		_ = peer.Close()
		select {
		case <-writeDone:
		case <-time.After(tunnelClientTestTimeout):
			t.Fatal("target writer remained blocked after stream Send error")
		}
		assertCloseSendOnce(t, stream)
	})

	t.Run("receive error", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		stream := newFakeTunnelClientStream(ctx)
		target, peer := net.Pipe()
		done := make(chan struct{})
		go func() {
			handleTunnel(ctx, cancel, stream, receiveTunnelResults(stream), target, "session-recv-error")
			close(done)
		}()
		stream.queue(nil, errors.New("stream receive failed"))

		waitTunnelDone(t, done)
		if _, err := peer.Write([]byte("after receive error")); err == nil {
			t.Fatal("target remained writable after stream Recv error")
		}
		_ = peer.Close()
		assertCloseSendOnce(t, stream)
	})
}

func TestStartTunnelDialRejectsDisabledBeforeOpeningStream(t *testing.T) {
	var openCalls atomic.Int32
	var dialCalls atomic.Int32

	response, err := startTunnelDial(
		context.Background(),
		false,
		validTunnelDialRequest(),
		&pb.AgentBase{AgentId: "client-1", Secret: "secret-1"},
		func(context.Context) (tunnelClientStream, error) {
			openCalls.Add(1)
			return nil, errors.New("must not open")
		},
		func(context.Context, string, string) (net.Conn, error) {
			dialCalls.Add(1)
			return nil, errors.New("must not dial")
		},
	)

	if response != nil {
		t.Fatalf("response = %v, want nil", response)
	}
	if got, want := errString(err), "remote dial is disabled, please set AGENT_FEATURES_ENABLE_REMOTE_DIAL=true to enable remote dial"; got != want {
		t.Fatalf("error = %q, want %q", got, want)
	}
	if openCalls.Load() != 0 || dialCalls.Load() != 0 {
		t.Fatalf("disabled call opened stream %d times and dialed %d times", openCalls.Load(), dialCalls.Load())
	}
}

func TestStartTunnelDialValidatesRequestBeforeOpeningStream(t *testing.T) {
	tests := []struct {
		name string
		req  *pb.TunnelDialRequest
		base *pb.AgentBase
		want string
	}{
		{name: "nil request", want: "request"},
		{name: "missing session", req: &pb.TunnelDialRequest{Host: "127.0.0.1", Port: 80}, base: &pb.AgentBase{}, want: "session"},
		{name: "missing host", req: &pb.TunnelDialRequest{SessionId: "session-1", Port: 80}, base: &pb.AgentBase{}, want: "host"},
		{name: "zero port", req: &pb.TunnelDialRequest{SessionId: "session-1", Host: "127.0.0.1"}, base: &pb.AgentBase{}, want: "port"},
		{name: "port too large", req: &pb.TunnelDialRequest{SessionId: "session-1", Host: "127.0.0.1", Port: 65536}, base: &pb.AgentBase{}, want: "port"},
		{name: "missing base", req: validTunnelDialRequest(), want: "base"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var openCalls atomic.Int32
			response, err := startTunnelDial(
				context.Background(),
				true,
				tt.req,
				tt.base,
				func(context.Context) (tunnelClientStream, error) {
					openCalls.Add(1)
					return nil, errors.New("must not open")
				},
				func(context.Context, string, string) (net.Conn, error) {
					return nil, errors.New("must not dial")
				},
			)
			if response != nil {
				t.Fatalf("response = %v, want nil", response)
			}
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("error = %v, want explicit %q validation error", err, tt.want)
			}
			if openCalls.Load() != 0 {
				t.Fatalf("invalid request opened stream %d times", openCalls.Load())
			}
		})
	}
}

func TestStartTunnelDialClosesFailedHandshake(t *testing.T) {
	tests := []struct {
		name       string
		openErr    error
		sendErr    error
		recv       tunnelRecvResult
		want       string
		wantStream bool
	}{
		{name: "open error", openErr: errors.New("open failed"), want: "open reverse tunnel stream"},
		{name: "handshake send error", sendErr: errors.New("send failed"), want: "send tunnel handshake", wantStream: true},
		{name: "ack receive error", recv: tunnelRecvResult{err: errors.New("receive failed")}, want: "receive tunnel acknowledgement", wantStream: true},
		{name: "bad acknowledgement", recv: tunnelRecvResult{message: &pb.TunnelMessage{Data: []byte("not-ok")}}, want: "tunnel acknowledgement failed", wantStream: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stream *fakeTunnelClientStream
			var streamContext context.Context
			response, err := startTunnelDial(
				context.Background(),
				true,
				validTunnelDialRequest(),
				&pb.AgentBase{AgentId: "client-1", Secret: "secret-1"},
				func(ctx context.Context) (tunnelClientStream, error) {
					streamContext = ctx
					if tt.openErr != nil {
						return nil, tt.openErr
					}
					stream = newFakeTunnelClientStream(ctx)
					stream.sendErr = tt.sendErr
					if tt.recv.message != nil || tt.recv.err != nil {
						stream.recv <- tt.recv
					}
					return stream, nil
				},
				func(context.Context, string, string) (net.Conn, error) {
					return nil, errors.New("must not dial")
				},
			)
			if response != nil {
				t.Fatalf("response = %v, want nil", response)
			}
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("error = %v, want context %q", err, tt.want)
			}
			assertContextCanceled(t, streamContext)
			if tt.wantStream {
				assertCloseSendOnce(t, stream)
			}
		})
	}
}

func TestStartTunnelDialReportsInitialDialFailureOnDataPlane(t *testing.T) {
	var stream *fakeTunnelClientStream
	dialErr := errors.New("dial tcp 127.0.0.1:1: connection refused")
	response, err := startTunnelDial(
		context.Background(),
		true,
		validTunnelDialRequest(),
		&pb.AgentBase{AgentId: "client-1", Secret: "secret-1"},
		func(ctx context.Context) (tunnelClientStream, error) {
			stream = newFakeTunnelClientStream(ctx)
			stream.queue(&pb.TunnelMessage{Data: []byte("ok")}, nil)
			stream.queue(nil, io.EOF)
			return stream, nil
		},
		func(context.Context, string, string) (net.Conn, error) {
			return nil, dialErr
		},
	)

	if err != nil {
		t.Fatalf("startTunnelDial() error = %v, want nil", err)
	}
	if response.GetData() != "session-1" {
		t.Fatalf("response session = %q, want %q", response.GetData(), "session-1")
	}
	handshake := receiveTunnelMessage(t, stream.sent)
	if handshake.GetSessionId() != "session-1" || handshake.GetBase().GetAgentId() != "client-1" {
		t.Fatalf("handshake = %v, want session and client base", handshake)
	}
	terminal := receiveTunnelMessage(t, stream.sent)
	if !terminal.GetClose() || terminal.GetSessionId() != "session-1" || !strings.Contains(string(terminal.GetData()), "connection refused") {
		t.Fatalf("terminal message = %v, want dial error close", terminal)
	}
	waitForCondition(t, func() bool { return stream.closeSendCalls.Load() == 1 }, "terminal stream CloseSend")
}

func TestStartTunnelDialReturnsErrorWhenTerminalDialFailureCannotBeSent(t *testing.T) {
	var stream *fakeTunnelClientStream
	dialErr := errors.New("connection refused")
	sendErr := errors.New("stream unavailable")
	response, err := startTunnelDial(
		context.Background(),
		true,
		validTunnelDialRequest(),
		&pb.AgentBase{AgentId: "client-1", Secret: "secret-1"},
		func(ctx context.Context) (tunnelClientStream, error) {
			stream = newFakeTunnelClientStream(ctx)
			stream.sendErr = sendErr
			stream.sendErrAt = 2
			stream.queue(&pb.TunnelMessage{Data: []byte("ok")}, nil)
			return stream, nil
		},
		func(context.Context, string, string) (net.Conn, error) {
			return nil, dialErr
		},
	)

	if response != nil {
		t.Fatalf("response = %v, want nil", response)
	}
	if err == nil || !strings.Contains(err.Error(), dialErr.Error()) || !strings.Contains(err.Error(), sendErr.Error()) {
		t.Fatalf("error = %v, want dial and terminal Send context", err)
	}
	assertCloseSendOnce(t, stream)
}

func TestStartTunnelDialCancellationDuringInitialDialSkipsTerminalFrame(t *testing.T) {
	parentContext, cancelParent := context.WithCancel(context.Background())
	defer cancelParent()

	dialStarted := make(chan struct{})
	var stream *fakeTunnelClientStream
	type dialResult struct {
		response *pb.CommonResponse
		err      error
	}
	result := make(chan dialResult, 1)
	go func() {
		response, err := startTunnelDial(
			parentContext,
			true,
			validTunnelDialRequest(),
			&pb.AgentBase{AgentId: "client-1", Secret: "secret-1"},
			func(ctx context.Context) (tunnelClientStream, error) {
				stream = newFakeTunnelClientStream(ctx)
				stream.queue(&pb.TunnelMessage{Data: []byte("ok")}, nil)
				return stream, nil
			},
			func(ctx context.Context, _, _ string) (net.Conn, error) {
				close(dialStarted)
				<-ctx.Done()
				return nil, ctx.Err()
			},
		)
		result <- dialResult{response: response, err: err}
	}()

	waitTunnelDone(t, dialStarted)
	cancelParent()

	select {
	case got := <-result:
		if got.response != nil {
			t.Fatalf("response = %v, want nil", got.response)
		}
		if got.err == nil || !strings.Contains(got.err.Error(), "dial target") || !errors.Is(got.err, context.Canceled) {
			t.Fatalf("error = %v, want wrapped context cancellation", got.err)
		}
	case <-time.After(tunnelClientTestTimeout):
		t.Fatal("initial dial did not stop after parent cancellation")
	}
	if sends := stream.terminalSends.Load(); sends != 0 {
		t.Fatalf("terminal Send() calls = %d, want 0", sends)
	}
	if calls := stream.sendCalls.Load(); calls != 1 {
		t.Fatalf("total Send() calls = %d, want handshake only", calls)
	}
	assertCloseSendOnce(t, stream)
}

func TestStartTunnelDialCancellationAfterTargetReturnedClosesTarget(t *testing.T) {
	parentContext, cancelParent := context.WithCancel(context.Background())
	defer cancelParent()

	dialReady := make(chan struct{})
	target := newInitialDialTargetConn()
	var stream *fakeTunnelClientStream
	type dialResult struct {
		response *pb.CommonResponse
		err      error
	}
	result := make(chan dialResult, 1)
	go func() {
		response, err := startTunnelDial(
			parentContext,
			true,
			validTunnelDialRequest(),
			&pb.AgentBase{AgentId: "client-1", Secret: "secret-1"},
			func(ctx context.Context) (tunnelClientStream, error) {
				stream = newFakeTunnelClientStream(ctx)
				stream.queue(&pb.TunnelMessage{Data: []byte("ok")}, nil)
				return stream, nil
			},
			func(ctx context.Context, _, _ string) (net.Conn, error) {
				close(dialReady)
				<-ctx.Done()
				return target, nil
			},
		)
		result <- dialResult{response: response, err: err}
	}()

	waitTunnelDone(t, dialReady)
	cancelParent()

	select {
	case got := <-result:
		if got.response != nil {
			t.Errorf("response = %v, want nil", got.response)
		}
		if got.err == nil || !errors.Is(got.err, context.Canceled) {
			t.Errorf("error = %v, want wrapped parent cancellation", got.err)
		}
	case <-time.After(tunnelClientTestTimeout):
		t.Fatal("initial dial did not return after parent cancellation")
	}
	assertCloseSendOnce(t, stream)
	select {
	case <-target.closed:
	default:
		t.Fatal("returned target was not synchronously closed")
	}
	if calls := target.closeCalls.Load(); calls != 1 {
		t.Fatalf("target Close() calls = %d, want 1", calls)
	}
	if calls := target.readCalls.Load(); calls != 0 {
		t.Fatalf("target Read() calls = %d, want no tunnel pump", calls)
	}
	if sends := stream.terminalSends.Load(); sends != 0 {
		t.Fatalf("terminal Send() calls = %d, want 0", sends)
	}
	if calls := stream.sendCalls.Load(); calls != 1 {
		t.Fatalf("total Send() calls = %d, want handshake only", calls)
	}
}

func TestStartTunnelDialErrorClosesReturnedTargetBeforeTerminal(t *testing.T) {
	var stream *fakeTunnelClientStream
	target := newInitialDialTargetConn()
	dialErr := errors.New("dial returned connection and error")

	response, err := startTunnelDial(
		context.Background(),
		true,
		validTunnelDialRequest(),
		&pb.AgentBase{AgentId: "client-1", Secret: "secret-1"},
		func(ctx context.Context) (tunnelClientStream, error) {
			stream = newFakeTunnelClientStream(ctx)
			stream.queue(&pb.TunnelMessage{Data: []byte("ok")}, nil)
			stream.queue(nil, io.EOF)
			return stream, nil
		},
		func(context.Context, string, string) (net.Conn, error) {
			return target, dialErr
		},
	)

	if err != nil {
		t.Fatalf("startTunnelDial() error = %v, want nil", err)
	}
	if response.GetData() != "session-1" {
		t.Fatalf("response session = %q, want %q", response.GetData(), "session-1")
	}
	_ = receiveTunnelMessage(t, stream.sent)
	terminal := receiveTunnelMessage(t, stream.sent)
	if !terminal.GetClose() || !strings.Contains(string(terminal.GetData()), dialErr.Error()) {
		t.Fatalf("terminal = %v, want Close+dial error", terminal)
	}
	select {
	case <-target.closed:
	default:
		t.Fatal("target returned with dial error was not synchronously closed")
	}
	if calls := target.closeCalls.Load(); calls != 1 {
		t.Fatalf("target Close() calls = %d, want 1", calls)
	}
	if calls := target.readCalls.Load(); calls != 0 {
		t.Fatalf("target Read() calls = %d, want no tunnel pump", calls)
	}
	assertCloseSendOnce(t, stream)
}

func TestStartTunnelDialTimesOutInitialTargetDial(t *testing.T) {
	const dialTimeout = 20 * time.Millisecond
	var stream *fakeTunnelClientStream
	var dialDeadline time.Time
	var dialErr error

	response, err := startTunnelDialWithTimeout(
		context.Background(),
		true,
		validTunnelDialRequest(),
		&pb.AgentBase{AgentId: "client-1", Secret: "secret-1"},
		func(ctx context.Context) (tunnelClientStream, error) {
			stream = newFakeTunnelClientStream(ctx)
			stream.queue(&pb.TunnelMessage{Data: []byte("ok")}, nil)
			return stream, nil
		},
		func(ctx context.Context, _, _ string) (net.Conn, error) {
			var ok bool
			dialDeadline, ok = ctx.Deadline()
			if !ok {
				return nil, errors.New("initial dial context has no deadline")
			}
			<-ctx.Done()
			dialErr = ctx.Err()
			return nil, dialErr
		},
		dialTimeout,
	)

	if err != nil {
		t.Fatalf("startTunnelDialWithTimeout() error = %v, want nil", err)
	}
	if response.GetData() != "session-1" {
		t.Fatalf("response session = %q, want %q", response.GetData(), "session-1")
	}
	if dialDeadline.IsZero() {
		t.Fatal("initial dial child context has no deadline")
	}
	if !errors.Is(dialErr, context.DeadlineExceeded) {
		t.Fatalf("initial dial error = %v, want DeadlineExceeded", dialErr)
	}
	if parentErr := stream.Context().Err(); parentErr != nil {
		t.Fatalf("parent stream context error after dial timeout = %v, want active", parentErr)
	}

	handshake := receiveTunnelMessage(t, stream.sent)
	if handshake.GetBase() == nil || handshake.GetSessionId() != "session-1" {
		t.Fatalf("handshake = %v, want session and client base", handshake)
	}
	terminal := receiveTunnelMessage(t, stream.sent)
	if !terminal.GetClose() || !strings.Contains(string(terminal.GetData()), context.DeadlineExceeded.Error()) {
		t.Fatalf("terminal = %v, want Close+DeadlineExceeded", terminal)
	}
	stream.queue(nil, io.EOF)
	assertContextCanceled(t, stream.Context())
	assertCloseSendOnce(t, stream)
}

func TestStartTunnelDialCancelsDialChildWithoutBindingEstablishedTunnel(t *testing.T) {
	var stream *fakeTunnelClientStream
	var dialContext context.Context
	target, peer := net.Pipe()
	t.Cleanup(func() { _ = peer.Close() })

	response, err := startTunnelDialWithTimeout(
		context.Background(),
		true,
		validTunnelDialRequest(),
		&pb.AgentBase{AgentId: "client-1", Secret: "secret-1"},
		func(ctx context.Context) (tunnelClientStream, error) {
			stream = newFakeTunnelClientStream(ctx)
			stream.queue(&pb.TunnelMessage{Data: []byte("ok")}, nil)
			return stream, nil
		},
		func(ctx context.Context, _, _ string) (net.Conn, error) {
			dialContext = ctx
			if _, ok := ctx.Deadline(); !ok {
				return nil, errors.New("initial dial context has no deadline")
			}
			return target, nil
		},
		time.Hour,
	)
	if err != nil {
		t.Fatalf("startTunnelDialWithTimeout() error = %v", err)
	}
	if response.GetData() != "session-1" {
		t.Fatalf("response session = %q, want %q", response.GetData(), "session-1")
	}
	assertContextCanceled(t, dialContext)
	if parentErr := stream.Context().Err(); parentErr != nil {
		t.Fatalf("parent stream context error after successful dial = %v, want active", parentErr)
	}

	_ = receiveTunnelMessage(t, stream.sent)
	want := []byte("request after initial dial child cancellation")
	stream.queue(&pb.TunnelMessage{SessionId: "session-1", Data: want}, nil)
	targetData := make(chan []byte, 1)
	go func() {
		got := make([]byte, len(want))
		if _, readErr := io.ReadFull(peer, got); readErr != nil {
			targetData <- nil
			return
		}
		targetData <- got
	}()
	select {
	case got := <-targetData:
		if !bytes.Equal(got, want) {
			t.Fatalf("target data = %q, want %q", got, want)
		}
	case <-time.After(tunnelClientTestTimeout):
		t.Fatal("established tunnel stopped with initial dial child context")
	}

	stream.queue(&pb.TunnelMessage{SessionId: "session-1", Close: true, Data: []byte("remote done")}, nil)
	assertContextCanceled(t, stream.Context())
	assertCloseSendOnce(t, stream)
}

func TestStartTunnelDialRemoteCompletionCancelsBlockedInitialDial(t *testing.T) {
	tests := []struct {
		name          string
		completionErr error
		wantCode      codes.Code
	}{
		{name: "EOF", wantCode: codes.OK},
		{
			name:          "status error",
			completionErr: status.Error(codes.Unavailable, "master ended initial dial"),
			wantCode:      codes.Unavailable,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dialStarted := make(chan struct{})
			serverEnding := make(chan struct{})
			handlerDone := make(chan struct{})
			server := &initialDialCompletionTunnelServer{
				dialStarted:   dialStarted,
				serverEnding:  serverEnding,
				handlerDone:   handlerDone,
				completionErr: tt.completionErr,
			}
			client := newBufconnTunnelClient(t, server)
			parentContext, cancelParent := context.WithCancel(context.Background())
			defer cancelParent()

			var stream *trackingRealTunnelClientStream
			type dialResult struct {
				response *pb.CommonResponse
				err      error
			}
			result := make(chan dialResult, 1)
			go func() {
				response, err := startTunnelDialWithTimeout(
					parentContext,
					true,
					validTunnelDialRequest(),
					&pb.AgentBase{AgentId: "client-1", Secret: "secret-1"},
					func(ctx context.Context) (tunnelClientStream, error) {
						realStream, openErr := client.Tunnel(ctx)
						if openErr != nil {
							return nil, openErr
						}
						stream = newTrackingRealTunnelClientStream(realStream)
						return stream, nil
					},
					func(ctx context.Context, _, _ string) (net.Conn, error) {
						close(dialStarted)
						<-ctx.Done()
						return nil, ctx.Err()
					},
					3*time.Second,
				)
				result <- dialResult{response: response, err: err}
			}()

			waitTunnelDone(t, serverEnding)
			select {
			case got := <-result:
				if got.response != nil {
					t.Fatalf("response = %v, want nil", got.response)
				}
				if got.err == nil || !strings.Contains(got.err.Error(), "dial target") || !errors.Is(got.err, context.Canceled) {
					t.Fatalf("error = %v, want wrapped stream cancellation", got.err)
				}
			case <-time.After(tunnelClientTestTimeout):
				cancelParent()
				<-result
				t.Fatal("initial dial waited for its own timeout after master completed stream")
			}

			recvErr := receiveRealTunnelError(t, stream.recvErrors, "master stream completion")
			if tt.wantCode == codes.OK {
				if !errors.Is(recvErr, io.EOF) {
					t.Fatalf("Recv() error = %v, want EOF", recvErr)
				}
			} else if got := status.Code(recvErr); got != tt.wantCode {
				t.Fatalf("Recv() status = %v, want %v: %v", got, tt.wantCode, recvErr)
			}
			if sends := stream.terminalSends.Load(); sends != 0 {
				t.Fatalf("terminal Send() calls = %d, want 0", sends)
			}
			if calls := stream.sendCalls.Load(); calls != 1 {
				t.Fatalf("total Send() calls = %d, want handshake only", calls)
			}
			if calls := stream.closeSendCalls.Load(); calls != 1 {
				t.Fatalf("CloseSend() calls = %d, want 1", calls)
			}
			waitTunnelDone(t, handlerDone)
		})
	}
}

func TestInitialDialCompletionTunnelServerStopsBeforeDialStarts(t *testing.T) {
	dialStarted := make(chan struct{})
	serverEnding := make(chan struct{})
	handlerDone := make(chan struct{})
	server := &initialDialCompletionTunnelServer{
		dialStarted:  dialStarted,
		serverEnding: serverEnding,
		handlerDone:  handlerDone,
	}
	client := newBufconnTunnelClient(t, server)
	streamContext, cancelStream := context.WithCancel(context.Background())
	defer cancelStream()
	stream, err := client.Tunnel(streamContext)
	if err != nil {
		t.Fatalf("open tunnel stream: %v", err)
	}
	if err := stream.Send(&pb.TunnelMessage{SessionId: "cancel-before-dial"}); err != nil {
		t.Fatalf("send tunnel handshake: %v", err)
	}
	if _, err := stream.Recv(); err != nil {
		t.Fatalf("receive tunnel acknowledgement: %v", err)
	}

	cancelStream()
	select {
	case <-handlerDone:
	case <-time.After(tunnelClientTestTimeout):
		close(dialStarted)
		waitTunnelDone(t, serverEnding)
		t.Fatal("test tunnel server handler did not stop after stream cancellation")
	}
}

func TestStartTunnelDialUsesSingleReceiveOwner(t *testing.T) {
	var stream *fakeTunnelClientStream
	target, peer := net.Pipe()
	t.Cleanup(func() { _ = peer.Close() })

	response, err := startTunnelDial(
		context.Background(),
		true,
		validTunnelDialRequest(),
		&pb.AgentBase{AgentId: "client-1", Secret: "secret-1"},
		func(ctx context.Context) (tunnelClientStream, error) {
			stream = newFakeTunnelClientStream(ctx)
			stream.queue(&pb.TunnelMessage{Data: []byte("ok")}, nil)
			return stream, nil
		},
		func(context.Context, string, string) (net.Conn, error) {
			return target, nil
		},
	)
	if err != nil {
		t.Fatalf("startTunnelDial() error = %v", err)
	}
	if response.GetData() != "session-1" {
		t.Fatalf("response session = %q, want %q", response.GetData(), "session-1")
	}
	_ = receiveTunnelMessage(t, stream.sent)

	want := []byte("single receiver payload")
	stream.queue(&pb.TunnelMessage{SessionId: "session-1", Data: want}, nil)
	got := make([]byte, len(want))
	if _, err := io.ReadFull(peer, got); err != nil {
		t.Fatalf("read target payload: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("target payload = %q, want %q", got, want)
	}
	stream.queue(&pb.TunnelMessage{SessionId: "session-1", Close: true, Data: []byte("remote done")}, nil)
	assertContextCanceled(t, stream.Context())
	if maximum := stream.maxRecvs.Load(); maximum != 1 {
		t.Fatalf("maximum concurrent Recv() calls = %d, want 1", maximum)
	}
	assertCloseSendOnce(t, stream)
}

func TestReceiveTunnelResultsCancellationUnblocksFullResultChannel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	stream := newFakeTunnelClientStream(ctx)
	stream.recvReturned = make(chan struct{}, 2)
	results := receiveTunnelResults(stream)

	stream.queue(&pb.TunnelMessage{Data: []byte("buffered acknowledgement")}, nil)
	waitTunnelDone(t, stream.recvReturned)
	stream.queue(&pb.TunnelMessage{Data: []byte("prefetched message")}, nil)
	waitTunnelDone(t, stream.recvReturned)
	cancel()

	watchdog := time.After(tunnelClientTestTimeout)
	for {
		select {
		case _, ok := <-results:
			if !ok {
				return
			}
		case <-watchdog:
			t.Fatal("receive owner leaked while result channel was full during cancellation")
		}
	}
}

func TestStartTunnelDialDefaultsTCPJoinsIPv6AndStartsPump(t *testing.T) {
	request := &pb.TunnelDialRequest{SessionId: "session-ipv6", Host: "2001:db8::1", Port: 443}
	base := &pb.AgentBase{AgentId: "client-ipv6", Secret: "secret-ipv6"}
	var stream *fakeTunnelClientStream
	var gotNetwork string
	var gotAddress string
	target, peer := net.Pipe()
	t.Cleanup(func() { _ = peer.Close() })

	response, err := startTunnelDial(
		context.Background(),
		true,
		request,
		base,
		func(ctx context.Context) (tunnelClientStream, error) {
			stream = newFakeTunnelClientStream(ctx)
			stream.queue(&pb.TunnelMessage{Data: []byte("ok")}, nil)
			return stream, nil
		},
		func(_ context.Context, network, address string) (net.Conn, error) {
			gotNetwork = network
			gotAddress = address
			return target, nil
		},
	)
	if err != nil {
		t.Fatalf("startTunnelDial() error = %v", err)
	}
	if response.GetData() != request.GetSessionId() {
		t.Fatalf("response session = %q, want %q", response.GetData(), request.GetSessionId())
	}
	if gotNetwork != "tcp" || gotAddress != "[2001:db8::1]:443" {
		t.Fatalf("dial = %q %q, want tcp IPv6 address", gotNetwork, gotAddress)
	}
	handshake := receiveTunnelMessage(t, stream.sent)
	if !proto.Equal(handshake, &pb.TunnelMessage{Base: base, SessionId: request.GetSessionId()}) {
		t.Fatalf("handshake = %v, want exact base and session", handshake)
	}

	if err := peer.Close(); err != nil {
		t.Fatalf("close target peer: %v", err)
	}
	terminal := receiveTunnelMessage(t, stream.sent)
	if !terminal.GetClose() || len(terminal.GetData()) != 0 {
		t.Fatalf("pump terminal = %v, want clean close", terminal)
	}
	stream.queue(nil, io.EOF)
	waitForCondition(t, func() bool { return stream.closeSendCalls.Load() == 1 }, "successful pump CloseSend")
}

func validTunnelDialRequest() *pb.TunnelDialRequest {
	return &pb.TunnelDialRequest{SessionId: "session-1", Host: "127.0.0.1", Port: 8080}
}

func receiveTunnelMessage(t *testing.T, messages <-chan *pb.TunnelMessage) *pb.TunnelMessage {
	t.Helper()
	select {
	case message := <-messages:
		return message
	case <-time.After(tunnelClientTestTimeout):
		t.Fatal("timed out waiting for tunnel message")
		return nil
	}
}

func waitTunnelDone(t *testing.T, done <-chan struct{}) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(tunnelClientTestTimeout):
		t.Fatal("tunnel pump did not stop")
	}
}

func waitForCondition(t *testing.T, condition func() bool, description string) {
	t.Helper()
	deadline := time.Now().Add(tunnelClientTestTimeout)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", description)
}

func assertContextCanceled(t *testing.T, ctx context.Context) {
	t.Helper()
	select {
	case <-ctx.Done():
	case <-time.After(tunnelClientTestTimeout):
		t.Fatal("stream context was not canceled")
	}
}

func assertCloseSendOnce(t *testing.T, stream *fakeTunnelClientStream) {
	t.Helper()
	waitTunnelDone(t, stream.closeSendCalled)
	if calls := stream.closeSendCalls.Load(); calls != 1 {
		t.Fatalf("CloseSend() calls = %d, want 1", calls)
	}
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

type errorTunnelConn struct {
	readErr         error
	writeErr        error
	closeWriteErr   error
	closeWriteCalls atomic.Int32
	closed          atomic.Bool
	closedCh        chan struct{}
}

func newErrorTunnelConn(readErr, writeErr error) *errorTunnelConn {
	return &errorTunnelConn{
		readErr:  readErr,
		writeErr: writeErr,
		closedCh: make(chan struct{}),
	}
}

func (c *errorTunnelConn) Read([]byte) (int, error) {
	if c.readErr != nil {
		return 0, c.readErr
	}
	<-c.closedCh
	return 0, net.ErrClosed
}

func (c *errorTunnelConn) Write([]byte) (int, error) {
	if c.writeErr != nil {
		return 0, c.writeErr
	}
	return 0, io.ErrShortWrite
}

func (c *errorTunnelConn) Close() error {
	if c.closed.CompareAndSwap(false, true) {
		close(c.closedCh)
	}
	return nil
}

func (c *errorTunnelConn) CloseWrite() error {
	c.closeWriteCalls.Add(1)
	return c.closeWriteErr
}

func (c *errorTunnelConn) LocalAddr() net.Addr              { return tunnelTestAddr("local") }
func (c *errorTunnelConn) RemoteAddr() net.Addr             { return tunnelTestAddr("remote") }
func (c *errorTunnelConn) SetDeadline(time.Time) error      { return nil }
func (c *errorTunnelConn) SetReadDeadline(time.Time) error  { return nil }
func (c *errorTunnelConn) SetWriteDeadline(time.Time) error { return nil }

type tunnelTestAddr string

func (a tunnelTestAddr) Network() string { return "test" }
func (a tunnelTestAddr) String() string  { return string(a) }

type initialDialTargetConn struct {
	closed     chan struct{}
	closeOnce  sync.Once
	closeCalls atomic.Int32
	readCalls  atomic.Int32
}

func newInitialDialTargetConn() *initialDialTargetConn {
	return &initialDialTargetConn{closed: make(chan struct{})}
}

func (c *initialDialTargetConn) Read([]byte) (int, error) {
	c.readCalls.Add(1)
	<-c.closed
	return 0, net.ErrClosed
}

func (c *initialDialTargetConn) Write(data []byte) (int, error) { return len(data), nil }
func (c *initialDialTargetConn) Close() error {
	c.closeCalls.Add(1)
	c.closeOnce.Do(func() { close(c.closed) })
	return nil
}
func (c *initialDialTargetConn) LocalAddr() net.Addr              { return tunnelTestAddr("local") }
func (c *initialDialTargetConn) RemoteAddr() net.Addr             { return tunnelTestAddr("remote") }
func (c *initialDialTargetConn) SetDeadline(time.Time) error      { return nil }
func (c *initialDialTargetConn) SetReadDeadline(time.Time) error  { return nil }
func (c *initialDialTargetConn) SetWriteDeadline(time.Time) error { return nil }

type trackingTunnelTCPConn struct {
	*net.TCPConn
	closeWriteCalls atomic.Int32
	closeCalls      atomic.Int32
}

func (c *trackingTunnelTCPConn) CloseWrite() error {
	c.closeWriteCalls.Add(1)
	return c.TCPConn.CloseWrite()
}

func (c *trackingTunnelTCPConn) Close() error {
	c.closeCalls.Add(1)
	return c.TCPConn.Close()
}

type tunnelTransportResult struct {
	payload       []byte
	closeData     []byte
	terminalClose bool
	err           error
}

type initialDialCompletionTunnelServer struct {
	pb.UnimplementedMasterServer
	dialStarted   <-chan struct{}
	serverEnding  chan<- struct{}
	handlerDone   chan<- struct{}
	completionErr error
}

func (s *initialDialCompletionTunnelServer) Tunnel(stream pb.Master_TunnelServer) error {
	if s.handlerDone != nil {
		defer close(s.handlerDone)
	}
	if _, err := stream.Recv(); err != nil {
		return err
	}
	if err := stream.Send(&pb.TunnelMessage{Data: []byte("ok")}); err != nil {
		return err
	}
	select {
	case <-s.dialStarted:
		close(s.serverEnding)
		return s.completionErr
	case <-stream.Context().Done():
		close(s.serverEnding)
		return stream.Context().Err()
	}
}

func newBufconnTunnelClient(t *testing.T, server pb.MasterServer) pb.MasterClient {
	t.Helper()
	listener := bufconn.Listen(1024 * 1024)
	grpcServer := grpc.NewServer()
	pb.RegisterMasterServer(grpcServer, server)

	serverWaitGroup := new(conc.WaitGroup)
	serverWaitGroup.Go(func() { _ = grpcServer.Serve(listener) })
	t.Cleanup(func() {
		grpcServer.Stop()
		_ = listener.Close()
		serverWaitGroup.Wait()
	})

	clientConn, err := grpc.NewClient(
		"passthrough:///initial-dial-test",
		grpc.WithContextDialer(func(context.Context, string) (net.Conn, error) {
			return listener.Dial()
		}),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		t.Fatalf("create gRPC client: %v", err)
	}
	t.Cleanup(func() { _ = clientConn.Close() })
	return pb.NewMasterClient(clientConn)
}

type gatedTunnelTransportServer struct {
	pb.UnimplementedMasterServer
	result           chan tunnelTransportResult
	started          chan struct{}
	remoteCompletion <-chan struct{}
	completionErr    error
	startOnce        sync.Once
}

func (s *gatedTunnelTransportServer) Tunnel(stream pb.Master_TunnelServer) error {
	s.startOnce.Do(func() { close(s.started) })
	var payload []byte
	for {
		message, err := stream.Recv()
		if err != nil {
			s.result <- tunnelTransportResult{payload: payload, err: err}
			return err
		}
		payload = append(payload, message.GetData()...)
		if !message.GetClose() {
			continue
		}

		s.result <- tunnelTransportResult{
			payload:       payload[:len(payload)-len(message.GetData())],
			closeData:     append([]byte(nil), message.GetData()...),
			terminalClose: true,
		}
		select {
		case <-s.remoteCompletion:
			return s.completionErr
		case <-stream.Context().Done():
			return stream.Context().Err()
		}
	}
}

type trackingRealTunnelClientStream struct {
	tunnelClientStream
	closeSendCalls atomic.Int32
	sendCalls      atomic.Int32
	terminalSends  atomic.Int32
	beforeSend     func(*pb.TunnelMessage)
	sendResults    chan error
	recvErrors     chan error
}

func newTrackingRealTunnelClientStream(stream tunnelClientStream) *trackingRealTunnelClientStream {
	return &trackingRealTunnelClientStream{
		tunnelClientStream: stream,
		sendResults:        make(chan error, 4),
		recvErrors:         make(chan error, 4),
	}
}

func (s *trackingRealTunnelClientStream) Send(message *pb.TunnelMessage) error {
	s.sendCalls.Add(1)
	if message.GetClose() {
		s.terminalSends.Add(1)
	}
	if s.beforeSend != nil {
		s.beforeSend(message)
	}
	err := s.tunnelClientStream.Send(message)
	s.sendResults <- err
	return err
}

func (s *trackingRealTunnelClientStream) Context() context.Context {
	return s.tunnelClientStream.Context()
}

func (s *trackingRealTunnelClientStream) Recv() (*pb.TunnelMessage, error) {
	message, err := s.tunnelClientStream.Recv()
	if err != nil {
		s.recvErrors <- err
	}
	return message, err
}

func (s *trackingRealTunnelClientStream) CloseSend() error {
	s.closeSendCalls.Add(1)
	return s.tunnelClientStream.CloseSend()
}

type tunnelHandleRunner func(
	context.Context,
	context.CancelFunc,
	tunnelClientStream,
	<-chan tunnelReceiveResult,
	net.Conn,
	string,
)

type realTunnelLifecycleFixture struct {
	t                *testing.T
	server           *gatedTunnelTransportServer
	remoteCompletion chan struct{}
	stopTransport    func()
	cancelParent     context.CancelFunc
	streamContext    context.Context
	cancelStream     context.CancelFunc
	stream           *trackingRealTunnelClientStream
	results          <-chan tunnelReceiveResult
	target           net.Conn
	tunnelDone       chan struct{}
	tunnelWaitGroup  *conc.WaitGroup
	releaseOnce      sync.Once
}

func newRealTunnelLifecycleFixture(
	t *testing.T,
	target net.Conn,
	completionErr error,
) *realTunnelLifecycleFixture {
	t.Helper()

	remoteCompletion := make(chan struct{})
	fixture := &realTunnelLifecycleFixture{
		t: t,
		server: &gatedTunnelTransportServer{
			result:           make(chan tunnelTransportResult, 1),
			started:          make(chan struct{}),
			remoteCompletion: remoteCompletion,
			completionErr:    completionErr,
		},
		remoteCompletion: remoteCompletion,
		target:           target,
		tunnelDone:       make(chan struct{}),
	}
	t.Cleanup(func() {
		select {
		case <-fixture.tunnelDone:
		default:
			_ = target.Close()
		}
	})
	t.Cleanup(fixture.releaseRemote)

	listener := bufconn.Listen(1024 * 1024)
	t.Cleanup(func() { _ = listener.Close() })

	grpcServer := grpc.NewServer()
	var stopOnce sync.Once
	fixture.stopTransport = func() { stopOnce.Do(grpcServer.Stop) }
	t.Cleanup(fixture.stopTransport)
	pb.RegisterMasterServer(grpcServer, fixture.server)

	serverWaitGroup := new(conc.WaitGroup)
	serverWaitGroup.Go(func() { _ = grpcServer.Serve(listener) })
	t.Cleanup(func() {
		fixture.stopTransport()
		_ = listener.Close()
		serverWaitGroup.Wait()
	})

	clientConn, err := grpc.NewClient(
		"passthrough:///tunnel-test",
		grpc.WithContextDialer(func(context.Context, string) (net.Conn, error) {
			return listener.Dial()
		}),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		t.Fatalf("create gRPC client: %v", err)
	}
	t.Cleanup(func() { _ = clientConn.Close() })

	parentContext, cancelParent := context.WithCancel(context.Background())
	fixture.cancelParent = cancelParent
	t.Cleanup(cancelParent)

	streamContext, cancelStream := context.WithCancel(parentContext)
	fixture.streamContext = streamContext
	fixture.cancelStream = cancelStream
	t.Cleanup(cancelStream)

	realStream, err := pb.NewMasterClient(clientConn).Tunnel(streamContext)
	if err != nil {
		t.Fatalf("open real tunnel stream: %v", err)
	}
	t.Cleanup(func() {
		select {
		case <-fixture.tunnelDone:
		default:
			_ = realStream.CloseSend()
		}
	})
	fixture.stream = &trackingRealTunnelClientStream{
		tunnelClientStream: realStream,
		sendResults:        make(chan error, 4),
		recvErrors:         make(chan error, 4),
	}
	fixture.results = receiveTunnelResults(fixture.stream)

	return fixture
}

func (f *realTunnelLifecycleFixture) start(run tunnelHandleRunner) {
	f.tunnelWaitGroup = new(conc.WaitGroup)
	f.tunnelWaitGroup.Go(func() {
		run(f.streamContext, f.cancelStream, f.stream, f.results, f.target, "real-transport")
		close(f.tunnelDone)
	})
	f.t.Cleanup(func() {
		f.cancelParent()
		f.cancelStream()
		f.tunnelWaitGroup.Wait()
	})
}

func (f *realTunnelLifecycleFixture) releaseRemote() {
	f.releaseOnce.Do(func() { close(f.remoteCompletion) })
}

func assertRealTunnelWaitingForRemote(
	t *testing.T,
	fixture *realTunnelLifecycleFixture,
	target *terminalReadTunnelConn,
) {
	t.Helper()
	if err := fixture.streamContext.Err(); err != nil {
		t.Fatalf("stream context canceled before remote completion: %v", err)
	}
	if calls := fixture.stream.closeSendCalls.Load(); calls != 0 {
		t.Fatalf("CloseSend() calls before remote completion = %d, want 0", calls)
	}
	if calls := target.closeCalls.Load(); calls != 0 {
		t.Fatalf("target Close() calls before remote completion = %d, want 0", calls)
	}
	select {
	case <-fixture.tunnelDone:
		t.Fatal("tunnel stopped before remote completion")
	default:
	}
}

func assertRealTunnelFinishedOnce(
	t *testing.T,
	fixture *realTunnelLifecycleFixture,
	target *terminalReadTunnelConn,
) {
	t.Helper()
	assertContextCanceled(t, fixture.streamContext)
	if calls := fixture.stream.closeSendCalls.Load(); calls != 1 {
		t.Fatalf("CloseSend() calls after tunnel completion = %d, want 1", calls)
	}
	if calls := target.closeCalls.Load(); calls != 1 {
		t.Fatalf("target Close() calls after tunnel completion = %d, want 1", calls)
	}
}

func receiveRealTunnelError(t *testing.T, errors <-chan error, description string) error {
	t.Helper()
	select {
	case err := <-errors:
		return err
	case <-time.After(tunnelClientTestTimeout):
		t.Fatalf("timed out waiting for %s", description)
		return nil
	}
}

func receiveTunnelTransportResult(t *testing.T, results <-chan tunnelTransportResult) tunnelTransportResult {
	t.Helper()
	select {
	case result := <-results:
		return result
	case <-time.After(tunnelClientTestTimeout):
		t.Fatal("timed out waiting for real tunnel transport frames")
		return tunnelTransportResult{}
	}
}

type terminalReadTunnelConn struct {
	reader      *bytes.Reader
	terminalErr error
	closeCalls  atomic.Int32
}

func newTerminalReadTunnelConn(payload []byte, terminalErr error) *terminalReadTunnelConn {
	return &terminalReadTunnelConn{
		reader:      bytes.NewReader(payload),
		terminalErr: terminalErr,
	}
}

func (c *terminalReadTunnelConn) Read(data []byte) (int, error) {
	if c.reader.Len() == 0 {
		return 0, c.terminalErr
	}
	readLength, _ := c.reader.Read(data)
	if c.reader.Len() == 0 {
		return readLength, c.terminalErr
	}
	return readLength, nil
}

func (c *terminalReadTunnelConn) Write(data []byte) (int, error) { return len(data), nil }
func (c *terminalReadTunnelConn) Close() error {
	c.closeCalls.Add(1)
	return nil
}
func (c *terminalReadTunnelConn) CloseWrite() error           { return nil }
func (c *terminalReadTunnelConn) LocalAddr() net.Addr         { return tunnelTestAddr("local") }
func (c *terminalReadTunnelConn) RemoteAddr() net.Addr        { return tunnelTestAddr("remote") }
func (c *terminalReadTunnelConn) SetDeadline(time.Time) error { return nil }
func (c *terminalReadTunnelConn) SetReadDeadline(time.Time) error {
	return nil
}
func (c *terminalReadTunnelConn) SetWriteDeadline(time.Time) error { return nil }
