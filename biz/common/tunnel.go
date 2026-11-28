package common

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/sourcegraph/conc"
)

const (
	remoteDialDisabledMessage = "remote dial is disabled, please set AGENT_FEATURES_ENABLE_REMOTE_DIAL=true to enable remote dial"
	tunnelBufferSize          = 32 * 1024
	initialTargetDialTimeout  = 10 * time.Second
	// Five seconds covers master's one-second WebSocket close grace plus transport latency.
	tunnelRemoteCompletionGrace = 5 * time.Second
)

type tunnelClientStream interface {
	Send(*pb.TunnelMessage) error
	Recv() (*pb.TunnelMessage, error)
	CloseSend() error
	Context() context.Context
}

type targetWriteHalfCloser interface {
	CloseWrite() error
}

type tunnelOpener func(context.Context) (tunnelClientStream, error)
type targetDialer func(context.Context, string, string) (net.Conn, error)

type tunnelSendRequest struct {
	message *pb.TunnelMessage
	done    chan error
}

type tunnelReceiveResult struct {
	message *pb.TunnelMessage
	err     error
}

type targetToTunnelCompletion uint8

type tunnelRemoteCompletionTimerFactory func() (<-chan time.Time, func())

const (
	targetToTunnelNeedsImmediateFinish targetToTunnelCompletion = iota
	targetTerminalCloseDeliveredWaitForRemoteCompletion
)

func StartTunnelDial(c *app.Context, req *pb.TunnelDialRequest, base *pb.AgentBase) (*pb.CommonResponse, error) {
	dialer := new(net.Dialer)
	return startTunnelDial(
		c.GetCtx(),
		c.GetApp().GetConfig().Agent.Features.EnableRemoteDial,
		req,
		base,
		func(ctx context.Context) (tunnelClientStream, error) {
			return c.GetApp().GetMasterCli().Call().Tunnel(ctx)
		},
		dialer.DialContext,
	)
}

func startTunnelDial(
	ctx context.Context,
	enabled bool,
	req *pb.TunnelDialRequest,
	base *pb.AgentBase,
	openTunnel tunnelOpener,
	dialTarget targetDialer,
) (*pb.CommonResponse, error) {
	return startTunnelDialWithTimeout(
		ctx,
		enabled,
		req,
		base,
		openTunnel,
		dialTarget,
		initialTargetDialTimeout,
	)
}

func startTunnelDialWithTimeout(
	ctx context.Context,
	enabled bool,
	req *pb.TunnelDialRequest,
	base *pb.AgentBase,
	openTunnel tunnelOpener,
	dialTarget targetDialer,
	dialTimeout time.Duration,
) (*pb.CommonResponse, error) {
	if !enabled {
		return nil, errors.New(remoteDialDisabledMessage)
	}

	network, address, err := tunnelTarget(req)
	if err != nil {
		return nil, err
	}
	if base == nil {
		return nil, errors.New("tunnel agent base is required")
	}

	streamCtx, cancel := context.WithCancel(ctx)
	stream, err := openTunnel(streamCtx)
	if err != nil {
		cancel()
		return nil, fmt.Errorf("open reverse tunnel stream: %w", err)
	}
	results := receiveTunnelResults(stream)
	if err := startTunnelStream(stream, results, base, req.GetSessionId()); err != nil {
		closeTunnelStream(stream, cancel)
		return nil, err
	}

	// behavior change: bound only the initial target dial; established tunnels retain the stream lifetime.
	dialCtx, cancelDial := context.WithTimeout(stream.Context(), dialTimeout)
	target, dialErr := dialTarget(dialCtx, network, address)
	cancelDial()
	if streamErr := stream.Context().Err(); streamErr != nil {
		// behavior change: parent cancellation wins the dial race, including when the dialer returns a connection.
		if target != nil {
			_ = target.Close()
		}
		closeTunnelStream(stream, cancel)
		return nil, fmt.Errorf("dial target: %w", streamErr)
	}
	if dialErr != nil {
		// behavior change: a dialer-provided connection is not usable when the same call returns an error.
		if target != nil {
			_ = target.Close()
		}
		// behavior change: return the session after queuing the terminal data-plane error so master can upgrade the WebSocket and deliver it.
		if sendErr := stream.Send(tunnelCloseMessage(req.GetSessionId(), dialErr)); sendErr != nil {
			closeTunnelStream(stream, cancel)
			return nil, fmt.Errorf("dial target: %v; send terminal tunnel error: %w", dialErr, sendErr)
		}
		_ = stream.CloseSend()
		go waitForTunnelEnd(results, cancel)
		return tunnelDialResponse(req.GetSessionId()), nil
	}

	go handleTunnel(stream.Context(), cancel, stream, results, target, req.GetSessionId())
	return tunnelDialResponse(req.GetSessionId()), nil
}

