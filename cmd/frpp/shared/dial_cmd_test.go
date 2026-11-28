package shared

import (
	"bytes"
	"context"
	"embed"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/VaalaCat/frp-panel/conf"
	"github.com/VaalaCat/frp-panel/defs"
	"github.com/gorilla/websocket"
	"github.com/sourcegraph/conc"
)

type stubDialWebSocket struct{}

func (stubDialWebSocket) ReadMessage() (int, []byte, error) { return 0, nil, io.EOF }
func (stubDialWebSocket) WriteMessage(int, []byte) error    { return nil }
func (stubDialWebSocket) Close() error                      { return nil }

type trackingReadCloser struct {
	reader io.Reader
	closed atomic.Bool
}

type blockingReadCloser struct {
	closed chan struct{}
	done   atomic.Bool
}

type failingDialListener struct {
	closed atomic.Bool
}

func (l *failingDialListener) Accept() (net.Conn, error) {
	return nil, errors.New("listener stopped")
}

func (l *failingDialListener) Close() error {
	l.closed.Store(true)
	return nil
}

func (l *failingDialListener) Addr() net.Addr {
	return &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 2222}
}

func newBlockingReadCloser() *blockingReadCloser {
	return &blockingReadCloser{closed: make(chan struct{})}
}

func (r *blockingReadCloser) Read([]byte) (int, error) {
	<-r.closed
	return 0, io.ErrClosedPipe
}

func (r *blockingReadCloser) Close() error {
	if r.done.CompareAndSwap(false, true) {
		close(r.closed)
	}
	return nil
}

func (r *trackingReadCloser) Read(data []byte) (int, error) { return r.reader.Read(data) }
func (r *trackingReadCloser) Close() error {
	r.closed.Store(true)
	return nil
}

func TestParseDialCommandTarget(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		target   string
		wantHost string
		wantPort uint16
		wantErr  bool
	}{
		{name: "IPv4", target: "127.0.0.1:22", wantHost: "127.0.0.1", wantPort: 22},
		{name: "hostname", target: "db.internal:5432", wantHost: "db.internal", wantPort: 5432},
		{name: "IPv6", target: "[2001:db8::1]:443", wantHost: "2001:db8::1", wantPort: 443},
		{name: "minimum port", target: "localhost:1", wantHost: "localhost", wantPort: 1},
		{name: "maximum port", target: "localhost:65535", wantHost: "localhost", wantPort: 65535},
		{name: "missing port", target: "localhost", wantErr: true},
		{name: "empty host", target: ":22", wantErr: true},
		{name: "zero port", target: "localhost:0", wantErr: true},
		{name: "port above range", target: "localhost:65536", wantErr: true},
		{name: "non numeric port", target: "localhost:ssh", wantErr: true},
		{name: "unbracketed IPv6", target: "2001:db8::1:443", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			host, port, err := parseDialCommandTarget(tt.target)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("parseDialCommandTarget(%q) unexpectedly succeeded", tt.target)
				}
				return
			}
			if err != nil {
				t.Fatalf("parseDialCommandTarget(%q) error = %v", tt.target, err)
			}
			if host != tt.wantHost || port != tt.wantPort {
				t.Fatalf("parseDialCommandTarget(%q) = (%q, %d), want (%q, %d)",
					tt.target, host, port, tt.wantHost, tt.wantPort)
			}
		})
	}
}

