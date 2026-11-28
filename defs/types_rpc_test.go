package defs

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/VaalaCat/frp-panel/pb"
	"github.com/sourcegraph/conc"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
)

const connectorTestTimeout = time.Second

type connectorSendStep struct {
	started  chan struct{}
	release  chan struct{}
	finished chan struct{}
	err      error
	panic    any
}

type connectorTestStream struct {
	grpc.ServerStream
	ctx       context.Context
	steps     chan connectorSendStep
	sendCount atomic.Int32
	recv      chan *pb.AgentMessage
}

func (s *connectorTestStream) Send(*pb.MasterMessage) error {
	s.sendCount.Add(1)
	step := <-s.steps
	if step.finished != nil {
		defer close(step.finished)
	}
	if step.started != nil {
		close(step.started)
	}
	if step.release != nil {
		<-step.release
	}
	if step.panic != nil {
		panic(step.panic)
	}
	return step.err
}

func TestConnectorSendDeadlineReturnsWhileUnderlyingSendIsBlocked(t *testing.T) {
	stream := newConnectorTestStream(t)
	connector := newConnectorUnderTest(t, stream)
	started := make(chan struct{})
	release := make(chan struct{})
	finished := make(chan struct{})
	stream.steps <- connectorSendStep{started: started, release: release, finished: finished}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	result := make(chan error, 1)
	var workers conc.WaitGroup
	workers.Go(func() { result <- connector.Send(ctx, &pb.MasterMessage{}) })
	waitConnectorEvent(t, started, "blocked Send start")

	returnedBeforeRelease := false
	var sendErr error
	select {
	case sendErr = <-result:
		returnedBeforeRelease = true
	case <-time.After(100 * time.Millisecond):
	}
	close(release)
	waitConnectorEvent(t, finished, "blocked Send finish")
	if !returnedBeforeRelease {
		sendErr = waitConnectorResult(t, result)
	}
	workers.Wait()

	require.True(t, returnedBeforeRelease, "Send must stop waiting at the caller deadline")
	require.ErrorIs(t, sendErr, context.DeadlineExceeded)
	require.True(t, ConnectorSendAttempted(sendErr), "the worker entered the transport Send")
	require.Nil(t, connector.TerminalError())

	stream.steps <- connectorSendStep{}
	require.NoError(t, connector.Send(context.Background(), &pb.MasterMessage{}))
	require.Equal(t, int32(2), stream.sendCount.Load())
}

func TestConnectorQueuedDeadlineNeverSendsAfterWorkerUnblocks(t *testing.T) {
	stream := newConnectorTestStream(t)
	connector := newConnectorUnderTest(t, stream)
	firstStarted := make(chan struct{})
	firstRelease := make(chan struct{})
	stream.steps <- connectorSendStep{started: firstStarted, release: firstRelease}
	stream.steps <- connectorSendStep{}

	firstResult := make(chan error, 1)
	var workers conc.WaitGroup
	workers.Go(func() { firstResult <- connector.Send(context.Background(), &pb.MasterMessage{}) })
	waitConnectorEvent(t, firstStarted, "first Send start")

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	err := connector.Send(ctx, &pb.MasterMessage{})
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.ErrorIs(t, err, ErrConnectorSendNotAttempted)
	require.False(t, ConnectorSendAttempted(err))

	close(firstRelease)
	require.NoError(t, waitConnectorResult(t, firstResult))
	require.NoError(t, connector.Send(context.Background(), &pb.MasterMessage{}))
	workers.Wait()
	require.Equal(t, int32(2), stream.sendCount.Load(), "the timed-out queued request must never be sent late")
}

func (s *connectorTestStream) Recv() (*pb.AgentMessage, error) {
	select {
	case message := <-s.recv:
		return message, nil
	case <-s.ctx.Done():
		return nil, s.ctx.Err()
	}
}

func (s *connectorTestStream) Context() context.Context { return s.ctx }

