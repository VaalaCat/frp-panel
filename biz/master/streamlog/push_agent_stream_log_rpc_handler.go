package streamlog

import (
	"io"

	"github.com/VaalaCat/frp-panel/biz/master/agent"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
)

func PushAgentStreamLog(ctx *app.Context, stream pb.Master_PushAgentStreamLogServer) error {
	first, err := stream.Recv()
	if err != nil {
		return err
	}
	authenticated, err := agent.ValidateAgentRequest(ctx, first.GetBase())
	if err != nil {
		return err
	}
	manager := ctx.GetApp().GetAgentLogManager()
	subscription, err := manager.Attach(authenticated.AgentID, first.GetSessionId())
	if err != nil {
		return err
	}
	defer manager.StopIfCurrent(authenticated.AgentID, subscription)
	if len(first.GetLog()) > 0 {
		subscription.Push(string(first.GetLog()))
	}
	type logReceive struct {
		message *pb.PushAgentStreamLogReq
		err     error
	}
	incoming := make(chan logReceive, 1)
	done := make(chan struct{})
	defer close(done)
	// 处理器返回后 gRPC 取消流，解除唯一 Recv 的阻塞；不能在返回前等待它。
	go func() {
		for {
			message, err := stream.Recv()
			select {
			case incoming <- logReceive{message, err}:
			case <-done:
				return
			case <-stream.Context().Done():
				return
			}
			if err != nil {
				return
			}
		}
	}()
	for {
		select {
		case <-subscription.Done():
			return nil
		case <-stream.Context().Done():
			return stream.Context().Err()
		case received := <-incoming:
			if received.err == io.EOF {
				return stream.SendAndClose(&pb.PushStreamLogResp{Ok: true})
			}
			if received.err != nil {
				return received.err
			}
			if !subscription.Push(string(received.message.GetLog())) {
				return nil
			}
		}
	}
}
