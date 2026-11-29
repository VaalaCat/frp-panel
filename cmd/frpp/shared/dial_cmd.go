package shared

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/VaalaCat/frp-panel/conf"
	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/utils/logger"
	"github.com/gorilla/websocket"
	"github.com/sourcegraph/conc"
	"github.com/sourcegraph/conc/pool"
	"github.com/spf13/cobra"
)

const (
	maxHandshakeErrorBodyBytes    = 64 * 1024
	redactedCredentialPlaceholder = "[REDACTED]"
)

type dialWebSocket interface {
	ReadMessage() (int, []byte, error)
	WriteMessage(int, []byte) error
	Close() error
}

type dialWebSocketFunc func(context.Context, string, http.Header) (dialWebSocket, *http.Response, error)

type dialCommandOptions struct {
	target  string
	network string
	listen  string
	token   string
	apiURL  string
}

type dialCommandRuntime struct {
	dial   dialWebSocketFunc
	listen func(string, string) (net.Listener, error)
	report func(context.Context, error)
}

type dialPumpDirection uint8

const (
	dialPumpFromInput dialPumpDirection = iota
	dialPumpFromWebSocket
)

type dialPumpResult struct {
	direction dialPumpDirection
	err       error
}

func NewDialCmd(cfg conf.Config) *cobra.Command {
	return newDialCmd(cfg, dialCommandRuntime{})
}

func newDialCmd(cfg conf.Config, runtime dialCommandRuntime) *cobra.Command {
	completeAgentAPIConfig(&cfg)
	options := dialCommandOptions{
		network: "tcp",
		apiURL:  cfg.Agent.APIURL,
	}
	runtime = runtime.withDefaults()

	cmd := &cobra.Command{
		Use:   "dial <agentID>",
		Short: "dial a target through a managed Agent",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			runOptions := options
			if !cmd.Flags().Changed("api") {
				cfg := commandConfig(cmd, cfg)
				completeAgentAPIConfig(&cfg)
				runOptions.apiURL = cfg.Agent.APIURL
			}
			if !cmd.Flags().Changed("token") {
				runOptions.token = os.Getenv("FRPP_TOKEN")
			}
			err := runDialCommand(
				cmd.Context(),
				dialInputReadCloser(cmd.InOrStdin()),
				cmd.OutOrStdout(),
				args[0],
				runOptions,
				runtime,
			)
			return redactDialToken(err, runOptions.token)
		},
	}

	cmd.Flags().StringVar(&options.target, "target", "", "target host and port")
	cmd.Flags().StringVar(&options.network, "net", options.network, "target network")
	cmd.Flags().StringVar(&options.listen, "listen", "", "local listen address; empty uses stdio")
	cmd.Flags().StringVar(&options.token, "token", options.token, "tunnel bearer token (default FRPP_TOKEN)")
	cmd.Flags().StringVar(&options.apiURL, "api", options.apiURL, "master API URL")
	_ = cmd.MarkFlagRequired("target")

	return cmd
}

func (runtime dialCommandRuntime) withDefaults() dialCommandRuntime {
	if runtime.dial == nil {
		runtime.dial = defaultDialWebSocket
	}
	if runtime.listen == nil {
		runtime.listen = net.Listen
	}
	if runtime.report == nil {
		runtime.report = func(ctx context.Context, err error) {
			logger.Logger(ctx).WithError(err).Error("dial local connection failed")
		}
	}
	return runtime
}

func runDialCommand(
	ctx context.Context,
	input io.ReadCloser,
	output io.Writer,
	agentID string,
	options dialCommandOptions,
	runtime dialCommandRuntime,
) error {
	if agentID == "" {
		return fmt.Errorf("Agent ID is required")
	}
	if options.token == "" {
		return fmt.Errorf("token is required: use --token or FRPP_TOKEN")
	}

	host, port, err := parseDialCommandTarget(options.target)
	if err != nil {
		return err
	}
	if options.network == "" {
		options.network = "tcp"
	}
	endpoint, err := buildTunnelDialURL(options.apiURL, agentID, host, port, options.network)
	if err != nil {
		return err
	}
	connect := func(connectCtx context.Context) (dialWebSocket, error) {
		return openTunnelWebSocket(connectCtx, endpoint, options.token, runtime.dial)
	}

	if options.listen == "" {
		return runDialStdio(ctx, input, output, connect)
	}
	return runDialListen(ctx, options.listen, options.token, runtime, connect)
}

