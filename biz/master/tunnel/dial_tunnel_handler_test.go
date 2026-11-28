package tunnel

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/internal/testutil/rpctest"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/utils/logger"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/gorilla/websocket"
	"github.com/sirupsen/logrus"
	logrustest "github.com/sirupsen/logrus/hooks/test"
	"github.com/sourcegraph/conc"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
	"google.golang.org/protobuf/proto"
	"gorm.io/gorm"
)

type fakeWebSocketRead struct {
	messageType int
	data        []byte
	err         error
}

type fakeWebSocketWrite struct {
	messageType int
	data        []byte
}

type fakeWebSocket struct {
	reads        chan fakeWebSocketRead
	writes       chan fakeWebSocketWrite
	closed       chan struct{}
	closeOnce    sync.Once
	closeCalls   atomic.Int32
	writeErrType int
	writeErr     error
}

func newFakeWebSocket() *fakeWebSocket {
	return &fakeWebSocket{
		reads:  make(chan fakeWebSocketRead, 8),
		writes: make(chan fakeWebSocketWrite, 4),
		closed: make(chan struct{}),
	}
}

func (s *fakeWebSocket) ReadMessage() (int, []byte, error) {
	select {
	case read := <-s.reads:
		return read.messageType, read.data, read.err
	case <-s.closed:
		return 0, nil, io.EOF
	}
}

func (s *fakeWebSocket) WriteMessage(messageType int, data []byte) error {
	if s.writeErr != nil && messageType == s.writeErrType {
		return s.writeErr
	}
	select {
	case s.writes <- fakeWebSocketWrite{messageType: messageType, data: append([]byte(nil), data...)}:
		return nil
	case <-s.closed:
		return io.ErrClosedPipe
	}
}

func (s *fakeWebSocket) Close() error {
	s.closeCalls.Add(1)
	s.closeOnce.Do(func() { close(s.closed) })
	return nil
}

type fakeBridgeTunnelStream struct {
	ctx       context.Context
	recv      chan *pb.TunnelMessage
	sent      chan *pb.TunnelMessage
	closed    chan struct{}
	closeOnce sync.Once
}

func newFakeBridgeTunnelStream() *fakeBridgeTunnelStream {
	return &fakeBridgeTunnelStream{
		ctx:    context.Background(),
		recv:   make(chan *pb.TunnelMessage, 4),
		sent:   make(chan *pb.TunnelMessage, 4),
		closed: make(chan struct{}),
	}
}

func (s *fakeBridgeTunnelStream) Recv() (*pb.TunnelMessage, error) {
	select {
	case message := <-s.recv:
		return message, nil
	case <-s.closed:
		return nil, io.EOF
	case <-s.ctx.Done():
		return nil, s.ctx.Err()
	}
}

func (s *fakeBridgeTunnelStream) Send(message *pb.TunnelMessage) error {
	select {
	case s.sent <- proto.Clone(message).(*pb.TunnelMessage):
		return nil
	case <-s.closed:
		return io.ErrClosedPipe
	case <-s.ctx.Done():
		return s.ctx.Err()
	}
}

func (s *fakeBridgeTunnelStream) stop() {
	s.closeOnce.Do(func() { close(s.closed) })
}

func (s *fakeBridgeTunnelStream) SetHeader(metadata.MD) error { return nil }

func (s *fakeBridgeTunnelStream) SendHeader(metadata.MD) error { return nil }

func (s *fakeBridgeTunnelStream) SetTrailer(metadata.MD) {}

func (s *fakeBridgeTunnelStream) Context() context.Context { return s.ctx }

func (s *fakeBridgeTunnelStream) SendMsg(message any) error {
	tunnelMessage, ok := message.(*pb.TunnelMessage)
	if !ok {
		return io.ErrUnexpectedEOF
	}
	return s.Send(tunnelMessage)
}

func (s *fakeBridgeTunnelStream) RecvMsg(message any) error {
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

func TestBridgeTunnelWebSocketToStreamAndSignalsDone(t *testing.T) {
	bridge := newBridgeTest(t, "ws-to-stream")
	bridge.webSocket.reads <- fakeWebSocketRead{messageType: websocket.BinaryMessage, data: []byte("from-websocket")}

	message := receiveBridgeStreamMessage(t, bridge.stream.sent)
	if got, want := message.GetSessionId(), "ws-to-stream"; got != want {
		t.Fatalf("stream session id = %q, want %q", got, want)
	}
	if got, want := string(message.GetData()), "from-websocket"; got != want {
		t.Fatalf("stream data = %q, want %q", got, want)
	}

	bridge.webSocket.reads <- fakeWebSocketRead{err: io.EOF}
	closeMessage := receiveBridgeStreamMessage(t, bridge.stream.sent)
	if !closeMessage.GetClose() {
		t.Fatal("websocket EOF did not send a tunnel close message")
	}

	assertWaiterDone(t, bridge.waiter)
	bridge.wait(t)
}

func TestBridgeTunnelStreamToWebSocketAndNormalClose(t *testing.T) {
	timerStarted := make(chan struct{})
	timeout := make(chan time.Time)
	bridge := newBridgeTestWithCloseTimerFactory(t, "stream-to-ws", func() (<-chan time.Time, func()) {
		close(timerStarted)
		return timeout, func() {}
	})
	bridge.stream.recv <- &pb.TunnelMessage{SessionId: "stream-to-ws", Data: []byte("from-stream")}

	write := receiveWebSocketWrite(t, bridge.webSocket.writes)
	if got, want := write.messageType, websocket.BinaryMessage; got != want {
		t.Fatalf("websocket message type = %d, want %d", got, want)
	}
	if got, want := string(write.data), "from-stream"; got != want {
		t.Fatalf("websocket data = %q, want %q", got, want)
	}

	bridge.stream.recv <- &pb.TunnelMessage{SessionId: "stream-to-ws", Close: true}
	closeWrite := receiveWebSocketWrite(t, bridge.webSocket.writes)
	if got, want := closeWrite.messageType, websocket.CloseMessage; got != want {
		t.Fatalf("websocket message type = %d, want close message %d", got, want)
	}
	if len(closeWrite.data) != 2 {
		t.Fatalf("normal close payload length = %d, want 2", len(closeWrite.data))
	}
	if got, want := int(binary.BigEndian.Uint16(closeWrite.data)), websocket.CloseNormalClosure; got != want {
		t.Fatalf("websocket close code = %d, want %d", got, want)
	}
	select {
	case <-timerStarted:
	case <-time.After(time.Second):
		t.Fatal("bridge did not start close handshake timer")
	}
	select {
	case <-bridge.waiter.result:
		t.Fatal("session completed before peer close response")
	default:
	}
	if calls := bridge.webSocket.closeCalls.Load(); calls != 0 {
		t.Fatalf("websocket Close() calls before peer close response = %d, want 0", calls)
	}

	bridge.webSocket.reads <- fakeWebSocketRead{err: &websocket.CloseError{
		Code: websocket.CloseNormalClosure,
		Text: "done",
	}}
	assertWaiterDone(t, bridge.waiter)
	bridge.wait(t)
	if calls := bridge.webSocket.closeCalls.Load(); calls != 1 {
		t.Fatalf("websocket Close() calls = %d, want 1", calls)
	}

	select {
	case extra := <-bridge.webSocket.writes:
		t.Fatalf("normal tunnel close wrote unexpected websocket frame: %+v", extra)
	default:
	}
}

func TestPumpWebSocketToTunnelHalfCloseIsIdempotentAndKeepsReading(t *testing.T) {
	webSocket := newFakeWebSocket()
	stream := newFakeBridgeTunnelStream()
	done := make(chan struct{})
	var waitGroup conc.WaitGroup
	waitGroup.Go(func() {
		pumpWebSocketToTunnel(webSocket, stream, "half-close")
		close(done)
	})
	t.Cleanup(func() {
		_ = webSocket.Close()
		stream.stop()
		waitGroup.Wait()
	})

	webSocket.reads <- fakeWebSocketRead{messageType: websocket.BinaryMessage, data: []byte("request")}
	webSocket.reads <- fakeWebSocketRead{
		messageType: websocket.TextMessage,
		data:        []byte(defs.TunnelWebSocketCloseWriteControl),
	}
	webSocket.reads <- fakeWebSocketRead{
		messageType: websocket.TextMessage,
		data:        []byte(defs.TunnelWebSocketCloseWriteControl),
	}
	webSocket.reads <- fakeWebSocketRead{messageType: websocket.TextMessage, data: []byte("unknown-control")}
	webSocket.reads <- fakeWebSocketRead{err: io.EOF}

	dataMessage := receiveBridgeStreamMessage(t, stream.sent)
	if got := string(dataMessage.GetData()); got != "request" || dataMessage.GetClose() {
		t.Fatalf("data message = %v, want request data", dataMessage)
	}
	halfClose := receiveBridgeStreamMessage(t, stream.sent)
	if !halfClose.GetClose() || len(halfClose.GetData()) != 0 {
		t.Fatalf("half-close message = %v, want empty close", halfClose)
	}
	disconnectClose := receiveBridgeStreamMessage(t, stream.sent)
	if !disconnectClose.GetClose() || len(disconnectClose.GetData()) != 0 {
		t.Fatalf("disconnect message = %v, want empty close", disconnectClose)
	}

	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("websocket input pump did not stop after disconnect")
	}
	select {
	case extra := <-stream.sent:
		t.Fatalf("duplicate or unknown control sent extra tunnel message: %v", extra)
	default:
	}
}