func TestBuildTunnelDialURL(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		apiURL     string
		wantScheme string
		wantErr    bool
	}{
		{name: "HTTP becomes WS", apiURL: "http://master.example/base/", wantScheme: "ws"},
		{name: "HTTPS becomes WSS", apiURL: "https://master.example", wantScheme: "wss"},
		{name: "unsupported scheme", apiURL: "ftp://master.example", wantErr: true},
		{name: "relative API URL", apiURL: "/master", wantErr: true},
		{name: "malformed API URL", apiURL: "://master", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := buildTunnelDialURL(
				tt.apiURL,
				"agent/with space?x",
				"2001:db8::1",
				443,
				"tcp+tls",
			)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("buildTunnelDialURL(%q) unexpectedly succeeded with %q", tt.apiURL, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("buildTunnelDialURL(%q) error = %v", tt.apiURL, err)
			}

			parsed, err := url.Parse(got)
			if err != nil {
				t.Fatalf("parse built URL %q: %v", got, err)
			}
			if parsed.Scheme != tt.wantScheme {
				t.Fatalf("scheme = %q, want %q", parsed.Scheme, tt.wantScheme)
			}
			wantPath := "/api/v2/agent/agent%2Fwith%20space%3Fx/tunnel/dial"
			if tt.apiURL == "http://master.example/base/" {
				wantPath = "/base/api/v2/agent/agent%2Fwith%20space%3Fx/tunnel/dial"
			}
			if parsed.EscapedPath() != wantPath {
				t.Fatalf("escaped path = %q, want %q", parsed.EscapedPath(), wantPath)
			}
			if got := parsed.Query().Get("host"); got != "2001:db8::1" {
				t.Fatalf("host query = %q, want %q", got, "2001:db8::1")
			}
			if got := parsed.Query().Get("port"); got != "443" {
				t.Fatalf("port query = %q, want 443", got)
			}
			if got := parsed.Query().Get("net"); got != "tcp+tls" {
				t.Fatalf("net query = %q, want %q", got, "tcp+tls")
			}
		})
	}
}

func TestNormalizeDialListenAddress(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		address string
		want    string
		wantErr bool
	}{
		{name: "bare port binds loopback", address: "2222", want: "127.0.0.1:2222"},
		{name: "empty host binds loopback", address: ":2222", want: "127.0.0.1:2222"},
		{name: "explicit IPv4 loopback", address: "127.0.0.1:2222", want: "127.0.0.1:2222"},
		{name: "explicit wildcard preserved", address: "0.0.0.0:2222", want: "0.0.0.0:2222"},
		{name: "explicit hostname preserved", address: "localhost:2222", want: "localhost:2222"},
		{name: "IPv6 preserved", address: "[::1]:2222", want: "[::1]:2222"},
		{name: "minimum port", address: "1", want: "127.0.0.1:1"},
		{name: "maximum port", address: ":65535", want: "127.0.0.1:65535"},
		{name: "zero port", address: "0", wantErr: true},
		{name: "port above range", address: ":65536", wantErr: true},
		{name: "non numeric port", address: "localhost:ssh", wantErr: true},
		{name: "missing port", address: "localhost", wantErr: true},
		{name: "unbracketed IPv6", address: "::1:2222", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := normalizeDialListenAddress(tt.address)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("normalizeDialListenAddress(%q) unexpectedly succeeded with %q", tt.address, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("normalizeDialListenAddress(%q) error = %v", tt.address, err)
			}
			if got != tt.want {
				t.Fatalf("normalizeDialListenAddress(%q) = %q, want %q", tt.address, got, tt.want)
			}
		})
	}
}

func TestOpenTunnelWebSocketSetsBearerAuthorization(t *testing.T) {
	t.Parallel()

	const token = "tunnel-token"
	var gotURL string
	var gotAuthorization string
	dial := func(_ context.Context, endpoint string, header http.Header) (dialWebSocket, *http.Response, error) {
		gotURL = endpoint
		gotAuthorization = header.Get("Authorization")
		return stubDialWebSocket{}, nil, nil
	}

	conn, err := openTunnelWebSocket(context.Background(), "wss://master.example/dial", token, dial)
	if err != nil {
		t.Fatalf("openTunnelWebSocket() error = %v", err)
	}
	if conn == nil {
		t.Fatal("openTunnelWebSocket() returned nil connection")
	}
	if gotURL != "wss://master.example/dial" {
		t.Fatalf("dial URL = %q, want %q", gotURL, "wss://master.example/dial")
	}
	if gotAuthorization != "Bearer "+token {
		t.Fatalf("Authorization = %q, want %q", gotAuthorization, "Bearer "+token)
	}
}

