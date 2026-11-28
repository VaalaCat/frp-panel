// Package rpctest 为现有业务回归测试提供控制流。
package rpctest

import (
	"context"
	"fmt"
	"testing"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/rpc"
	"github.com/VaalaCat/frp-panel/utils"
	"github.com/google/uuid"
	"github.com/sourcegraph/conc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/proto"
)

// 测试连接通过实际 Agent 接收循环返回响应。
var bindings utils.SyncMap[app.Application, *Bindings]

type Bindings struct {
	app     app.Application
	streams utils.SyncMap[string, *controlStream]
	workers conc.WaitGroup
}

func NewBindings(t *testing.T, instance app.Application) *Bindings {
	b := &Bindings{app: instance}
	instance.SetControlConnections(rpc.NewControlConnections())
	bindings.Store(instance, b)
	t.Cleanup(func() {
		bindings.DeleteIf(instance, func(current *Bindings) bool { return current == b })
		b.streams.Range(func(_ string, s *controlStream) bool { s.cancel(); return true })
		b.workers.Wait()
	})
	return b
}

func (b *Bindings) Publish(connector *defs.Connector) {
	stream := connectorStream(connector)
	b.streams.Store(connector.SessionID, stream)
	b.app.GetControlConnections().Publish(connector)
	b.workers.Go(func() { _ = rpc.Recv(b.app, connector); stream.cancel() })
}

// Reply 进入真实接收循环，不读取 RPC 内部等待项。
func (b *Bindings) Reply(request *pb.MasterMessage, response *pb.AgentMessage) {
	stream, ok := b.streams.Load(request.GetSessionId())
	if !ok {
		return
	}
	response.AgentId = request.AgentId
	response.SessionId = request.SessionId
	response.RequestId = request.RequestId
	response.Kind = pb.MessageKind_MESSAGE_KIND_RESPONSE
	if response.Event == pb.Event_EVENT_UNSPECIFIED {
		response.Event = request.Event
		if request.Event == pb.Event_EVENT_PING {
			response.Event = pb.Event_EVENT_PONG
		}
	}
	if response.Event == pb.Event_EVENT_ERROR {
		response.Data, _ = proto.Marshal(&pb.ControlError{Code: int32(codes.Unknown), Message: string(response.Data)})
	}
	select {
	case stream.responses <- response:
	case <-stream.ctx.Done():
	}
}

func For(instance app.Application) interface {
	Publish(*defs.Connector)
	Reply(*pb.MasterMessage, *pb.AgentMessage)
} {
	b, _ := bindings.Load(instance)
	return b
}

func Reply(instance app.Application, request *pb.MasterMessage, response *pb.AgentMessage) {
	For(instance).Reply(request, response)
}

type controlStream struct {
	grpc.ServerStream
	delegate  pb.Master_ConnectServer
	ctx       context.Context
	cancel    context.CancelFunc
	responses chan *pb.AgentMessage
}

func (s *controlStream) Context() context.Context { return s.ctx }
func (s *controlStream) Send(m *pb.MasterMessage) error {
	if s.delegate == nil {
		return fmt.Errorf("no test sender")
	}
	return s.delegate.Send(m)
}
func (s *controlStream) Recv() (*pb.AgentMessage, error) {
	select {
	case m := <-s.responses:
		return m, nil
	case <-s.ctx.Done():
		return nil, s.ctx.Err()
	}
}

// 将传输放入 Connector 上下文，使其生命周期限定在当前测试连接内。
type streamKey struct{}

func connectorStream(c *defs.Connector) *controlStream {
	return c.Context().Value(streamKey{}).(*controlStream)
}
func NewConnector(id string, delegate pb.Master_ConnectServer) *defs.Connector {
	base := context.Background()
	if peer, ok := delegate.(interface{ PeerContext() context.Context }); ok {
		base = peer.PeerContext()
	}
	ctx, cancel := context.WithCancel(base)
	s := &controlStream{delegate: delegate, cancel: cancel, responses: make(chan *pb.AgentMessage, 16)}
	s.ctx = context.WithValue(ctx, streamKey{}, s)
	return defs.NewConnector(id, uuid.NewString(), s)
}