func TestPumpWebSocketToTunnelRejectsBinaryAfterHalfClose(t *testing.T) {
	webSocket := newFakeWebSocket()
	stream := newFakeBridgeTunnelStream()
	done := make(chan struct{})
	var waitGroup conc.WaitGroup
	waitGroup.Go(func() {
		pumpWebSocketToTunnel(webSocket, stream, "closed-writer")
		close(done)
	})
	t.Cleanup(func() {
		_ = webSocket.Close()
		stream.stop()
		waitGroup.Wait()
	})

	webSocket.reads <- fakeWebSocketRead{
		messageType: websocket.TextMessage,
		data:        []byte(defs.TunnelWebSocketCloseWriteControl),
	}
	webSocket.reads <- fakeWebSocketRead{messageType: websocket.BinaryMessage, data: []byte("late-data")}

	halfClose := receiveBridgeStreamMessage(t, stream.sent)
	if !halfClose.GetClose() || len(halfClose.GetData()) != 0 {
		t.Fatalf("half-close message = %v, want empty close", halfClose)
	}
	terminal := receiveBridgeStreamMessage(t, stream.sent)
	if !terminal.GetClose() || !strings.Contains(string(terminal.GetData()), "after close-write") {
		t.Fatalf("late binary message = %v, want terminal protocol error", terminal)
	}

	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("websocket input pump did not stop after late binary data")
	}
}

func TestBridgeTunnelHalfClosePreservesStreamResponse(t *testing.T) {
	bridge := newBridgeTest(t, "half-close-response")
	bridge.webSocket.reads <- fakeWebSocketRead{messageType: websocket.BinaryMessage, data: []byte("request")}
	bridge.webSocket.reads <- fakeWebSocketRead{
		messageType: websocket.TextMessage,
		data:        []byte(defs.TunnelWebSocketCloseWriteControl),
	}

	dataMessage := receiveBridgeStreamMessage(t, bridge.stream.sent)
	if got := string(dataMessage.GetData()); got != "request" {
		t.Fatalf("stream request = %q, want request", got)
	}
	halfClose := receiveBridgeStreamMessage(t, bridge.stream.sent)
	if !halfClose.GetClose() || len(halfClose.GetData()) != 0 {
		t.Fatalf("stream half-close = %v, want empty close", halfClose)
	}

	bridge.stream.recv <- &pb.TunnelMessage{SessionId: "half-close-response", Data: []byte("response")}
	bridge.stream.recv <- &pb.TunnelMessage{SessionId: "half-close-response", Close: true}
	response := receiveWebSocketWrite(t, bridge.webSocket.writes)
	if response.messageType != websocket.BinaryMessage || string(response.data) != "response" {
		t.Fatalf("websocket response = %+v, want binary response", response)
	}
	closeWrite := receiveWebSocketWrite(t, bridge.webSocket.writes)
	if closeWrite.messageType != websocket.CloseMessage ||
		int(binary.BigEndian.Uint16(closeWrite.data)) != websocket.CloseNormalClosure {
		t.Fatalf("websocket close = %+v, want normal close", closeWrite)
	}
	bridge.webSocket.reads <- fakeWebSocketRead{err: &websocket.CloseError{
		Code: websocket.CloseNormalClosure,
	}}
	bridge.wait(t)
}

func TestBridgeTunnelErrorCloseReason(t *testing.T) {
	tests := []struct {
		name       string
		streamData string
		wantReason string
	}{
		{
			name:       "preserves short dial error",
			streamData: "connection refused",
			wantReason: "connection refused",
		},
		{
			name:       "truncates long utf8 error safely",
			streamData: strings.Repeat("连接失败", 80),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			bridge := newBridgeTest(t, "error-close")
			bridge.stream.recv <- &pb.TunnelMessage{
				SessionId: "error-close",
				Data:      []byte(tt.streamData),
				Close:     true,
			}

			write := receiveWebSocketWrite(t, bridge.webSocket.writes)
			if got, want := write.messageType, websocket.CloseMessage; got != want {
				t.Fatalf("websocket message type = %d, want close message %d", got, want)
			}
			if len(write.data) < 2 {
				t.Fatalf("websocket close payload too short: %d", len(write.data))
			}
			if got, want := int(binary.BigEndian.Uint16(write.data[:2])), websocket.CloseInternalServerErr; got != want {
				t.Fatalf("websocket close code = %d, want %d", got, want)
			}
			reason := string(write.data[2:])
			if !utf8.ValidString(reason) {
				t.Fatalf("websocket close reason is invalid UTF-8: %q", reason)
			}
			if len(reason) > 123 {
				t.Fatalf("websocket close reason length = %d, want <= 123", len(reason))
			}
			if tt.wantReason != "" && reason != tt.wantReason {
				t.Fatalf("websocket close reason = %q, want %q", reason, tt.wantReason)
			}
			if tt.wantReason == "" && !strings.HasPrefix(tt.streamData, reason) {
				t.Fatalf("truncated close reason %q is not a prefix of original error", reason)
			}

			bridge.webSocket.reads <- fakeWebSocketRead{err: &websocket.CloseError{
				Code: websocket.CloseInternalServerErr,
				Text: reason,
			}}
			assertWaiterDone(t, bridge.waiter)
			bridge.wait(t)
		})
	}
}