func TestOpenTunnelWebSocketReportsBoundedHandshakeBodyWithoutToken(t *testing.T) {
	t.Parallel()

	const token = "secret-tunnel-token"
	body := &trackingReadCloser{reader: strings.NewReader(
		"upstream rejected " + token + ": " + strings.Repeat("x", 70*1024) + "TAIL-MARKER",
	)}
	dial := func(context.Context, string, http.Header) (dialWebSocket, *http.Response, error) {
		return nil, &http.Response{
			Status:     "502 Bad Gateway",
			StatusCode: http.StatusBadGateway,
			Body:       body,
		}, websocket.ErrBadHandshake
	}

	_, err := openTunnelWebSocket(context.Background(), "ws://master.example/dial", token, dial)
	if err == nil {
		t.Fatal("openTunnelWebSocket() unexpectedly succeeded")
	}
	message := err.Error()
	for _, want := range []string{"502 Bad Gateway", "upstream rejected", "[REDACTED]"} {
		if !strings.Contains(message, want) {
			t.Fatalf("handshake error %q does not contain %q", message, want)
		}
	}
	if strings.Contains(message, token) {
		t.Fatalf("handshake error leaked token: %q", message)
	}
	if strings.Contains(message, "TAIL-MARKER") {
		t.Fatalf("handshake error contains body beyond read limit: %q", message)
	}
	if !body.closed.Load() {
		t.Fatal("handshake response body was not closed")
	}
}

func TestOpenTunnelWebSocketRedactsTokenFromDialError(t *testing.T) {
	t.Parallel()

	const token = "secret-tunnel-token"
	dial := func(context.Context, string, http.Header) (dialWebSocket, *http.Response, error) {
		return nil, nil, errors.New("transport failed with " + token)
	}

	_, err := openTunnelWebSocket(context.Background(), "ws://master.example/dial", token, dial)
	if err == nil {
		t.Fatal("openTunnelWebSocket() unexpectedly succeeded")
	}
	if strings.Contains(err.Error(), token) {
		t.Fatalf("dial error leaked token: %q", err)
	}
}

func TestOpenTunnelWebSocketHandlesHandshakeResponseWithoutBody(t *testing.T) {
	t.Parallel()

	dial := func(context.Context, string, http.Header) (dialWebSocket, *http.Response, error) {
		return nil, &http.Response{
			Status:     "426 Upgrade Required",
			StatusCode: http.StatusUpgradeRequired,
		}, websocket.ErrBadHandshake
	}

	_, err := openTunnelWebSocket(context.Background(), "ws://master.example/dial", "token", dial)
	if err == nil {
		t.Fatal("openTunnelWebSocket() unexpectedly succeeded")
	}
	if !strings.Contains(err.Error(), "426 Upgrade Required") {
		t.Fatalf("handshake error = %q, want HTTP status", err)
	}
}

func TestOpenTunnelWebSocketRejectsNilSuccessfulConnection(t *testing.T) {
	t.Parallel()

	dial := func(context.Context, string, http.Header) (dialWebSocket, *http.Response, error) {
		return nil, nil, nil
	}

	_, err := openTunnelWebSocket(context.Background(), "ws://master.example/dial", "token", dial)
	if err == nil {
		t.Fatal("openTunnelWebSocket() accepted a nil successful connection")
	}
}