func tunnelTarget(req *pb.TunnelDialRequest) (string, string, error) {
	if req == nil {
		return "", "", errors.New("tunnel dial request is required")
	}
	if strings.TrimSpace(req.GetSessionId()) == "" {
		return "", "", errors.New("tunnel session id is required")
	}
	if strings.TrimSpace(req.GetHost()) == "" {
		return "", "", errors.New("tunnel target host is required")
	}
	if req.GetPort() == 0 || req.GetPort() > 65535 {
		return "", "", errors.New("tunnel target port must be between 1 and 65535")
	}

	network := req.GetNet()
	if network == "" {
		network = "tcp"
	}
	address := net.JoinHostPort(req.GetHost(), strconv.FormatUint(uint64(req.GetPort()), 10))
	return network, address, nil
}

func receiveTunnelResults(stream tunnelClientStream) <-chan tunnelReceiveResult {
	results := make(chan tunnelReceiveResult, 1)
	go func() {
		defer close(results)
		for {
			// behavior change: this goroutine is the sole owner of reverse-stream Recv calls.
			message, err := stream.Recv()
			if !sendTunnelReceiveResult(stream, results, tunnelReceiveResult{message: message, err: err}) {
				return
			}
			if err != nil {
				return
			}
		}
	}()
	return results
}

func sendTunnelReceiveResult(
	stream tunnelClientStream,
	results chan<- tunnelReceiveResult,
	result tunnelReceiveResult,
) bool {
	select {
	case results <- result:
		return true
	case <-stream.Context().Done():
		select {
		case results <- result:
			return true
		default:
			return false
		}
	}
}

func startTunnelStream(
	stream tunnelClientStream,
	results <-chan tunnelReceiveResult,
	base *pb.AgentBase,
	sessionID string,
) error {
	if err := stream.Send(&pb.TunnelMessage{Base: base, SessionId: sessionID}); err != nil {
		return fmt.Errorf("send tunnel handshake: %w", err)
	}
	result, ok := <-results
	if !ok {
		return fmt.Errorf("receive tunnel acknowledgement: %w", io.EOF)
	}
	ack, err := result.message, result.err
	if err != nil {
		return fmt.Errorf("receive tunnel acknowledgement: %w", err)
	}
	if string(ack.GetData()) != "ok" {
		return errors.New("tunnel acknowledgement failed")
	}
	return nil
}

func handleTunnel(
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
		newTunnelRemoteCompletionTimer,
	)
}

func handleTunnelWithRemoteCompletionTimerFactory(
	ctx context.Context,
	cancel context.CancelFunc,
	stream tunnelClientStream,
	results <-chan tunnelReceiveResult,
	target net.Conn,
	sessionID string,
	newRemoteCompletionTimer tunnelRemoteCompletionTimerFactory,
) {
	requests := make(chan tunnelSendRequest)
	finish := tunnelFinish(cancel, target)
	var waitGroup conc.WaitGroup
	waitGroup.Go(func() {
		completion := pumpTargetToTunnel(ctx, target, sessionID, requests)
		if completion == targetToTunnelNeedsImmediateFinish {
			finish()
			return
		}
		finishTunnelAfterRemoteCompletionOrTimeout(ctx, finish, newRemoteCompletionTimer)
	})
	waitGroup.Go(func() { pumpTunnelToTarget(ctx, results, target, sessionID, requests, finish) })
	waitGroup.Go(func() { sendTunnelMessages(ctx, stream, requests, finish) })
	waitGroup.Wait()
	_ = stream.CloseSend()
}

func finishTunnelAfterRemoteCompletionOrTimeout(
	ctx context.Context,
	finish func(),
	newRemoteCompletionTimer tunnelRemoteCompletionTimerFactory,
) {
	timeout, stopTimer := newRemoteCompletionTimer()
	defer stopTimer()
	select {
	case <-ctx.Done():
	case <-timeout:
		// behavior change: bound terminal-frame drain when the remote RPC never completes.
	}
	finish()
}

func newTunnelRemoteCompletionTimer() (<-chan time.Time, func()) {
	timer := time.NewTimer(tunnelRemoteCompletionGrace)
	return timer.C, func() { timer.Stop() }
}