func TestConnectorSendSerializesConcurrentCalls(t *testing.T) {
	stream := newConnectorTestStream(t)
	connector := newConnectorUnderTest(t, stream)
	firstStarted := make(chan struct{})
	firstRelease := make(chan struct{})
	stream.steps <- connectorSendStep{started: firstStarted, release: firstRelease}
	stream.steps <- connectorSendStep{}

	results := make(chan error, 2)
	var workers conc.WaitGroup
	workers.Go(func() { results <- connector.Send(context.Background(), &pb.MasterMessage{}) })
	waitConnectorEvent(t, firstStarted, "first Send start")
	workers.Go(func() { results <- connector.Send(context.Background(), &pb.MasterMessage{}) })

	select {
	case err := <-results:
		t.Fatalf("a Send returned while the first Send still held the permit: %v", err)
	default:
	}
	require.Equal(t, int32(1), stream.sendCount.Load())
	close(firstRelease)
	require.NoError(t, waitConnectorResult(t, results))
	require.NoError(t, waitConnectorResult(t, results))
	workers.Wait()
	require.Equal(t, int32(2), stream.sendCount.Load())
}

func TestConnectorSendTerminatesAfterUnderlyingErrorAndKeepsSenderUsableAfterPanic(t *testing.T) {
	t.Run("error", func(t *testing.T) {
		stream := newConnectorTestStream(t)
		connector := newConnectorUnderTest(t, stream)
		wantErr := errors.New("send failed")
		stream.steps <- connectorSendStep{err: wantErr}

		err := connector.Send(context.Background(), &pb.MasterMessage{})
		require.ErrorIs(t, err, wantErr)
		require.True(t, ConnectorSendAttempted(err))
		waitConnectorEvent(t, connector.Done(), "connector termination")
		require.ErrorIs(t, connector.TerminalError(), wantErr)

		err = connector.Send(context.Background(), nil)
		require.ErrorIs(t, err, ErrConnectorGenerationEnded)
		require.ErrorIs(t, err, ErrConnectorSendNotAttempted)
		require.ErrorIs(t, err, wantErr)
		require.False(t, ConnectorSendAttempted(err))
		require.Equal(t, int32(1), stream.sendCount.Load())
	})

	t.Run("panic", func(t *testing.T) {
		stream := newConnectorTestStream(t)
		connector := newConnectorUnderTest(t, stream)
		stream.steps <- connectorSendStep{panic: "boom"}
		stream.steps <- connectorSendStep{}

		func() {
			defer func() { require.Equal(t, "boom", recover()) }()
			_ = connector.Send(context.Background(), &pb.MasterMessage{})
		}()
		require.NoError(t, connector.Send(context.Background(), &pb.MasterMessage{}))
		require.Equal(t, int32(2), stream.sendCount.Load())
	})
}

func TestConnectorTerminateIsIdempotentAndKeepsFirstError(t *testing.T) {
	stream := newConnectorTestStream(t)
	connector := newConnectorUnderTest(t, stream)
	firstErr := errors.New("first terminal error")
	secondErr := errors.New("second terminal error")
	firstSubscriber := connector.Done()
	secondSubscriber := connector.Done()

	connector.Terminate(firstErr)
	connector.Terminate(secondErr)

	waitConnectorEvent(t, firstSubscriber, "first termination subscriber")
	waitConnectorEvent(t, secondSubscriber, "second termination subscriber")
	require.ErrorIs(t, connector.TerminalError(), firstErr)
	require.NotErrorIs(t, connector.TerminalError(), secondErr)
}

func TestConnectorSendAfterTerminationDoesNotCallStream(t *testing.T) {
	stream := newConnectorTestStream(t)
	connector := newConnectorUnderTest(t, stream)
	wantErr := errors.New("receive failed")
	connector.Terminate(wantErr)

	err := connector.Send(context.Background(), &pb.MasterMessage{})

	require.ErrorIs(t, err, ErrConnectorGenerationEnded)
	require.ErrorIs(t, err, ErrConnectorSendNotAttempted)
	require.ErrorIs(t, err, wantErr)
	require.False(t, ConnectorSendAttempted(err))
	require.Equal(t, int32(0), stream.sendCount.Load())
}