func TestBridgeDialStreamsPumpsBinaryDataBothWays(t *testing.T) {
	t.Parallel()

	serverURL, serverResult := startDialTestWebSocketServer(t, func(conn *websocket.Conn) error {
		messageType, data, err := conn.ReadMessage()
		if err != nil {
			return fmt.Errorf("read client data: %w", err)
		}
		if messageType != websocket.BinaryMessage {
			return fmt.Errorf("client message type = %d, want binary", messageType)
		}
		if string(data) != "from-stdin" {
			return fmt.Errorf("client data = %q, want %q", data, "from-stdin")
		}
		messageType, data, err = conn.ReadMessage()
		if err != nil {
			return fmt.Errorf("read close-write control: %w", err)
		}
		if messageType != websocket.TextMessage {
			return fmt.Errorf("close-write message type = %d, want text", messageType)
		}
		if string(data) != "frp-panel.tunnel.close-write.v1" {
			return fmt.Errorf("close-write control = %q", data)
		}
		if err := conn.WriteMessage(websocket.BinaryMessage, []byte("to-stdout")); err != nil {
			return fmt.Errorf("write server data: %w", err)
		}
		return conn.WriteMessage(websocket.CloseMessage,
			websocket.FormatCloseMessage(websocket.CloseNormalClosure, "done"))
	})
	conn := dialTestWebSocket(t, serverURL)
	var output bytes.Buffer

	err := bridgeDialStreams(
		context.Background(),
		io.NopCloser(strings.NewReader("from-stdin")),
		&output,
		conn,
	)
	if err != nil {
		t.Fatalf("bridgeDialStreams() error = %v", err)
	}
	if got := output.String(); got != "to-stdout" {
		t.Fatalf("stdout = %q, want %q", got, "to-stdout")
	}
	if err := <-serverResult; err != nil {
		t.Fatalf("websocket server error = %v", err)
	}
}

