package common

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/test/bufconn"

	"github.com/VaalaCat/frp-panel/conf"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/utils/pty"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
)

type ptyClientTestStream struct {
	grpc.ClientStream
	ctx      context.Context
	ack      *pb.PTYServerMessage
	closes   atomic.Int32
	received chan struct{}
}

func (s *ptyClientTestStream) Send(*pb.PTYClientMessage) error { return nil }
func (s *ptyClientTestStream) Recv() (*pb.PTYServerMessage, error) {
	if s.ack != nil {
		ack := s.ack
		s.ack = nil
		return ack, nil
	}
	if s.received != nil {
		select {
		case s.received <- struct{}{}:
		default:
		}
	}
	<-s.ctx.Done()
	return nil, s.ctx.Err()
}
func (s *ptyClientTestStream) CloseSend() error { s.closes.Add(1); return nil }

type ptyBlockingTerminal struct {
	pty.PTYInterface
	reader *io.PipeReader
	writer *io.PipeWriter
	closes atomic.Int32
}

func (p *ptyBlockingTerminal) Read(data []byte) (int, error) { return p.reader.Read(data) }
func (p *ptyBlockingTerminal) Close() error {
	p.closes.Add(1)
	_ = p.writer.Close()
	return p.reader.Close()
}

func TestPTYStreamCancellation(t *testing.T) {
	t.Run("idle reads exit and close once", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		reader, writer := io.Pipe()
		terminal := &ptyBlockingTerminal{reader: reader, writer: writer}
		stream := &ptyClientTestStream{ctx: ctx, received: make(chan struct{}, 1)}
		ended := make(chan struct{})
		go func() { defer close(ended); bridgePTY(ctx, cancel, stream, terminal, "session") }()
		select {
		case <-stream.received:
		case <-time.After(time.Second):
			t.Fatal("pump did not start")
		}
		cancel()
		select {
		case <-ended:
		case <-time.After(time.Second):
			t.Fatal("idle pumps did not exit")
		}
		require.EqualValues(t, 1, terminal.closes.Load())
		require.EqualValues(t, 1, stream.closes.Load())
	})
	t.Run("startup failure cancels stream", func(t *testing.T) {
		instance := app.NewApp()
		cfg := conf.NewConfig()
		cfg.Agent.Features.EnableRemoteShell = true
		instance.SetConfig(cfg)
		stream := &ptyClientTestStream{ack: &pb.PTYServerMessage{Data: []byte("rejected")}}
		client := &ptyTestClient{stream: stream}
		instance.SetMasterCli(client)
		_, err := StartPTYConnect(app.NewContext(context.Background(), instance), &pb.StartPTYConnectRequest{SessionId: "session"}, &pb.PTYClientMessage{})
		require.Error(t, err)
		require.ErrorIs(t, stream.ctx.Err(), context.Canceled)
		require.EqualValues(t, 1, stream.closes.Load())
	})
	t.Run("disabled shell opens no stream", func(t *testing.T) {
		instance := app.NewApp()
		cfg := conf.NewConfig()
		cfg.Agent.Features.EnableRemoteShell = false
		instance.SetConfig(cfg)
		client := &ptyTestClient{}
		instance.SetMasterCli(client)
		_, err := StartPTYConnect(app.NewContext(context.Background(), instance), &pb.StartPTYConnectRequest{SessionId: "session"}, &pb.PTYClientMessage{})
		require.ErrorContains(t, err, "remote shell is disabled")
		require.Zero(t, client.calls)
	})
}

type ptyTestClient struct {
	pb.MasterClient
	stream *ptyClientTestStream
	calls  int
}

func (c *ptyTestClient) Call() pb.MasterClient { return c }
func (c *ptyTestClient) PTYConnect(ctx context.Context, _ ...grpc.CallOption) (pb.Master_PTYConnectClient, error) {
	c.calls++
	if c.stream == nil {
		return nil, errors.New("unexpected stream")
	}
	c.stream.ctx = ctx
	return c.stream, nil
}