func runDialStdio(
	ctx context.Context,
	input io.ReadCloser,
	output io.Writer,
	connect func(context.Context) (dialWebSocket, error),
) error {
	conn, err := connect(ctx)
	if err != nil {
		_ = input.Close()
		return err
	}
	defer conn.Close()
	return bridgeDialStreams(ctx, input, output, conn)
}

func runDialListen(
	ctx context.Context,
	address string,
	token string,
	runtime dialCommandRuntime,
	connect func(context.Context) (dialWebSocket, error),
) error {
	normalizedAddress, err := normalizeDialListenAddress(address)
	if err != nil {
		return err
	}
	listener, err := runtime.listen("tcp", normalizedAddress)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", normalizedAddress, err)
	}

	return serveDialListener(ctx, listener, connect, func(connectionErr error) {
		runtime.report(ctx, redactDialToken(connectionErr, token))
	})
}

func dialInputReadCloser(input io.Reader) io.ReadCloser {
	if closer, ok := input.(io.ReadCloser); ok {
		return closer
	}
	return io.NopCloser(input)
}

func parseDialCommandTarget(target string) (string, uint16, error) {
	host, rawPort, err := net.SplitHostPort(target)
	if err != nil {
		return "", 0, fmt.Errorf("invalid target %q: %w", target, err)
	}
	if host == "" {
		return "", 0, fmt.Errorf("target host is required")
	}

	port, err := parseDialPort(rawPort)
	if err != nil {
		return "", 0, fmt.Errorf("invalid target port: %w", err)
	}
	return host, port, nil
}

func parseDialPort(rawPort string) (uint16, error) {
	port, err := strconv.ParseUint(rawPort, 10, 16)
	if err != nil || port == 0 {
		return 0, fmt.Errorf("port must be between 1 and 65535")
	}
	return uint16(port), nil
}

func buildTunnelDialURL(apiURL, agentID, host string, port uint16, network string) (string, error) {
	endpoint, err := url.Parse(apiURL)
	if err != nil {
		return "", fmt.Errorf("invalid API URL: %w", err)
	}
	if endpoint.Host == "" || !endpoint.IsAbs() {
		return "", fmt.Errorf("invalid API URL: absolute URL with host is required")
	}

	switch endpoint.Scheme {
	case "http":
		endpoint.Scheme = "ws"
	case "https":
		endpoint.Scheme = "wss"
	default:
		return "", fmt.Errorf("unsupported API URL scheme %q: use http or https", endpoint.Scheme)
	}

	basePath := strings.TrimSuffix(endpoint.Path, "/")
	baseEscapedPath := strings.TrimSuffix(endpoint.EscapedPath(), "/")
	endpoint.Path = basePath + "/api/v2/agent/" + agentID + "/tunnel/dial"
	endpoint.RawPath = baseEscapedPath + "/api/v2/agent/" + url.PathEscape(agentID) + "/tunnel/dial"
	endpoint.Fragment = ""

	query := url.Values{}
	query.Set("host", host)
	query.Set("port", strconv.FormatUint(uint64(port), 10))
	query.Set("net", network)
	endpoint.RawQuery = query.Encode()

	return endpoint.String(), nil
}