func TestBridgeDialStreamsTreatsNormalRemoteCloseAsSuccessAndInterruptsInput(t *testing.T) {
	t.Parallel()

	serverURL, serverResult := startDialTestWebSocketServer(t, func(conn *websocket.Conn) error {
		return conn.WriteMessage(websocket.CloseMessage,
			websocket.FormatCloseMessage(websocket.CloseNormalClosure, "done"))
	})
	conn := dialTestWebSocket(t, serverURL)
	input := newBlockingReadCloser()
	result := make(chan error, 1)
	var waitGroup conc.WaitGroup
	waitGroup.Go(func() {
		result <- bridgeDialStreams(context.Background(), input, io.Discard, conn)
	})

	select {
	case err := <-result:
		if err != nil {
			t.Fatalf("bridgeDialStreams() error = %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("bridgeDialStreams blocked after normal remote close")
	}
	waitGroup.Wait()
	if !input.done.Load() {
		t.Fatal("bridgeDialStreams did not close blocking stdin")
	}
	if err := <-serverResult; err != nil {
		t.Fatalf("websocket server error = %v", err)
	}
}

func TestBridgeDialStreamsReturnsInternalCloseReason(t *testing.T) {
	t.Parallel()

	serverURL, serverResult := startDialTestWebSocketServer(t, func(conn *websocket.Conn) error {
		return conn.WriteMessage(websocket.CloseMessage,
			websocket.FormatCloseMessage(websocket.CloseInternalServerErr, "connection refused"))
	})
	conn := dialTestWebSocket(t, serverURL)
	input := newBlockingReadCloser()

	err := bridgeDialStreams(context.Background(), input, io.Discard, conn)
	if err == nil {
		t.Fatal("bridgeDialStreams() unexpectedly succeeded")
	}
	if !strings.Contains(err.Error(), "connection refused") {
		t.Fatalf("bridge error = %q, want close reason", err)
	}
	if !input.done.Load() {
		t.Fatal("bridgeDialStreams did not close blocking stdin")
	}
	if err := <-serverResult; err != nil {
		t.Fatalf("websocket server error = %v", err)
	}
}

func TestBridgeDialStreamsRejectsNonBinaryData(t *testing.T) {
	t.Parallel()

	serverURL, serverResult := startDialTestWebSocketServer(t, func(conn *websocket.Conn) error {
		return conn.WriteMessage(websocket.TextMessage, []byte("not tunnel data"))
	})
	conn := dialTestWebSocket(t, serverURL)
	input := newBlockingReadCloser()

	err := bridgeDialStreams(context.Background(), input, io.Discard, conn)
	if err == nil {
		t.Fatal("bridgeDialStreams() unexpectedly accepted text data")
	}
	if !strings.Contains(err.Error(), "binary") {
		t.Fatalf("bridge error = %q, want binary-frame error", err)
	}
	if err := <-serverResult; err != nil {
		t.Fatalf("websocket server error = %v", err)
	}
}

func TestServeDialListenerUsesIndependentWebSocketsAndReportsConnectionFailure(t *testing.T) {
	t.Parallel()

	serverURL, serverResult := startDialTestWebSocketServer(t, func(conn *websocket.Conn) error {
		for {
			messageType, data, err := conn.ReadMessage()
			if websocket.IsCloseError(err, websocket.CloseNormalClosure) {
				return nil
			}
			if err != nil {
				return fmt.Errorf("read echo data: %w", err)
			}
			if messageType == websocket.TextMessage &&
				string(data) == defs.TunnelWebSocketCloseWriteControl {
				return conn.WriteMessage(websocket.CloseMessage,
					websocket.FormatCloseMessage(websocket.CloseNormalClosure, "done"))
			}
			if messageType != websocket.BinaryMessage {
				return fmt.Errorf("echo message type = %d, want binary", messageType)
			}
			if err := conn.WriteMessage(websocket.BinaryMessage, data); err != nil {
				return fmt.Errorf("write echo data: %w", err)
			}
		}
	})

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen locally: %v", err)
	}
	t.Cleanup(func() { _ = listener.Close() })

	var connectionCount atomic.Int32
	connect := func(ctx context.Context) (dialWebSocket, error) {
		attempt := connectionCount.Add(1)
		if attempt == 1 {
			return nil, errors.New("first websocket unavailable")
		}
		return openTunnelWebSocket(
			ctx,
			"ws"+strings.TrimPrefix(serverURL, "http"),
			"token",
			defaultDialWebSocket,
		)
	}
	reported := make(chan error, 2)
	serveResult := make(chan error, 1)
	var waitGroup conc.WaitGroup
	waitGroup.Go(func() {
		serveResult <- serveDialListener(context.Background(), listener, connect, func(err error) {
			reported <- err
		})
	})

	failedConn, err := net.Dial("tcp", listener.Addr().String())
	if err != nil {
		t.Fatalf("dial first local connection: %v", err)
	}
	_ = failedConn.Close()
	select {
	case err := <-reported:
		if !strings.Contains(err.Error(), "first websocket unavailable") {
			t.Fatalf("reported error = %q, want first connection failure", err)
		}
	case <-time.After(time.Second):
		t.Fatal("first local connection failure was not reported")
	}

	localConn, err := net.Dial("tcp", listener.Addr().String())
	if err != nil {
		t.Fatalf("dial second local connection: %v", err)
	}
	if _, err := localConn.Write([]byte("second-connection")); err != nil {
		t.Fatalf("write second local connection: %v", err)
	}
	tcpConn, ok := localConn.(*net.TCPConn)
	if !ok {
		t.Fatalf("local connection type = %T, want *net.TCPConn", localConn)
	}
	if err := tcpConn.CloseWrite(); err != nil {
		t.Fatalf("close second local connection write side: %v", err)
	}
	response, err := io.ReadAll(localConn)
	if err != nil {
		t.Fatalf("read second local connection: %v", err)
	}
	_ = localConn.Close()
	if got := string(response); got != "second-connection" {
		t.Fatalf("second local response = %q, want %q", got, "second-connection")
	}
	if got := connectionCount.Load(); got != 2 {
		t.Fatalf("websocket connection attempts = %d, want 2", got)
	}
	if err := <-serverResult; err != nil {
		t.Fatalf("websocket echo server error = %v", err)
	}

	_ = listener.Close()
	select {
	case err := <-serveResult:
		if err == nil || !strings.Contains(err.Error(), "accept") {
			t.Fatalf("serveDialListener() error = %v, want accept error", err)
		}
	case <-time.After(time.Second):
		t.Fatal("serveDialListener did not return after listener close")
	}
	waitGroup.Wait()
}

func TestNewDialCmdUsesConfigAPIAndEnvironmentTokenForStdio(t *testing.T) {
	const token = "environment-tunnel-token"
	t.Setenv("FRPP_TOKEN", token)

	var gotAuthorization string
	var gotPath string
	var gotQuery url.Values
	serverURL, serverResult := startDialTestWebSocketServerWithRequest(t,
		func(request *http.Request, conn *websocket.Conn) error {
			gotAuthorization = request.Header.Get("Authorization")
			gotPath = request.URL.EscapedPath()
			gotQuery = request.URL.Query()
			messageType, data, err := conn.ReadMessage()
			if err != nil {
				return fmt.Errorf("read CLI data: %w", err)
			}
			if messageType != websocket.BinaryMessage || string(data) != "stdio-input" {
				return fmt.Errorf("CLI data = (%d, %q), want binary stdio-input", messageType, data)
			}
			if err := conn.WriteMessage(websocket.BinaryMessage, []byte("stdio-output")); err != nil {
				return fmt.Errorf("write CLI data: %w", err)
			}
			return conn.WriteMessage(websocket.CloseMessage,
				websocket.FormatCloseMessage(websocket.CloseNormalClosure, "done"))
		})

	cfg := conf.NewConfig()
	cfg.Agent.APIURL = serverURL
	cmd := NewDialCmd(cfg)
	cmd.SetArgs([]string{"agent/id", "--target", "[2001:db8::1]:443", "--net", "tcp+tls"})
	cmd.SetIn(strings.NewReader("stdio-input"))
	var stdout bytes.Buffer
	cmd.SetOut(&stdout)

	if err := cmd.Execute(); err != nil {
		t.Fatalf("execute dial command: %v", err)
	}
	if got := stdout.String(); got != "stdio-output" {
		t.Fatalf("dial stdout = %q, want %q", got, "stdio-output")
	}
	if gotAuthorization != "Bearer "+token {
		t.Fatalf("Authorization = %q, want %q", gotAuthorization, "Bearer "+token)
	}
	if gotPath != "/api/v2/agent/agent%2Fid/tunnel/dial" {
		t.Fatalf("request path = %q, want escaped Agent ID", gotPath)
	}
	for key, want := range map[string]string{
		"host": "2001:db8::1",
		"port": "443",
		"net":  "tcp+tls",
	} {
		if got := gotQuery.Get(key); got != want {
			t.Fatalf("query %s = %q, want %q", key, got, want)
		}
	}
	if err := <-serverResult; err != nil {
		t.Fatalf("websocket server error = %v", err)
	}
}

func TestNewDialCmdValidatesArgsTargetAndToken(t *testing.T) {
	t.Setenv("FRPP_TOKEN", "")

	tests := []struct {
		name    string
		args    []string
		wantErr string
	}{
		{name: "missing Agent ID", args: []string{"--target", "localhost:22"}, wantErr: "accepts 1 arg"},
		{name: "extra Agent ID", args: []string{"one", "two", "--target", "localhost:22"}, wantErr: "accepts 1 arg"},
		{name: "missing target", args: []string{"client-id"}, wantErr: "required flag"},
		{name: "empty token", args: []string{"client-id", "--target", "localhost:22"}, wantErr: "token is required"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cmd := NewDialCmd(conf.NewConfig())
			cmd.SetArgs(tt.args)
			cmd.SetOut(io.Discard)
			cmd.SetErr(io.Discard)
			err := cmd.Execute()
			if err == nil {
				t.Fatal("dial command unexpectedly succeeded")
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("dial command error = %q, want %q", err, tt.wantErr)
			}
		})
	}
}