func pumpTargetToTunnel(
	ctx context.Context,
	target net.Conn,
	sessionID string,
	requests chan<- tunnelSendRequest,
) targetToTunnelCompletion {
	buffer := make([]byte, tunnelBufferSize)
	for {
		readLength, err := target.Read(buffer)
		if readLength > 0 {
			data := append([]byte(nil), buffer[:readLength]...)
			if sendTunnelMessage(ctx, requests, &pb.TunnelMessage{SessionId: sessionID, Data: data}) != nil {
				return targetToTunnelNeedsImmediateFinish
			}
		}
		if err != nil {
			if ctx.Err() != nil {
				return targetToTunnelNeedsImmediateFinish
			}
			if sendErr := sendTunnelMessage(ctx, requests, tunnelCloseMessage(sessionID, cleanTunnelReadError(err))); sendErr != nil {
				return targetToTunnelNeedsImmediateFinish
			}
			// behavior change: keep the reverse stream alive until Recv observes remote RPC completion.
			return targetTerminalCloseDeliveredWaitForRemoteCompletion
		}
	}
}

func pumpTunnelToTarget(
	ctx context.Context,
	results <-chan tunnelReceiveResult,
	target net.Conn,
	sessionID string,
	requests chan<- tunnelSendRequest,
	finish func(),
) {
	defer finish()
	writeHalfClosed := false
	for result := range results {
		message, err := result.message, result.err
		if err != nil {
			return
		}
		if message.GetClose() {
			if len(message.GetData()) != 0 {
				return
			}
			// behavior change: an empty Close half-closes target writes while preserving reads.
			if writeHalfClosed {
				continue
			}
			if err := closeTunnelTargetWrite(target); err != nil {
				reportTunnelTargetError(ctx, requests, sessionID, err)
				return
			}
			writeHalfClosed = true
			continue
		}
		if writeHalfClosed {
			reportTunnelTargetError(ctx, requests, sessionID,
				errors.New("tunnel data received after target write half-close"))
			return
		}
		if err := writeTunnelTarget(target, message.GetData()); err != nil {
			reportTunnelTargetError(ctx, requests, sessionID, err)
			return
		}
	}
}

func closeTunnelTargetWrite(target net.Conn) error {
	closer, ok := target.(targetWriteHalfCloser)
	if !ok {
		return fmt.Errorf("target connection %T does not support CloseWrite", target)
	}
	if err := closer.CloseWrite(); err != nil {
		return fmt.Errorf("close target write side: %w", err)
	}
	return nil
}

func reportTunnelTargetError(
	ctx context.Context,
	requests chan<- tunnelSendRequest,
	sessionID string,
	err error,
) {
	if ctx.Err() == nil {
		_ = sendTunnelMessage(ctx, requests, tunnelCloseMessage(sessionID, err))
	}
}

func sendTunnelMessages(
	ctx context.Context,
	stream tunnelClientStream,
	requests <-chan tunnelSendRequest,
	finish func(),
) {
	defer finish()
	for {
		select {
		case request := <-requests:
			err := stream.Send(request.message)
			request.done <- err
			if err != nil {
				return
			}
		case <-ctx.Done():
			return
		}
	}
}

func sendTunnelMessage(ctx context.Context, requests chan<- tunnelSendRequest, message *pb.TunnelMessage) error {
	done := make(chan error, 1)
	select {
	case requests <- tunnelSendRequest{message: message, done: done}:
	case <-ctx.Done():
		return ctx.Err()
	}

	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func tunnelFinish(cancel context.CancelFunc, target net.Conn) func() {
	var once sync.Once
	return func() {
		once.Do(func() {
			cancel()
			_ = target.Close()
		})
	}
}

func writeTunnelTarget(target net.Conn, data []byte) error {
	for len(data) > 0 {
		written, err := target.Write(data)
		if err != nil {
			return err
		}
		if written == 0 {
			return io.ErrShortWrite
		}
		data = data[written:]
	}
	return nil
}

func cleanTunnelReadError(err error) error {
	if errors.Is(err, io.EOF) {
		return nil
	}
	return err
}

func tunnelCloseMessage(sessionID string, err error) *pb.TunnelMessage {
	message := &pb.TunnelMessage{SessionId: sessionID, Close: true}
	if err != nil {
		message.Data = []byte(err.Error())
	}
	return message
}

func tunnelDialResponse(sessionID string) *pb.CommonResponse {
	return &pb.CommonResponse{Data: &sessionID}
}

func closeTunnelStream(stream tunnelClientStream, cancel context.CancelFunc) {
	_ = stream.CloseSend()
	cancel()
}

func waitForTunnelEnd(results <-chan tunnelReceiveResult, cancel context.CancelFunc) {
	defer cancel()
	for result := range results {
		if result.err != nil {
			return
		}
	}
}