func normalizeDialListenAddress(address string) (string, error) {
	if !strings.Contains(address, ":") {
		port, err := parseDialPort(address)
		if err != nil {
			return "", fmt.Errorf("invalid listen address %q: %w", address, err)
		}
		return net.JoinHostPort("127.0.0.1", strconv.FormatUint(uint64(port), 10)), nil
	}

	host, rawPort, err := net.SplitHostPort(address)
	if err != nil {
		return "", fmt.Errorf("invalid listen address %q: %w", address, err)
	}
	port, err := parseDialPort(rawPort)
	if err != nil {
		return "", fmt.Errorf("invalid listen address %q: %w", address, err)
	}
	if host == "" {
		host = "127.0.0.1"
	}

	return net.JoinHostPort(host, strconv.FormatUint(uint64(port), 10)), nil
}

func openTunnelWebSocket(
	ctx context.Context,
	endpoint string,
	token string,
	dial dialWebSocketFunc,
) (dialWebSocket, error) {
	header := http.Header{}
	header.Set("Authorization", "Bearer "+token)

	conn, response, err := dial(ctx, endpoint, header)
	if err == nil {
		if conn == nil {
			return nil, fmt.Errorf("websocket dial returned no connection")
		}
		return conn, nil
	}
	return nil, tunnelWebSocketDialError(err, response, token)
}

func tunnelWebSocketDialError(dialErr error, response *http.Response, token string) error {
	if response == nil {
		return redactDialToken(fmt.Errorf("websocket dial failed: %w", dialErr), token)
	}
	if response.Body == nil {
		return redactDialToken(
			fmt.Errorf("websocket handshake failed: %s: %w", response.Status, dialErr),
			token,
		)
	}
	defer response.Body.Close()

	body, bodyErr := io.ReadAll(io.LimitReader(response.Body, maxHandshakeErrorBodyBytes+1))
	truncated := len(body) > maxHandshakeErrorBodyBytes
	if truncated {
		body = body[:maxHandshakeErrorBodyBytes]
	}
	message := strings.TrimSpace(strings.ToValidUTF8(string(body), "\uFFFD"))
	if truncated {
		message += "..."
	}

	var err error
	switch {
	case bodyErr != nil:
		err = fmt.Errorf("websocket handshake failed: %s: read response body: %w", response.Status, bodyErr)
	case message != "":
		err = fmt.Errorf("websocket handshake failed: %s: %s", response.Status, message)
	default:
		err = fmt.Errorf("websocket handshake failed: %s: %w", response.Status, dialErr)
	}
	return redactDialToken(err, token)
}

func redactDialToken(err error, token string) error {
	if err == nil || token == "" || !strings.Contains(err.Error(), token) {
		return err
	}
	return errors.New(strings.ReplaceAll(err.Error(), token, redactedCredentialPlaceholder))
}

func defaultDialWebSocket(
	ctx context.Context,
	endpoint string,
	header http.Header,
) (dialWebSocket, *http.Response, error) {
	return websocket.DefaultDialer.DialContext(ctx, endpoint, header)
}

func bridgeDialStreams(
	ctx context.Context,
	input io.ReadCloser,
	output io.Writer,
	conn dialWebSocket,
) error {
	results := make(chan dialPumpResult, 2)
	var waitGroup conc.WaitGroup
	waitGroup.Go(func() {
		results <- dialPumpResult{
			direction: dialPumpFromInput,
			err:       pumpDialInput(input, conn),
		}
	})
	waitGroup.Go(func() {
		results <- dialPumpResult{
			direction: dialPumpFromWebSocket,
			err:       pumpDialWebSocket(conn, output),
		}
	})

	first, err := waitForDialPump(ctx, results)
	if err != nil {
		closeDialBridge(input, conn)
		waitGroup.Wait()
		return err
	}
	if first.direction == dialPumpFromWebSocket || first.err != nil {
		closeDialBridge(input, conn)
		waitGroup.Wait()
		return first.err
	}

	second, err := waitForDialPump(ctx, results)
	closeDialBridge(input, conn)
	waitGroup.Wait()
	if err != nil {
		return err
	}
	return second.err
}