func TestNewDialCmdWritesHandshakeStatusAndBodyToStderrWithoutToken(t *testing.T) {
	const token = "stderr-secret-token"
	t.Setenv("FRPP_TOKEN", token)

	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.WriteHeader(http.StatusBadGateway)
		_, _ = writer.Write([]byte("client unavailable; credential=" + token))
	}))
	t.Cleanup(server.Close)

	cfg := conf.NewConfig()
	cfg.Agent.APIURL = server.URL
	cmd := NewDialCmd(cfg)
	cmd.SetArgs([]string{"client-id", "--target", "localhost:22"})
	cmd.SetIn(strings.NewReader(""))
	cmd.SetOut(io.Discard)
	var stderr bytes.Buffer
	cmd.SetErr(&stderr)

	err := cmd.Execute()
	if err == nil {
		t.Fatal("dial command unexpectedly succeeded")
	}
	for source, message := range map[string]string{
		"returned error": err.Error(),
		"stderr":         stderr.String(),
	} {
		for _, want := range []string{"502 Bad Gateway", "client unavailable"} {
			if !strings.Contains(message, want) {
				t.Fatalf("%s %q does not contain %q", source, message, want)
			}
		}
		if strings.Contains(message, token) {
			t.Fatalf("%s leaked token: %q", source, message)
		}
	}
}