func TestPTYStreamCancellationRealTerminal(t *testing.T) {
	terminal, err := pty.Start()
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stream := &ptyClientTestStream{ctx: ctx, received: make(chan struct{}, 1)}
	ended := make(chan struct{})
	go func() { defer close(ended); bridgePTY(ctx, cancel, stream, terminal, "session") }()
	select {
	case <-stream.received:
	case <-time.After(time.Second):
		t.Fatal("pump did not start")
	}
	cancel()
	select {
	case <-ended:
	case <-time.After(time.Second):
		t.Fatal("real terminal did not close")
	}
	require.EqualValues(t, 1, stream.closes.Load())
}

type ptyDrainServer struct {
	pb.UnimplementedMasterServer
	readOutput <-chan struct{}
	received   chan []byte
}

func (s *ptyDrainServer) PTYConnect(stream pb.Master_PTYConnectServer) error {
	select {
	case <-s.readOutput:
	case <-stream.Context().Done():
		return stream.Context().Err()
	}
	var output []byte
	for {
		message, err := stream.Recv()
		if err == io.EOF {
			s.received <- output
			return nil
		}
		if err != nil {
			return err
		}
		output = append(output, message.GetData()...)
	}
}

type ptyOutputTerminal struct {
	pty.PTYInterface
	output *bytes.Reader
	closes atomic.Int32
}

func (p *ptyOutputTerminal) Read(data []byte) (int, error) { return p.output.Read(data) }
func (p *ptyOutputTerminal) Close() error                  { p.closes.Add(1); return nil }

type ptyDrainClient struct {
	pb.Master_PTYConnectClient
	sendClosed chan struct{}
	closes     atomic.Int32
}

func (c *ptyDrainClient) CloseSend() error {
	err := c.Master_PTYConnectClient.CloseSend()
	if c.closes.Add(1) == 1 {
		close(c.sendClosed)
	}
	return err
}

func TestPTYStreamDrainsOutputBeforeClosing(t *testing.T) {
	readOutput := make(chan struct{})
	receiver := &ptyDrainServer{readOutput: readOutput, received: make(chan []byte, 1)}
	listener := bufconn.Listen(1024 * 1024)
	server := grpc.NewServer()
	pb.RegisterMasterServer(server, receiver)
	go func() { _ = server.Serve(listener) }()
	defer server.Stop()
	defer listener.Close()
	connection, err := grpc.NewClient("passthrough:///pty-drain", grpc.WithTransportCredentials(insecure.NewCredentials()), grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return listener.DialContext(ctx) }))
	require.NoError(t, err)
	defer connection.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	stream, err := pb.NewMasterClient(connection).PTYConnect(ctx)
	require.NoError(t, err)
	client := &ptyDrainClient{Master_PTYConnectClient: stream, sendClosed: make(chan struct{})}
	payload := bytes.Repeat([]byte("shell final output\n"), 500)
	terminal := &ptyOutputTerminal{output: bytes.NewReader(payload)}
	ended := make(chan struct{})
	go func() { defer close(ended); bridgePTY(ctx, cancel, client, terminal, "session") }()
	select {
	case <-client.sendClosed:
	case <-time.After(time.Second):
		t.Fatal("output pump did not half-close")
	}
	require.NoError(t, ctx.Err(), "queued output must survive until Master consumes EOF")
	close(readOutput)
	select {
	case output := <-receiver.received:
		require.Equal(t, payload, output)
	case <-time.After(time.Second):
		t.Fatal("Master did not receive complete final output")
	}
	select {
	case <-ended:
	case <-time.After(time.Second):
		t.Fatal("PTY did not finish after remote EOF")
	}
	require.EqualValues(t, 1, terminal.closes.Load())
	require.EqualValues(t, 1, client.closes.Load())
}