func TestConnectorSendWaitingForSenderReturnsWhenTerminated(t *testing.T) {
	stream := newConnectorTestStream(t)
	connector := newConnectorUnderTest(t, stream)
	firstStarted := make(chan struct{})
	firstRelease := make(chan struct{})
	stream.steps <- connectorSendStep{started: firstStarted, release: firstRelease}

	firstResult := make(chan error, 1)
	waitingResult := make(chan error, 1)
	var workers conc.WaitGroup
	workers.Go(func() { firstResult <- connector.Send(context.Background(), &pb.MasterMessage{}) })
	waitConnectorEvent(t, firstStarted, "first Send start")
	workers.Go(func() { waitingResult <- connector.Send(context.Background(), &pb.MasterMessage{}) })
	wantErr := errors.New("generation ended")
	connector.Terminate(wantErr)

	err := waitConnectorResult(t, waitingResult)
	require.ErrorIs(t, err, ErrConnectorGenerationEnded)
	require.ErrorIs(t, err, ErrConnectorSendNotAttempted)
	require.ErrorIs(t, err, wantErr)
	require.False(t, ConnectorSendAttempted(err))
	require.Equal(t, int32(1), stream.sendCount.Load())

	close(firstRelease)
	require.NoError(t, waitConnectorResult(t, firstResult))
	workers.Wait()
}

func TestConnectorSendCancellationBeforeAttemptDoesNotCallStream(t *testing.T) {
	stream := newConnectorTestStream(t)
	connector := newConnectorUnderTest(t, stream)
	firstStarted := make(chan struct{})
	firstRelease := make(chan struct{})
	stream.steps <- connectorSendStep{started: firstStarted, release: firstRelease}
	stream.steps <- connectorSendStep{}

	firstDone := make(chan error, 1)
	var workers conc.WaitGroup
	workers.Go(func() { firstDone <- connector.Send(context.Background(), &pb.MasterMessage{}) })
	waitConnectorEvent(t, firstStarted, "first Send start")

	for _, cancelBeforeCall := range []bool{true, false} {
		ctx, cancel := context.WithCancel(context.Background())
		if cancelBeforeCall {
			cancel()
		}
		result := make(chan error, 1)
		started := make(chan struct{})
		workers.Go(func() {
			close(started)
			result <- connector.Send(ctx, &pb.MasterMessage{})
		})
		waitConnectorEvent(t, started, "canceled Send call")
		cancel()
		err := waitConnectorResult(t, result)
		require.ErrorIs(t, err, context.Canceled)
		require.False(t, ConnectorSendAttempted(err))
	}

	require.Equal(t, int32(1), stream.sendCount.Load())
	close(firstRelease)
	require.NoError(t, waitConnectorResult(t, firstDone))
	workers.Wait()
}

func newConnectorTestStream(t *testing.T) *connectorTestStream {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	return &connectorTestStream{
		ctx: ctx, steps: make(chan connectorSendStep, 8), recv: make(chan *pb.AgentMessage, 1),
	}
}

func newConnectorUnderTest(t *testing.T, stream pb.Master_ConnectServer) *Connector {
	t.Helper()
	connector := NewConnector("client-1", "session-1", stream)
	t.Cleanup(func() { connector.Terminate(context.Canceled) })
	return connector
}

func waitConnectorEvent(t *testing.T, event <-chan struct{}, name string) {
	t.Helper()
	select {
	case <-event:
	case <-time.After(connectorTestTimeout):
		t.Fatalf("timed out waiting for %s", name)
	}
}

func waitConnectorResult(t *testing.T, result <-chan error) error {
	t.Helper()
	select {
	case err := <-result:
		return err
	case <-time.After(connectorTestTimeout):
		t.Fatal("timed out waiting for Connector.Send")
		return nil
	}
}