func TestNewDialCmdHelpDoesNotLeakEnvironmentToken(t *testing.T) {
	const token = "help-secret-token"
	t.Setenv("FRPP_TOKEN", token)

	cmd := NewDialCmd(conf.NewConfig())
	cmd.SetArgs([]string{"--help"})
	var output bytes.Buffer
	cmd.SetOut(&output)
	cmd.SetErr(&output)

	if err := cmd.Execute(); err != nil {
		t.Fatalf("execute dial help: %v", err)
	}
	if strings.Contains(output.String(), token) {
		t.Fatalf("dial help leaked FRPP_TOKEN: %q", output.String())
	}
}

func TestNewDialCmdNormalizesListenAddressBeforeListening(t *testing.T) {
	t.Setenv("FRPP_TOKEN", "token")

	listener := &failingDialListener{}
	var gotNetwork string
	var gotAddress string
	runtime := dialCommandRuntime{
		listen: func(network, address string) (net.Listener, error) {
			gotNetwork = network
			gotAddress = address
			return listener, nil
		},
	}
	cmd := newDialCmd(conf.NewConfig(), runtime)
	cmd.SetArgs([]string{"client-id", "--target", "localhost:22", "--listen", "2222"})
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)

	err := cmd.Execute()
	if err == nil || !strings.Contains(err.Error(), "accept") {
		t.Fatalf("dial command error = %v, want listener accept error", err)
	}
	if gotNetwork != "tcp" || gotAddress != "127.0.0.1:2222" {
		t.Fatalf("listen called with (%q, %q), want (%q, %q)",
			gotNetwork, gotAddress, "tcp", "127.0.0.1:2222")
	}
	if !listener.closed.Load() {
		t.Fatal("dial command did not close listener")
	}
}

func TestBuildCommandMountsDialSubcommand(t *testing.T) {
	t.Parallel()

	root := BuildCommand(embed.FS{})
	cmd, _, err := root.Find([]string{"dial"})
	if err != nil {
		t.Fatalf("find dial subcommand: %v", err)
	}
	if cmd == root || cmd.Name() != "dial" {
		t.Fatalf("root.Find(dial) = %q, want dial subcommand", cmd.Name())
	}
	for _, flag := range []string{"target", "net", "listen", "token", "api"} {
		if cmd.Flags().Lookup(flag) == nil {
			t.Fatalf("dial command is missing --%s", flag)
		}
	}
}

func startDialTestWebSocketServer(
	t *testing.T,
	handle func(*websocket.Conn) error,
) (string, <-chan error) {
	t.Helper()
	return startDialTestWebSocketServerWithRequest(t, func(_ *http.Request, conn *websocket.Conn) error {
		return handle(conn)
	})
}

func startDialTestWebSocketServerWithRequest(
	t *testing.T,
	handle func(*http.Request, *websocket.Conn) error,
) (string, <-chan error) {
	t.Helper()

	result := make(chan error, 16)
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		conn, err := upgrader.Upgrade(writer, request, nil)
		if err != nil {
			result <- fmt.Errorf("upgrade test websocket: %w", err)
			return
		}
		defer conn.Close()
		result <- handle(request, conn)
	}))
	t.Cleanup(server.Close)

	return server.URL, result
}

func dialTestWebSocket(t *testing.T, serverURL string) *websocket.Conn {
	t.Helper()

	endpoint := "ws" + strings.TrimPrefix(serverURL, "http")
	conn, _, err := websocket.DefaultDialer.Dial(endpoint, nil)
	if err != nil {
		t.Fatalf("dial test websocket: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}
