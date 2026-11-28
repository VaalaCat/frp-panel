package common

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/utils/logger"
	"github.com/VaalaCat/frp-panel/utils/pty"
	"github.com/sourcegraph/conc"
)

func StartPTYConnect(c *app.Context, req *pb.StartPTYConnectRequest, initMsg *pb.PTYClientMessage) (*pb.CommonResponse, error) {
	if !c.GetApp().GetConfig().Agent.Features.EnableRemoteShell {
		return nil, fmt.Errorf("remote shell is disabled, please set `AGENT_FEATURES_ENABLE_REMOTE_SHELL=true` to enable remote shell")
	}
	sessionID := req.GetSessionId()
	if sessionID == "" {
		return nil, fmt.Errorf("pty session id required")
	}
	// 长流继承控制连接；启动响应返回后仍存活。定时器仅限制握手阶段。
	streamCtx, cancel := context.WithCancel(c)
	startupTimer := time.AfterFunc(30*time.Second, cancel)
	defer startupTimer.Stop()
	conn, err := c.GetApp().GetMasterCli().Call().PTYConnect(streamCtx)
	if err != nil {
		cancel()
		return nil, err
	}
	started := false
	defer func() {
		if !started {
			cancel()
			_ = conn.CloseSend()
		}
	}()
	initMsg.SessionId = sessionID
	if err := conn.Send(initMsg); err != nil {
		return nil, err
	}
	ack, err := conn.Recv()
	if err != nil {
		return nil, err
	}
	if string(ack.GetData()) != "ok" {
		return nil, fmt.Errorf("invalid pty acknowledgement")
	}
	terminal, err := pty.Start()
	if err != nil {
		return nil, err
	}
	started = true
	go bridgePTY(streamCtx, cancel, conn, terminal, sessionID)
	return &pb.CommonResponse{Data: &sessionID}, nil
}

func bridgePTY(ctx context.Context, cancel context.CancelFunc, conn pb.Master_PTYConnectClient, terminal pty.PTYInterface, sessionID string) {
	var closeOnce sync.Once
	closePTY := func() {
		closeOnce.Do(func() {
			cancel()
			if err := terminal.Close(); err != nil {
				logger.Logger(ctx).WithError(err).Warn("close pty")
			}
		})
	}
	var closeSendOnce sync.Once
	closeSend := func() { closeSendOnce.Do(func() { _ = conn.CloseSend() }) }
	var pumps conc.WaitGroup
	pumps.Go(func() {
		buffer := make([]byte, 4096)
		for {
			n, err := terminal.Read(buffer)
			if n > 0 {
				if err := conn.Send(&pb.PTYClientMessage{Data: buffer[:n], SessionId: sessionID}); err != nil {
					closePTY()
					return
				}
			}
			if err != nil {
				// PTY 正常退出在 Unix 上也可能返回 EIO。先发送 EOF，等 Master
				// 读完排队输出并结束 RPC；立即 cancel 会丢掉 Send 已接受的末尾数据。
				closeSend()
				return
			}
		}
	})
	pumps.Go(func() {
		defer closePTY()
		for {
			msg, err := conn.Recv()
			if err != nil || msg.GetDone() {
				return
			}
			if msg.Height != nil || msg.Width != nil {
				if msg.GetHeight() < 1 || msg.GetHeight() > 65535 || msg.GetWidth() < 1 || msg.GetWidth() > 65535 {
					return
				}
				if err := terminal.Setsize(uint32(msg.GetWidth()), uint32(msg.GetHeight())); err != nil {
					return
				}
			}
			if len(msg.GetData()) > 0 {
				if _, err := terminal.Write(msg.GetData()); err != nil {
					return
				}
			}
		}
	})
	<-ctx.Done()
	// 先中断两侧 I/O，再等待泵退出；CloseSend 必须避开并发 Send。
	closePTY()
	pumps.Wait()
	closeSend()
}