func waitForDialPump(ctx context.Context, results <-chan dialPumpResult) (dialPumpResult, error) {
	select {
	case result := <-results:
		return result, nil
	case <-ctx.Done():
		return dialPumpResult{}, ctx.Err()
	}
}

func closeDialBridge(input io.Closer, conn dialWebSocket) {
	_ = input.Close()
	_ = conn.Close()
}

func pumpDialInput(input io.Reader, conn dialWebSocket) error {
	buffer := make([]byte, 32*1024)
	for {
		readBytes, err := input.Read(buffer)
		if readBytes > 0 {
			if writeErr := conn.WriteMessage(websocket.BinaryMessage, buffer[:readBytes]); writeErr != nil {
				return fmt.Errorf("write tunnel data: %w", writeErr)
			}
		}
		if errors.Is(err, io.EOF) {
			// behavior change: keep the WebSocket readable while half-closing target writes.
			if writeErr := conn.WriteMessage(websocket.TextMessage,
				[]byte(defs.TunnelWebSocketCloseWriteControl)); writeErr != nil {
				return fmt.Errorf("close tunnel input: %w", writeErr)
			}
			return nil
		}
		if err != nil {
			return fmt.Errorf("read tunnel input: %w", err)
		}
	}
}

func pumpDialWebSocket(conn dialWebSocket, output io.Writer) error {
	for {
		messageType, data, err := conn.ReadMessage()
		if err != nil {
			return dialWebSocketReadError(err)
		}
		if messageType != websocket.BinaryMessage {
			return fmt.Errorf("unexpected websocket message type %d: tunnel data must be binary", messageType)
		}
		if err := writeDialOutput(output, data); err != nil {
			return err
		}
	}
}

func dialWebSocketReadError(err error) error {
	var closeErr *websocket.CloseError
	if errors.As(err, &closeErr) {
		if closeErr.Code == websocket.CloseNormalClosure {
			return nil
		}
		if closeErr.Text != "" {
			return fmt.Errorf("websocket closed (%d): %s", closeErr.Code, closeErr.Text)
		}
		return fmt.Errorf("websocket closed (%d)", closeErr.Code)
	}
	return fmt.Errorf("read tunnel websocket: %w", err)
}

func writeDialOutput(output io.Writer, data []byte) error {
	for len(data) > 0 {
		written, err := output.Write(data)
		if err != nil {
			return fmt.Errorf("write tunnel output: %w", err)
		}
		if written == 0 {
			return fmt.Errorf("write tunnel output: %w", io.ErrShortWrite)
		}
		data = data[written:]
	}
	return nil
}

func serveDialListener(
	ctx context.Context,
	listener net.Listener,
	connect func(context.Context) (dialWebSocket, error),
	reportConnectionError func(error),
) error {
	serveCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer listener.Close()

	stopWatcher := make(chan struct{})
	var watcher conc.WaitGroup
	watcher.Go(func() {
		select {
		case <-ctx.Done():
			_ = listener.Close()
		case <-stopWatcher:
		}
	})
	defer func() {
		close(stopWatcher)
		watcher.Wait()
	}()

	connections := pool.New().WithContext(serveCtx)
	for {
		localConn, err := listener.Accept()
		if err != nil {
			cancel()
			_ = connections.Wait()
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("accept local dial connection: %w", err)
		}

		connections.Go(func(connectionCtx context.Context) error {
			err := serveLocalDialConnection(connectionCtx, localConn, connect)
			if err != nil && reportConnectionError != nil && !errors.Is(err, context.Canceled) {
				reportConnectionError(err)
			}
			return nil
		})
	}
}

func serveLocalDialConnection(
	ctx context.Context,
	localConn net.Conn,
	connect func(context.Context) (dialWebSocket, error),
) error {
	defer localConn.Close()

	webConn, err := connect(ctx)
	if err != nil {
		return fmt.Errorf("open tunnel websocket: %w", err)
	}
	defer webConn.Close()

	return bridgeDialStreams(ctx, localConn, localConn, webConn)
}