func TestBridgeTunnelRealWebSocketDeliversAllDataBeforeClose(t *testing.T) {
	tests := []struct {
		name       string
		chunks     [][]byte
		closeData  []byte
		wantCode   int
		wantReason string
	}{
		{
			name: "normal close after 65537 bytes",
			chunks: [][]byte{
				bytes.Repeat([]byte("a"), 32*1024),
				bytes.Repeat([]byte("b"), 32*1024),
				[]byte("c"),
			},
			wantCode: websocket.CloseNormalClosure,
		},
		{
			name: "internal close preserves data and reason",
			chunks: [][]byte{
				bytes.Repeat([]byte("x"), 32*1024),
				bytes.Repeat([]byte("y"), 32*1024),
				[]byte("terminal-prefix"),
			},
			closeData:  []byte("connection refused"),
			wantCode:   websocket.CloseInternalServerErr,
			wantReason: "connection refused",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stream := newFakeBridgeTunnelStream()
			closeTimeout := make(chan time.Time)
			var sessionDoneCalls atomic.Int32
			serverResult := make(chan error, 1)
			upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
			server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
				conn, err := upgrader.Upgrade(writer, request, nil)
				if err != nil {
					serverResult <- err
					return
				}
				bridgeTunnelWithCloseTimerFactory(conn, stream, "real-close", func() {
					sessionDoneCalls.Add(1)
					stream.stop()
				}, func() (<-chan time.Time, func()) {
					return closeTimeout, func() {}
				})
				serverResult <- nil
			}))
			t.Cleanup(server.Close)
			t.Cleanup(stream.stop)

			conn, _, err := websocket.DefaultDialer.Dial(
				"ws"+strings.TrimPrefix(server.URL, "http"),
				nil,
			)
			if err != nil {
				t.Fatalf("dial real websocket: %v", err)
			}
			t.Cleanup(func() { _ = conn.Close() })

			var want bytes.Buffer
			for _, chunk := range tt.chunks {
				want.Write(chunk)
				stream.recv <- &pb.TunnelMessage{SessionId: "real-close", Data: chunk}
			}
			stream.recv <- &pb.TunnelMessage{
				SessionId: "real-close",
				Close:     true,
				Data:      tt.closeData,
			}
			select {
			case err := <-serverResult:
				t.Fatalf("server bridge completed before peer read the close frame: %v", err)
			case <-time.After(waiterObservationWindow):
			}
			if err := conn.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
				t.Fatalf("set real websocket read deadline: %v", err)
			}

			var got bytes.Buffer
			for {
				messageType, data, readErr := conn.ReadMessage()
				if readErr != nil {
					var closeErr *websocket.CloseError
					if !errors.As(readErr, &closeErr) {
						t.Fatalf("read real websocket: %v", readErr)
					}
					if closeErr.Code != tt.wantCode || closeErr.Text != tt.wantReason {
						t.Fatalf("websocket close = (%d, %q), want (%d, %q)",
							closeErr.Code, closeErr.Text, tt.wantCode, tt.wantReason)
					}
					break
				}
				if messageType != websocket.BinaryMessage {
					t.Fatalf("websocket message type = %d, want binary", messageType)
				}
				got.Write(data)
			}
			if !bytes.Equal(got.Bytes(), want.Bytes()) {
				t.Fatalf("websocket payload length = %d, want %d", got.Len(), want.Len())
			}

			select {
			case err := <-serverResult:
				if err != nil {
					t.Fatalf("real websocket server error: %v", err)
				}
			case <-time.After(time.Second):
				t.Fatal("real websocket bridge did not finish after peer close response")
			}
			if calls := sessionDoneCalls.Load(); calls != 1 {
				t.Fatalf("sessionDone() calls = %d, want 1", calls)
			}
		})
	}
}

func TestBridgeTunnelInputAndOutputErrorsCloseImmediately(t *testing.T) {
	tests := []struct {
		name    string
		trigger func(*bridgeTest)
	}{
		{
			name: "websocket input EOF",
			trigger: func(bridge *bridgeTest) {
				bridge.webSocket.reads <- fakeWebSocketRead{err: io.EOF}
			},
		},
		{
			name: "stream receive EOF",
			trigger: func(bridge *bridgeTest) {
				bridge.stream.stop()
			},
		},
		{
			name: "binary write error",
			trigger: func(bridge *bridgeTest) {
				bridge.webSocket.writeErrType = websocket.BinaryMessage
				bridge.webSocket.writeErr = errors.New("binary write failed")
				bridge.stream.recv <- &pb.TunnelMessage{SessionId: "immediate-error", Data: []byte("data")}
			},
		},
		{
			name: "close write error",
			trigger: func(bridge *bridgeTest) {
				bridge.webSocket.writeErrType = websocket.CloseMessage
				bridge.webSocket.writeErr = errors.New("close write failed")
				bridge.stream.recv <- &pb.TunnelMessage{SessionId: "immediate-error", Close: true}
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			timerStarted := make(chan struct{})
			bridge := newBridgeTestWithCloseTimerFactory(t, "immediate-error", func() (<-chan time.Time, func()) {
				close(timerStarted)
				return make(chan time.Time), func() {}
			})
			tt.trigger(bridge)

			assertWaiterDone(t, bridge.waiter)
			bridge.wait(t)
			if calls := bridge.sessionDoneCalls.Load(); calls != 1 {
				t.Fatalf("sessionDone() calls = %d, want 1", calls)
			}
			if calls := bridge.webSocket.closeCalls.Load(); calls != 1 {
				t.Fatalf("websocket Close() calls = %d, want 1", calls)
			}
			select {
			case <-timerStarted:
				t.Fatal("error path started close handshake timer")
			default:
			}
		})
	}
}

