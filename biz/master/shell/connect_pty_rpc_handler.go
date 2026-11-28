package shell

import (
	"io"
	"sync"

	"github.com/VaalaCat/frp-panel/biz/master/agent"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
)

// 配对发布后 HTTP 可能立即发尺寸；首个服务端消息必须仍是握手 ACK。
type ptyServerStream struct {
	pb.Master_PTYConnectServer
	sendMu sync.Mutex
}

func (s *ptyServerStream) Send(message *pb.PTYServerMessage) error {
	s.sendMu.Lock()
	defer s.sendMu.Unlock()
	return s.Master_PTYConnectServer.Send(message)
}

func PTYConnect(ctx *app.Context, sender pb.Master_PTYConnectServer) error {
	msg, err := sender.Recv()
	if err == io.EOF {
		return nil
	}
	if err != nil {
		return err
	}
	authenticated, err := agent.ValidateAgentRequest(ctx, msg.GetBase())
	if err != nil {
		return err
	}
	manager := ctx.GetApp().GetShellPTYMgr()
	stream := &ptyServerStream{Master_PTYConnectServer: sender}
	stream.sendMu.Lock()
	done, err := manager.Attach(msg.GetSessionId(), authenticated.AgentID, stream)
	if err != nil {
		stream.sendMu.Unlock()
		return err
	}
	defer manager.Cancel(msg.GetSessionId())
	err = sender.Send(&pb.PTYServerMessage{Data: []byte("ok")})
	stream.sendMu.Unlock()
	if err != nil {
		return err
	}
	select {
	case <-done:
		return nil
	case <-sender.Context().Done():
		return sender.Context().Err()
	}
}
