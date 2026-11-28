package defs

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/VaalaCat/frp-panel/pb"
)

type Connector struct {
	AgentID      string
	SessionID    string
	ConnectedAt  time.Time
	stream       pb.Master_ConnectServer
	sendRequests chan *connectorSendRequest
	senderOnce   sync.Once
	lastSeenAt   atomic.Int64
	done         chan struct{}
	terminal     atomic.Pointer[connectorTerminal]
	terminalOnce sync.Once

	// 节点注册时上报的程序版本，在连接发布前写入，之后只读。
	ProgramVersion string
}

var (
	ErrConnectorSendNotAttempted  = errors.New("connector send not attempted")
	ErrConnectorStreamUnavailable = errors.New("connector control stream unavailable")
	ErrConnectorGenerationEnded   = errors.New("connector generation ended")
	closedConnectorDone           = closedSignal()
)

type connectorTerminal struct {
	err error
}

type connectorSendRequest struct {
	ctx     context.Context
	message *pb.MasterMessage
	state   atomic.Uint32
	result  chan connectorSendResult
}

type connectorSendResult struct {
	err        error
	panicValue any
	panicked   bool
}

const (
	// Cancellation and the sender race to own a queued request. Only the sender
	// transition permits the underlying transport call.
	connectorSendQueued uint32 = iota
	connectorSendStarted
	connectorSendCanceled
)

type ConnectorSendError struct {
	err       error
	attempted bool
}

func (e *ConnectorSendError) Error() string { return e.err.Error() }
func (e *ConnectorSendError) Unwrap() error { return e.err }
func (e *ConnectorSendError) Is(target error) bool {
	return target == ErrConnectorSendNotAttempted && !e.attempted
}

func ConnectorSendAttempted(err error) bool {
	var sendErr *ConnectorSendError
	return errors.As(err, &sendErr) && sendErr.attempted
}

func NewConnector(agentID, sessionID string, stream pb.Master_ConnectServer) *Connector {
	connectedAt := time.Now()
	connector := &Connector{
		AgentID: agentID, SessionID: sessionID, ConnectedAt: connectedAt,
		stream: stream, sendRequests: make(chan *connectorSendRequest), done: make(chan struct{}),
	}
	connector.UpdateLastSeenAt(connectedAt)
	return connector
}

func (c *Connector) Send(ctx context.Context, message *pb.MasterMessage) error {
	if c == nil || c.stream == nil {
		return &ConnectorSendError{err: ErrConnectorStreamUnavailable}
	}
	if err := c.generationEndedError(); err != nil {
		return &ConnectorSendError{err: err}
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return &ConnectorSendError{err: err}
	}
	c.senderOnce.Do(func() { go c.runSender() })
	request := &connectorSendRequest{
		ctx: ctx, message: message, result: make(chan connectorSendResult, 1),
	}
	select {
	case <-ctx.Done():
		return &ConnectorSendError{err: ctx.Err()}
	case <-c.Done():
		return &ConnectorSendError{err: c.generationEndedError()}
	case c.sendRequests <- request:
	}
	return c.waitForSend(ctx, request)
}

func (c *Connector) runSender() {
	for {
		select {
		case <-c.Done():
			return
		case request := <-c.sendRequests:
			c.sendRequest(request)
		}
	}
}

func (c *Connector) sendRequest(request *connectorSendRequest) {
	if request.ctx.Err() != nil || c.TerminalError() != nil {
		request.state.CompareAndSwap(connectorSendQueued, connectorSendCanceled)
		return
	}
	if !request.state.CompareAndSwap(connectorSendQueued, connectorSendStarted) {
		return
	}

	result := callConnectorStreamSend(c.stream, request.message)
	if result.err != nil {
		c.Terminate(result.err)
	}
	request.result <- result
}

func callConnectorStreamSend(stream pb.Master_ConnectServer, message *pb.MasterMessage) (result connectorSendResult) {
	defer func() {
		if panicValue := recover(); panicValue != nil {
			result.panicValue = panicValue
			result.panicked = true
		}
	}()
	result.err = stream.Send(message)
	return result
}

func (c *Connector) waitForSend(ctx context.Context, request *connectorSendRequest) error {
	select {
	case result := <-request.result:
		return connectorSendResultError(result)
	case <-ctx.Done():
		if result, ok := readyConnectorSendResult(request.result); ok {
			return connectorSendResultError(result)
		}
		return &ConnectorSendError{err: ctx.Err(), attempted: cancelConnectorSendRequest(request)}
	case <-c.Done():
		if result, ok := readyConnectorSendResult(request.result); ok {
			return connectorSendResultError(result)
		}
		if cancelConnectorSendRequest(request) {
			return waitForStartedConnectorSend(ctx, request)
		}
		return &ConnectorSendError{err: c.generationEndedError()}
	}
}

func waitForStartedConnectorSend(ctx context.Context, request *connectorSendRequest) error {
	select {
	case result := <-request.result:
		return connectorSendResultError(result)
	case <-ctx.Done():
		if result, ok := readyConnectorSendResult(request.result); ok {
			return connectorSendResultError(result)
		}
		return &ConnectorSendError{err: ctx.Err(), attempted: true}
	}
}

func readyConnectorSendResult(result <-chan connectorSendResult) (connectorSendResult, bool) {
	select {
	case ready := <-result:
		return ready, true
	default:
		return connectorSendResult{}, false
	}
}

func connectorSendResultError(result connectorSendResult) error {
	if result.panicked {
		panic(result.panicValue)
	}
	if result.err != nil {
		return &ConnectorSendError{err: result.err, attempted: true}
	}
	return nil
}

func cancelConnectorSendRequest(request *connectorSendRequest) bool {
	request.state.CompareAndSwap(connectorSendQueued, connectorSendCanceled)
	return request.state.Load() == connectorSendStarted
}

func (c *Connector) Terminate(err error) {
	if c == nil {
		return
	}
	if err == nil {
		err = ErrConnectorGenerationEnded
	}
	c.terminalOnce.Do(func() {
		c.terminal.Store(&connectorTerminal{err: err})
		close(c.done)
	})
}

func (c *Connector) Done() <-chan struct{} {
	if c == nil {
		return closedConnectorDone
	}
	return c.done
}

func (c *Connector) TerminalError() error {
	if c == nil {
		return ErrConnectorStreamUnavailable
	}
	terminal := c.terminal.Load()
	if terminal == nil {
		return nil
	}
	return terminal.err
}

func (c *Connector) generationEndedError() error {
	terminalErr := c.TerminalError()
	if terminalErr == nil {
		return nil
	}
	return fmt.Errorf("%w: %w", ErrConnectorGenerationEnded, terminalErr)
}

func closedSignal() <-chan struct{} {
	done := make(chan struct{})
	close(done)
	return done
}

func (c *Connector) Recv() (*pb.AgentMessage, error) {
	if c == nil || c.stream == nil {
		return nil, ErrConnectorStreamUnavailable
	}
	return c.stream.Recv()
}

func (c *Connector) Context() context.Context {
	if c == nil || c.stream == nil {
		return context.Background()
	}
	ctx := c.stream.Context()
	if ctx == nil {
		return context.Background()
	}
	return ctx
}

func (c *Connector) UpdateLastSeenAt(at time.Time) {
	c.lastSeenAt.Store(at.UnixNano())
}

func (c *Connector) GetLastSeenAt() (time.Time, bool) {
	unixNano := c.lastSeenAt.Load()
	if unixNano == 0 {
		return time.Time{}, false
	}
	return time.Unix(0, unixNano), true
}