func TestBridgeTunnelCloseHandshakeTimeoutForcesTeardown(t *testing.T) {
	webSocket := newFakeWebSocket()
	stream := newFakeBridgeTunnelStream()
	var sessionDoneCalls atomic.Int32
	timerStarted := make(chan struct{})
	timeout := make(chan time.Time, 1)
	finished := make(chan struct{})
	var waitGroup conc.WaitGroup
	waitGroup.Go(func() {
		bridgeTunnelWithCloseTimerFactory(webSocket, stream, "close-timeout", func() {
			sessionDoneCalls.Add(1)
			stream.stop()
		}, func() (<-chan time.Time, func()) {
			close(timerStarted)
			return timeout, func() {}
		})
		close(finished)
	})
	t.Cleanup(func() {
		stream.stop()
		_ = webSocket.Close()
		waitGroup.Wait()
	})

	stream.recv <- &pb.TunnelMessage{SessionId: "close-timeout", Close: true}
	closeWrite := receiveWebSocketWrite(t, webSocket.writes)
	if closeWrite.messageType != websocket.CloseMessage {
		t.Fatalf("websocket message type = %d, want close", closeWrite.messageType)
	}
	select {
	case <-timerStarted:
	case <-time.After(time.Second):
		t.Fatal("bridge did not start close handshake timer")
	}
	if calls := sessionDoneCalls.Load(); calls != 0 {
		t.Fatalf("sessionDone() calls before timeout = %d, want 0", calls)
	}
	if calls := webSocket.closeCalls.Load(); calls != 0 {
		t.Fatalf("websocket Close() calls before timeout = %d, want 0", calls)
	}
	timeout <- time.Now()

	select {
	case <-finished:
	case <-time.After(time.Second):
		t.Fatal("bridge did not finish after close handshake timeout")
	}
	if calls := sessionDoneCalls.Load(); calls != 1 {
		t.Fatalf("sessionDone() calls = %d, want 1", calls)
	}
	if calls := webSocket.closeCalls.Load(); calls != 1 {
		t.Fatalf("websocket Close() calls = %d, want 1", calls)
	}
}

type bridgeTest struct {
	webSocket        *fakeWebSocket
	stream           *fakeBridgeTunnelStream
	waiter           *sessionWaiter
	finished         chan struct{}
	sessionDoneCalls atomic.Int32
}

func newBridgeTest(t *testing.T, sessionID string) *bridgeTest {
	t.Helper()
	return newBridgeTestWithRunner(t, sessionID, func(
		webSocket *fakeWebSocket,
		stream *fakeBridgeTunnelStream,
		sessionDone func(),
	) {
		bridgeTunnel(webSocket, stream, sessionID, sessionDone)
	})
}

func newBridgeTestWithCloseTimerFactory(
	t *testing.T,
	sessionID string,
	newTimer func() (<-chan time.Time, func()),
) *bridgeTest {
	t.Helper()
	return newBridgeTestWithRunner(t, sessionID, func(
		webSocket *fakeWebSocket,
		stream *fakeBridgeTunnelStream,
		sessionDone func(),
	) {
		bridgeTunnelWithCloseTimerFactory(webSocket, stream, sessionID, sessionDone, newTimer)
	})
}

func newBridgeTestWithRunner(
	t *testing.T,
	sessionID string,
	run func(*fakeWebSocket, *fakeBridgeTunnelStream, func()),
) *bridgeTest {
	t.Helper()

	webSocket := newFakeWebSocket()
	stream := newFakeBridgeTunnelStream()
	manager := newTestTunnelMgr(t)
	if err := manager.Reserve(sessionID, "bridge-client"); err != nil {
		t.Fatalf("failed to reserve bridge test session %q: %v", sessionID, err)
	}
	done, err := manager.Attach(sessionID, "bridge-client", stream)
	if err != nil {
		t.Fatalf("failed to attach bridge test session %q: %v", sessionID, err)
	}
	waiter := &sessionWaiter{result: done}
	finished := make(chan struct{})

	bridge := &bridgeTest{
		webSocket: webSocket,
		stream:    stream,
		waiter:    waiter,
		finished:  finished,
	}

	go func() {
		run(webSocket, stream, func() {
			bridge.sessionDoneCalls.Add(1)
			manager.Cancel(sessionID)
			stream.stop()
		})
		close(finished)
	}()

	t.Cleanup(func() {
		manager.Cancel(sessionID)
		stream.stop()
		select {
		case <-finished:
		default:
			_ = webSocket.Close()
		}
		select {
		case <-finished:
		case <-time.After(time.Second):
			t.Errorf("bridge cleanup timed out for session %q", sessionID)
		}
	})

	return bridge
}

func (b *bridgeTest) wait(t *testing.T) {
	t.Helper()
	select {
	case <-b.finished:
	case <-time.After(time.Second):
		t.Fatal("bridge did not exit")
	}
}

func receiveBridgeStreamMessage(t *testing.T, messages <-chan *pb.TunnelMessage) *pb.TunnelMessage {
	t.Helper()
	select {
	case message := <-messages:
		return message
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for tunnel stream message")
		return nil
	}
}

func receiveWebSocketWrite(t *testing.T, writes <-chan fakeWebSocketWrite) fakeWebSocketWrite {
	t.Helper()
	select {
	case write := <-writes:
		return write
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for websocket write")
		return fakeWebSocketWrite{}
	}
}

type dialControlStream struct {
	grpc.ServerStream
	sent chan *pb.MasterMessage
}

type rejectingDialControlStream struct {
	grpc.ServerStream
	events    []pb.Event
	sessionID string
}

type respondingDialControlStream struct {
	grpc.ServerStream
	app    app.Application
	events []pb.Event
}

type attachingDialControlStream struct {
	grpc.ServerStream
	app          app.Application
	stream       pb.Master_TunnelServer
	sessionID    string
	done         <-chan struct{}
	attachErr    error
	responseData []byte
}

type successfulDialControlStream struct {
	grpc.ServerStream
	app      app.Application
	sessions chan string
}

func (s *rejectingDialControlStream) Send(message *pb.MasterMessage) error {
	s.events = append(s.events, message.GetEvent())
	request := new(pb.TunnelDialRequest)
	if err := proto.Unmarshal(message.GetData(), request); err == nil {
		s.sessionID = request.GetSessionId()
	}
	return errors.New("stop after recording event")
}

func (*rejectingDialControlStream) Recv() (*pb.AgentMessage, error) {
	return nil, context.Canceled
}

func (s *respondingDialControlStream) Send(message *pb.MasterMessage) error {
	s.events = append(s.events, message.GetEvent())
	rpctest.Reply(s.app, message, &pb.AgentMessage{Event: pb.Event_EVENT_ERROR, Data: []byte("unknown event")})
	return nil
}

func (*respondingDialControlStream) Recv() (*pb.AgentMessage, error) {
	return nil, context.Canceled
}

func (s *attachingDialControlStream) Send(message *pb.MasterMessage) error {
	request := new(pb.TunnelDialRequest)
	if err := proto.Unmarshal(message.GetData(), request); err != nil {
		return err
	}
	s.sessionID = request.GetSessionId()
	s.done, s.attachErr = s.app.GetTunnelMgr().Attach(s.sessionID, "owned-client", s.stream)
	if s.responseData != nil {
		rpctest.Reply(s.app, message, &pb.AgentMessage{Data: s.responseData})
	} else {
		respondToDialControlCall(s.app, message)
	}
	return nil
}

func (*attachingDialControlStream) Recv() (*pb.AgentMessage, error) {
	return nil, context.Canceled
}

func (s *successfulDialControlStream) Send(message *pb.MasterMessage) error {
	request := new(pb.TunnelDialRequest)
	if err := proto.Unmarshal(message.GetData(), request); err != nil {
		return err
	}
	respondToDialControlCall(s.app, message)
	s.sessions <- request.GetSessionId()
	return nil
}

func (*successfulDialControlStream) Recv() (*pb.AgentMessage, error) {
	return nil, context.Canceled
}

func respondToDialControlCall(appInstance app.Application, message *pb.MasterMessage) {
	request := &pb.TunnelDialRequest{}
	_ = proto.Unmarshal(message.GetData(), request)
	response, _ := proto.Marshal(&pb.CommonResponse{Data: proto.String(request.GetSessionId())})
	rpctest.Reply(appInstance, message, &pb.AgentMessage{Data: response})
}

func (s *dialControlStream) Send(message *pb.MasterMessage) error {
	s.sent <- message
	return nil
}

func (*dialControlStream) Recv() (*pb.AgentMessage, error) {
	return nil, context.Canceled
}

func TestDialHandlerChecksAgentOwnershipBeforeStartingTunnel(t *testing.T) {
	appInstance, owner := newDialHandlerTestApp(t)
	require.NoError(t, appInstance.GetDBManager().GetDefaultDB().Create(&models.Agent{AgentID: "owned-client", Secret: "owned-secret", OwnerUserID: owner.GetUserID(), TenantID: owner.GetTenantID()}).Error)

	foreignOwner := &models.UserEntity{UserID: 2, TenantID: 1}
	require.NoError(t, appInstance.GetDBManager().GetDefaultDB().Create(&models.Agent{AgentID: "foreign-client", Secret: "foreign-secret", OwnerUserID: foreignOwner.GetUserID(), TenantID: foreignOwner.GetTenantID()}).Error)

	require.NoError(t, appInstance.GetDBManager().GetDefaultDB().Create(&models.Agent{AgentID: "foreign-tenant", Secret: "secret", OwnerUserID: owner.GetUserID(), TenantID: owner.GetTenantID() + 1}).Error)
	control := &dialControlStream{sent: make(chan *pb.MasterMessage, 1)}
	for _, id := range []string{"foreign-client", "foreign-tenant", "ghost-client"} {
		publishDialAgent(appInstance, id, control)
	}
	tests := []struct {
		name       string
		agentID    string
		target     string
		wantStatus int
		wantBody   string
	}{
		{name: "same user other tenant", agentID: "foreign-tenant", target: "?host=127.0.0.1&port=22", wantStatus: 403, wantBody: "forbidden"},
		{name: "offline Agent", agentID: "owned-client", target: "?host=127.0.0.1&port=22", wantStatus: 503, wantBody: "agent offline"},
		{
			name:       "foreign client is forbidden before upgrade or rpc",
			agentID:    "foreign-client",
			target:     "?host=127.0.0.1&port=22",
			wantStatus: http.StatusForbidden,
			wantBody:   "forbidden",
		},
		{
			name:       "ghost client is forbidden before upgrade or rpc",
			agentID:    "ghost-client",
			target:     "?host=127.0.0.1&port=22",
			wantStatus: http.StatusForbidden,
			wantBody:   "forbidden",
		},
		{
			name:       "owned client with invalid target reaches validation",
			agentID:    "owned-client",
			target:     "?host=&port=22",
			wantStatus: http.StatusBadRequest,
			wantBody:   "invalid tunnel target",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			ctx, _ := gin.CreateTestContext(recorder)
			ctx.Request = httptest.NewRequest(http.MethodGet, "/api/v2/agent/"+tt.agentID+"/tunnel/dial"+tt.target, nil)
			ctx.Params = gin.Params{{Key: "agentID", Value: tt.agentID}}
			ctx.Set(defs.UserInfoKey, owner)

			DialHandler(appInstance)(ctx)

			require.Equal(t, tt.wantStatus, recorder.Code)
			require.Contains(t, recorder.Body.String(), tt.wantBody)
			require.Zero(t, sessionCount(t, appInstance.GetTunnelMgr().(*TunnelMgr)))
			select {
			case <-control.sent:
				t.Fatal("rejected request sent control message")
			default:
			}
		})
	}
}

func TestDialHandlerChecksOriginBeforeStartingTunnel(t *testing.T) {
	tests := []struct {
		name           string
		origin         string
		wantStatus     int
		wantEventCount int
	}{
		{name: "same host origin starts client event", origin: "http://example.com", wantStatus: http.StatusBadGateway, wantEventCount: 1},
		{name: "missing origin starts client event", wantStatus: http.StatusBadGateway, wantEventCount: 1},
		{name: "cross origin is forbidden before client event", origin: "https://evil.example", wantStatus: http.StatusForbidden},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			appInstance, owner := newDialHandlerTestApp(t)
			require.NoError(t, appInstance.GetDBManager().GetDefaultDB().Create(&models.Agent{AgentID: "owned-client", Secret: "owned-secret", OwnerUserID: owner.GetUserID(), TenantID: owner.GetTenantID()}).Error)
			stream := &rejectingDialControlStream{}
			publishDialAgent(appInstance, "owned-client", stream)

			recorder := httptest.NewRecorder()
			ctx, _ := gin.CreateTestContext(recorder)
			ctx.Request = httptest.NewRequest(
				http.MethodGet,
				"/api/v2/agent/owned-client/tunnel/dial?host=127.0.0.1&port=22",
				nil,
			)
			if tt.origin != "" {
				ctx.Request.Header.Set("Origin", tt.origin)
			}
			ctx.Params = gin.Params{{Key: "agentID", Value: "owned-client"}}
			ctx.Set(defs.UserInfoKey, owner)

			DialHandler(appInstance)(ctx)

			require.Equal(t, tt.wantStatus, recorder.Code)
			require.Len(t, stream.events, tt.wantEventCount)
			if tt.wantEventCount == 0 {
				require.Zero(t, sessionCount(t, appInstance.GetTunnelMgr().(*TunnelMgr)),
					"rejected origin must not reserve or cancel a reverse tunnel session")
				require.Zero(t, countPendingDialResponses(appInstance),
					"rejected origin must not register an RPC response session")
			}
		})
	}
}

func TestDialHandlerUnsupportedAgentReturnsBadGatewayBeforeWebSocketUpgrade(t *testing.T) {
	appInstance, owner := newDialHandlerTestApp(t)
	require.NoError(t, appInstance.GetDBManager().GetDefaultDB().Create(&models.Agent{AgentID: "owned-client", Secret: "owned-secret", OwnerUserID: owner.GetUserID(), TenantID: owner.GetTenantID()}).Error)
	stream := &respondingDialControlStream{app: appInstance}
	publishDialAgent(appInstance, "owned-client", stream)

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(
		http.MethodGet,
		"/api/v2/agent/owned-client/tunnel/dial?host=127.0.0.1&port=22",
		nil,
	)
	ctx.Params = gin.Params{{Key: "agentID", Value: "owned-client"}}
	ctx.Set(defs.UserInfoKey, owner)

	DialHandler(appInstance)(ctx)

	require.Equal(t, http.StatusBadGateway, recorder.Code)
	require.Equal(t, []pb.Event{pb.Event_EVENT_START_TUNNEL_DIAL}, stream.events)
	require.Contains(t, recorder.Body.String(), "failed to start tunnel")
}

func TestDialHandlerReservesBeforeControlSendAndCancelsAfterUpgradeFailure(t *testing.T) {
	appInstance, owner := newDialHandlerTestApp(t)
	require.NoError(t, appInstance.GetDBManager().GetDefaultDB().Create(&models.Agent{AgentID: "owned-client", Secret: "owned-secret", OwnerUserID: owner.GetUserID(), TenantID: owner.GetTenantID()}).Error)
	controlStream := &attachingDialControlStream{
		app:    appInstance,
		stream: &tunnelServerStub{},
	}
	publishDialAgent(appInstance, "owned-client", controlStream)

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(
		http.MethodGet,
		"/api/v2/agent/owned-client/tunnel/dial?host=127.0.0.1&port=22",
		nil,
	)
	ctx.Params = gin.Params{{Key: "agentID", Value: "owned-client"}}
	ctx.Set(defs.UserInfoKey, owner)

	DialHandler(appInstance)(ctx)

	if controlStream.sessionID == "" {
		t.Fatal("control Send() did not receive a tunnel session")
	}
	if controlStream.attachErr != nil {
		t.Fatalf("Attach() inside control Send() error = %v; Reserve must happen first", controlStream.attachErr)
	}
	select {
	case <-controlStream.done:
	case <-time.After(time.Second):
		t.Fatal("upgrade failure did not cancel attached session")
	}
	if _, err := appInstance.GetTunnelMgr().Attach(
		controlStream.sessionID,
		"owned-client",
		&tunnelServerStub{},
	); err == nil {
		t.Fatal("upgrade failure allowed late Attach()")
	}
}

func TestDialHandlerInvalidStartResponseCancelsReservation(t *testing.T) {
	mismatch, err := proto.Marshal(&pb.CommonResponse{Data: proto.String("different-session")})
	require.NoError(t, err)
	for name, data := range map[string][]byte{"malformed": {0xff}, "session mismatch": mismatch} {
		t.Run(name, func(t *testing.T) {
			instance, owner := newDialHandlerTestApp(t)
			require.NoError(t, instance.GetDBManager().GetDefaultDB().Create(&models.Agent{AgentID: "owned-client", Secret: "secret", OwnerUserID: owner.GetUserID(), TenantID: owner.GetTenantID()}).Error)
			control := &attachingDialControlStream{app: instance, stream: &tunnelServerStub{}, responseData: data}
			publishDialAgent(instance, "owned-client", control)
			recorder := httptest.NewRecorder()
			ctx, _ := gin.CreateTestContext(recorder)
			ctx.Request = httptest.NewRequest(http.MethodGet, "/api/v2/agent/owned-client/tunnel/dial?host=127.0.0.1&port=22", nil)
			ctx.Params = gin.Params{{Key: "agentID", Value: "owned-client"}}
			ctx.Set(defs.UserInfoKey, owner)

			DialHandler(instance)(ctx)

			require.NoError(t, control.attachErr)
			require.Equal(t, http.StatusBadGateway, recorder.Code)
			require.Contains(t, recorder.Body.String(), "invalid tunnel start response")
			select {
			case <-control.done:
			default:
				t.Fatal("invalid start response left reverse stream alive")
			}
			_, err := instance.GetTunnelMgr().Attach(control.sessionID, "owned-client", &tunnelServerStub{})
			require.Error(t, err, "late stream must be rejected")
		})
	}
}

func TestDialHandlerCallAgentErrorCancelsReservation(t *testing.T) {
	appInstance, owner := newDialHandlerTestApp(t)
	require.NoError(t, appInstance.GetDBManager().GetDefaultDB().Create(&models.Agent{AgentID: "owned-client", Secret: "owned-secret", OwnerUserID: owner.GetUserID(), TenantID: owner.GetTenantID()}).Error)
	controlStream := &rejectingDialControlStream{}
	publishDialAgent(appInstance, "owned-client", controlStream)

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(
		http.MethodGet,
		"/api/v2/agent/owned-client/tunnel/dial?host=127.0.0.1&port=22",
		nil,
	)
	ctx.Params = gin.Params{{Key: "agentID", Value: "owned-client"}}
	ctx.Set(defs.UserInfoKey, owner)

	DialHandler(appInstance)(ctx)

	require.Equal(t, http.StatusBadGateway, recorder.Code)
	if controlStream.sessionID == "" {
		t.Fatal("control Send() did not receive a tunnel session")
	}
	if _, err := appInstance.GetTunnelMgr().Attach(
		controlStream.sessionID,
		"owned-client",
		&tunnelServerStub{},
	); err == nil {
		t.Fatal("CallAgent error allowed late Attach()")
	}
}

func TestDialHandlerWaitForStreamFailureUsesWebSocket1011(t *testing.T) {
	appInstance, owner := newDialHandlerTestApp(t)
	require.NoError(t, appInstance.GetDBManager().GetDefaultDB().Create(&models.Agent{AgentID: "owned-client", Secret: "owned-secret", OwnerUserID: owner.GetUserID(), TenantID: owner.GetTenantID()}).Error)
	controlStream := &successfulDialControlStream{
		app:      appInstance,
		sessions: make(chan string, 1),
	}
	publishDialAgent(appInstance, "owned-client", controlStream)

	router := gin.New()
	router.GET("/dial/:agentID", func(ctx *gin.Context) {
		ctx.Set(defs.UserInfoKey, owner)
		DialHandler(appInstance)(ctx)
	})
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)

	conn, response, err := websocket.DefaultDialer.Dial(
		"ws"+strings.TrimPrefix(server.URL, "http")+"/dial/owned-client?host=127.0.0.1&port=22",
		nil,
	)
	if err != nil {
		t.Fatalf("dial websocket: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	if response.StatusCode != http.StatusSwitchingProtocols {
		t.Fatalf("websocket status = %d, want 101", response.StatusCode)
	}

	var sessionID string
	select {
	case sessionID = <-controlStream.sessions:
	case <-time.After(time.Second):
		t.Fatal("control stream did not receive tunnel session")
	}
	appInstance.GetTunnelMgr().Cancel(sessionID)
	if err := conn.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatalf("set websocket read deadline: %v", err)
	}
	_, _, err = conn.ReadMessage()
	var closeErr *websocket.CloseError
	if !errors.As(err, &closeErr) {
		t.Fatalf("ReadMessage() error = %v, want websocket close", err)
	}
	if closeErr.Code != websocket.CloseInternalServerErr {
		t.Fatalf("websocket close code = %d, want 1011", closeErr.Code)
	}
}

func TestParseDialTarget(t *testing.T) {
	tests := []struct {
		name    string
		query   string
		want    dialTarget
		wantErr bool
	}{
		{
			name:  "defaults network to tcp",
			query: "?host=127.0.0.1&port=1",
			want:  dialTarget{network: "tcp", host: "127.0.0.1", port: 1},
		},
		{
			name:  "accepts explicit network and maximum port",
			query: "?net=udp&host=example.com&port=65535",
			want:  dialTarget{network: "udp", host: "example.com", port: 65535},
		},
		{name: "rejects empty host", query: "?port=22", wantErr: true},
		{name: "rejects empty port", query: "?host=localhost", wantErr: true},
		{name: "rejects non numeric port", query: "?host=localhost&port=22x", wantErr: true},
		{name: "rejects zero port", query: "?host=localhost&port=0", wantErr: true},
		{name: "rejects negative port", query: "?host=localhost&port=-1", wantErr: true},
		{name: "rejects port above maximum", query: "?host=localhost&port=65536", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
			ctx.Request = httptest.NewRequest(http.MethodGet, "/dial"+tt.query, nil)

			got, err := parseDialTarget(ctx)
			if tt.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tt.want, got)
		})
	}
}

func TestDialHandlerRequestCancelRejectsLateReverseStream(t *testing.T) {
	appInstance, owner := newDialHandlerTestApp(t)
	require.NoError(t, appInstance.GetDBManager().GetDefaultDB().Create(&models.Agent{AgentID: "owned-client", Secret: "owned-secret", OwnerUserID: owner.GetUserID(), TenantID: owner.GetTenantID()}).Error)
	controlStream := &dialControlStream{sent: make(chan *pb.MasterMessage, 1)}
	publishDialAgent(appInstance, "owned-client", controlStream)

	requestCtx, cancel := context.WithCancel(context.Background())
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(
		http.MethodGet,
		"/api/v2/agent/owned-client/tunnel/dial?host=127.0.0.1&port=22",
		nil,
	).WithContext(requestCtx)
	ctx.Params = gin.Params{{Key: "agentID", Value: "owned-client"}}
	ctx.Set(defs.UserInfoKey, owner)

	finished := make(chan struct{})
	var waitGroup conc.WaitGroup
	waitGroup.Go(func() {
		DialHandler(appInstance)(ctx)
		close(finished)
	})

	request := receiveDialControlRequest(t, controlStream.sent)
	dialRequest := new(pb.TunnelDialRequest)
	require.NoError(t, proto.Unmarshal(request.GetData(), dialRequest))
	if dialRequest.GetSessionId() == "" {
		t.Fatal("dial control request has empty tunnel session id")
	}
	cancel()

	select {
	case <-finished:
	case <-time.After(time.Second):
		rpctest.Reply(appInstance, request, &pb.AgentMessage{})
		<-finished
		waitGroup.Wait()
		t.Fatal("DialHandler() did not return after HTTP request cancellation")
	}
	waitGroup.Wait()

	if _, err := appInstance.GetTunnelMgr().Attach(
		dialRequest.GetSessionId(),
		"owned-client",
		&tunnelServerStub{},
	); err == nil {
		t.Fatal("late reverse stream was accepted after HTTP request cancellation")
	}
	if _, err := appInstance.GetTunnelMgr().WaitForStream(context.Background(), dialRequest.GetSessionId()); err == nil {
		t.Fatal("late canceled reverse stream became available")
	}
}

func TestDialUpgraderOriginPolicy(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET("/ws", func(ctx *gin.Context) {
		upgrader := dialUpgrader(ctx)
		conn, err := upgrader.Upgrade(ctx.Writer, ctx.Request, nil)
		if err == nil {
			_ = conn.Close()
		}
	})
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	webSocketURL := "ws" + strings.TrimPrefix(server.URL, "http") + "/ws"

	tests := []struct {
		name         string
		origin       string
		subprotocols []string
		wantStatus   int
	}{
		{name: "rejects malicious origin", origin: "https://evil.example", wantStatus: http.StatusForbidden},
		{name: "rejects invalid origin", origin: "://invalid", wantStatus: http.StatusForbidden},
		{name: "accepts same host origin", origin: server.URL, wantStatus: http.StatusSwitchingProtocols},
		{
			name:         "accepts missing origin without reflecting subprotocol",
			subprotocols: []string{"undefined-tunnel-protocol"},
			wantStatus:   http.StatusSwitchingProtocols,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			header := http.Header{}
			if tt.origin != "" {
				header.Set("Origin", tt.origin)
			}
			dialer := websocket.Dialer{Subprotocols: tt.subprotocols}
			conn, response, err := dialer.Dial(webSocketURL, header)
			if conn != nil {
				defer conn.Close()
			}

			if response == nil {
				t.Fatalf("websocket handshake returned no HTTP response: %v", err)
			}
			if response.StatusCode != tt.wantStatus {
				t.Fatalf("websocket handshake status = %d, want %d (error: %v)", response.StatusCode, tt.wantStatus, err)
			}
			if tt.wantStatus == http.StatusSwitchingProtocols {
				if err != nil {
					t.Fatalf("websocket handshake failed: %v", err)
				}
				if got := conn.Subprotocol(); got != "" {
					t.Fatalf("server reflected undefined websocket subprotocol %q", got)
				}
			} else if err == nil {
				t.Fatal("forbidden websocket origin unexpectedly upgraded")
			}
		})
	}
}

func TestDialHandlerWritesFinalStructuredAudit(t *testing.T) {
	appInstance, owner := newDialHandlerTestApp(t)
	require.NoError(t, appInstance.GetDBManager().GetDefaultDB().Create(&models.Agent{AgentID: "owned-client", Secret: "owned-secret", OwnerUserID: owner.GetUserID(), TenantID: owner.GetTenantID()}).Error)
	foreignOwner := &models.UserEntity{UserID: 2, TenantID: 1}
	require.NoError(t, appInstance.GetDBManager().GetDefaultDB().Create(&models.Agent{AgentID: "foreign-client", Secret: "foreign-secret", OwnerUserID: foreignOwner.GetUserID(), TenantID: foreignOwner.GetTenantID()}).Error)

	originalHooks := logger.Instance().ReplaceHooks(make(logrus.LevelHooks))
	hook := logrustest.NewLocal(logger.Instance())
	t.Cleanup(func() { logger.Instance().ReplaceHooks(originalHooks) })
	tests := []struct {
		name        string
		agentID     string
		query       string
		origin      string
		wantStage   string
		wantOutcome string
	}{
		{
			name:        "ownership rejection",
			agentID:     "foreign-client",
			query:       "?host=127.0.0.1&port=22",
			wantStage:   "ownership",
			wantOutcome: "forbidden",
		},
		{
			name:        "target rejection",
			agentID:     "owned-client",
			query:       "?host=&port=22",
			wantStage:   "target",
			wantOutcome: "invalid_target",
		},
		{
			name:        "origin rejection",
			agentID:     "owned-client",
			query:       "?host=127.0.0.1&port=22",
			origin:      "https://evil.example",
			wantStage:   "origin",
			wantOutcome: "forbidden_origin",
		},
		{
			name:        "offline client",
			agentID:     "owned-client",
			query:       "?host=127.0.0.1&port=22",
			wantStage:   "agent_event",
			wantOutcome: "agent_unavailable",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			hook.Reset()
			recorder := httptest.NewRecorder()
			ctx, _ := gin.CreateTestContext(recorder)
			ctx.Request = httptest.NewRequest(http.MethodGet, "/dial/"+tt.agentID+tt.query, nil)
			if tt.origin != "" {
				ctx.Request.Header.Set("Origin", tt.origin)
			}
			ctx.Params = gin.Params{{Key: "agentID", Value: tt.agentID}}
			ctx.Set(defs.UserInfoKey, owner)

			DialHandler(appInstance)(ctx)

			entry := findDialAuditEntry(t, hook.AllEntries())
			require.Equal(t, "reject", entry.Data["decision"])
			require.Equal(t, tt.wantOutcome, entry.Data["outcome"])
			require.Equal(t, tt.wantStage, entry.Data["stage"])
			require.Equal(t, tt.agentID, entry.Data["agent_id"])
			require.EqualValues(t, owner.GetUserID(), entry.Data["user_id"])
			for _, forbiddenField := range []string{"token", "secret", "client_secret"} {
				if _, ok := entry.Data[forbiddenField]; ok {
					t.Fatalf("audit contains forbidden field %q", forbiddenField)
				}
			}
		})
	}
}

func newDialHandlerTestApp(t *testing.T) (app.Application, models.UserInfo) {
	t.Helper()

	db, err := gorm.Open(sqlite.Open(":memory:?_pragma=foreign_keys(1)"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, db.AutoMigrate(&models.Agent{}))

	dbManager := models.NewDBManager(defs.DBTypeSQLite3)
	dbManager.SetDB(defs.DBTypeSQLite3, defs.DBRoleDefault, db)

	appInstance := app.NewApp()
	appInstance.SetDBManager(dbManager)
	rpctest.NewBindings(t, appInstance)
	appInstance.SetAgentRecvMap(&sync.Map{})
	appInstance.SetTunnelMgr(NewTunnelMgr())

	return appInstance, &models.UserEntity{UserID: 1, TenantID: 1}
}

func receiveDialControlRequest(t *testing.T, sent <-chan *pb.MasterMessage) *pb.MasterMessage {
	t.Helper()
	select {
	case request := <-sent:
		return request
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for tunnel dial control request")
		return nil
	}
}

func findDialAuditEntry(t *testing.T, entries []*logrus.Entry) *logrus.Entry {
	t.Helper()
	for _, entry := range entries {
		if entry.Message == "tunnel dial audit" {
			return entry
		}
	}
	t.Fatal("final structured tunnel dial audit entry not found")
	return nil
}

func countPendingDialResponses(appInstance app.Application) int {
	count := 0
	appInstance.GetAgentRecvMap().Range(func(_, _ any) bool {
		count++
		return true
	})
	return count
}

func publishDialAgent(instance app.Application, agentID string, stream pb.Master_ConnectServer) *defs.Connector {
	connector := rpctest.NewConnector(agentID, stream)
	connector.AgentID = agentID
	rpctest.For(instance).Publish(connector)
	return connector
}

func TestDialHandlerAgentLifecycle(t *testing.T) {
	for _, mode := range []string{"request canceled during startup", "connector replaced during startup", "connector replaced during bridge"} {
		t.Run(mode, func(t *testing.T) {
			instance, owner := newDialHandlerTestApp(t)
			require.NoError(t, instance.GetDBManager().GetDefaultDB().Create(&models.Agent{AgentID: "agent-a", Secret: "secret", OwnerUserID: owner.GetUserID(), TenantID: owner.GetTenantID(), DesiredState: pb.AgentDesiredState_AGENT_DESIRED_STATE_STOPPED}).Error)
			control := &dialControlStream{sent: make(chan *pb.MasterMessage, 1)}
			publishDialAgent(instance, "agent-a", control)
			router := gin.New()
			finished := make(chan struct{})
			router.GET("/api/v2/agent/:agentID/tunnel/dial", func(c *gin.Context) { defer close(finished); c.Set(defs.UserInfoKey, owner); DialHandler(instance)(c) })
			server := httptest.NewServer(router)
			defer server.Close()
			requestCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			browser := make(chan *websocket.Conn, 1)
			transport := make(chan net.Conn, 1)
			dialer := *websocket.DefaultDialer
			dialer.NetDialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
				conn, err := (&net.Dialer{}).DialContext(ctx, network, address)
				if err == nil {
					transport <- conn
				}
				return conn, err
			}
			go func() {
				conn, _, _ := dialer.DialContext(requestCtx, "ws"+strings.TrimPrefix(server.URL, "http")+"/api/v2/agent/agent-a/tunnel/dial?host=127.0.0.1&port=22", nil)
				browser <- conn
			}()
			request := receiveDialControlRequest(t, control.sent)
			socket := <-transport
			defer socket.Close()
			payload := &pb.TunnelDialRequest{}
			require.NoError(t, proto.Unmarshal(request.Data, payload))
			reverse := newFakeBridgeTunnelStream()
			done, err := instance.GetTunnelMgr().Attach(payload.SessionId, "agent-a", reverse)
			require.NoError(t, err)
			var workers conc.WaitGroup
			workers.Go(func() { <-done; reverse.stop() })
			defer func() { instance.GetTunnelMgr().Cancel(payload.SessionId); workers.Wait() }()
			var conn *websocket.Conn
			if mode == "connector replaced during bridge" {
				respondToDialControlCall(instance, request)
				select {
				case conn = <-browser:
				case <-time.After(time.Second):
					t.Fatal("websocket not upgraded")
				}
				require.NotNil(t, conn)
				defer conn.Close()
				require.NoError(t, conn.WriteMessage(websocket.BinaryMessage, []byte("request")))
				require.Equal(t, []byte("request"), receiveBridgeStreamMessage(t, reverse.sent).Data)
			}
			replacement := &dialControlStream{sent: make(chan *pb.MasterMessage, 1)}
			if mode == "request canceled during startup" {
				// DialContext does not close an established socket while awaiting the HTTP upgrade.
				require.NoError(t, socket.Close())
			} else {
				publishDialAgent(instance, "agent-a", replacement)
			}
			select {
			case <-done:
			case <-time.After(time.Second):
				t.Fatal("old reservation survived disconnect")
			}
			select {
			case <-finished:
			case <-time.After(time.Second):
				t.Fatal("dial handler did not exit")
			}
			_, err = instance.GetTunnelMgr().Attach(payload.SessionId, "agent-a", reverse)
			require.Error(t, err, "late stream must be rejected")
			select {
			case <-replacement.sent:
				t.Fatal("old request replayed on new control connection")
			default:
			}
			if conn == nil {
				select {
				case pending := <-browser:
					if pending != nil {
						pending.Close()
					}
				case <-time.After(time.Second):
					t.Fatal("pending handshake did not end")
				}
			}
		})
	}
}
