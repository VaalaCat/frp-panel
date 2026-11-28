package shell

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/VaalaCat/frp-panel/biz/master/websocketorigin"
	"github.com/VaalaCat/frp-panel/common"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/VaalaCat/frp-panel/services/rpc"
	"github.com/VaalaCat/frp-panel/utils/logger"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"github.com/sourcegraph/conc"
	"google.golang.org/protobuf/proto"
)

func PTYHandler(instance app.Application) func(*gin.Context) {
	return func(c *gin.Context) { ptyHandler(c, instance) }
}

func ptyHandler(c *gin.Context, instance app.Application) {
	agentID := c.Param("agentID")
	if agentID == "" {
		c.JSON(http.StatusBadRequest, common.Err("invalid agent id"))
		return
	}
	appCtx := app.NewContext(c, instance)
	if _, err := dao.NewQuery(appCtx).GetAgent(common.GetUserInfo(appCtx), agentID); err != nil {
		c.JSON(http.StatusForbidden, common.Err("forbidden"))
		return
	}
	connector, err := rpc.GetAgentConnector(instance, agentID)
	if err != nil {
		c.JSON(http.StatusServiceUnavailable, common.Err("agent offline"))
		return
	}
	if !websocketorigin.AllowsSameHostOrMissing(c.Request) {
		c.JSON(http.StatusForbidden, common.Err("forbidden"))
		return
	}
	initialSize, err := parsePTYSize(c)
	if err != nil {
		c.JSON(http.StatusBadRequest, common.Err(err.Error()))
		return
	}

	upgrader := websocket.Upgrader{CheckOrigin: websocketorigin.AllowsSameHostOrMissing, Subprotocols: []string{c.GetHeader("Sec-WebSocket-Protocol")}}
	webConn, err := upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		return
	}
	defer webConn.Close()
	sessionID := uuid.NewString()
	manager := instance.GetShellPTYMgr()
	if err := manager.Reserve(sessionID, agentID); err != nil {
		return
	}
	ctx, cancel := context.WithCancel(c.Request.Context())
	var pumps conc.WaitGroup
	defer func() { cancel(); manager.Cancel(sessionID); _ = webConn.Close(); pumps.Wait() }()

	// 启动请求尚未返回时，也必须读到浏览器断线并释放预留。
	// ponytail: 启动期最多暂存 16 条输入，满时关闭；大量预输入应由前端等待终端就绪。
	input := make(chan *pb.PTYServerMessage, 16)
	forwarding := make(chan struct{})
	_ = webConn.SetReadDeadline(time.Now().Add(10 * time.Second))
	webConn.SetPongHandler(func(string) error { return webConn.SetReadDeadline(time.Now().Add(10 * time.Second)) })
	pumps.Go(func() {
		defer cancel()
		for {
			_, data, err := webConn.ReadMessage()
			if err != nil {
				return
			}
			payload := struct {
				Data   *string `json:"data,omitempty"`
				Height *int32  `json:"height,omitempty"`
				Width  *int32  `json:"width,omitempty"`
			}{}
			if err := json.Unmarshal(data, &payload); err != nil {
				return
			}
			if err := validatePTYSize(payload.Height, payload.Width); err != nil {
				return
			}
			message := &pb.PTYServerMessage{Height: payload.Height, Width: payload.Width}
			if payload.Data != nil {
				message.Data = []byte(*payload.Data)
			}
			select {
			case <-forwarding:
				select {
				case input <- message:
				case <-ctx.Done():
					return
				}
			case input <- message:
			case <-ctx.Done():
				return
			default:
				// 尚未启动发送泵时不能阻塞唯一 reader，否则读不到浏览器断线。
				return
			}
		}
	})
	pumps.Go(func() {
		select {
		case <-ctx.Done():
		case <-connector.Done():
			cancel()
		}
		manager.Cancel(sessionID)
		_ = webConn.Close()
	})
	pumps.Go(func() {
		defer cancel()
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if err := webConn.WriteControl(websocket.PingMessage, []byte("keepalive"), time.Now().Add(5*time.Second)); err != nil {
					return
				}
			}
		}
	})

	startupCtx, stopStartup := context.WithTimeout(ctx, 30*time.Second)
	defer stopStartup()
	response, err := rpc.CallAgentConnector(app.NewContext(startupCtx, instance), connector, pb.Event_EVENT_START_PTY_CONNECT, &pb.StartPTYConnectRequest{SessionId: sessionID})
	if err != nil {
		logger.Logger(ctx).WithError(err).Warn("start pty")
		return
	}
	payload := &pb.CommonResponse{}
	if err := proto.Unmarshal(response.GetData(), payload); err != nil || payload.GetData() != sessionID {
		return
	}
	stream, err := manager.WaitForStream(startupCtx, sessionID)
	if err != nil {
		return
	}
	stopStartup()
	if initialSize.Height != nil {
		if err := stream.Send(initialSize); err != nil {
			return
		}
	}
	pumps.Go(func() {
		defer cancel()
		for {
			message, err := stream.Recv()
			if err != nil || message.GetDone() {
				return
			}
			if err := webConn.WriteMessage(websocket.BinaryMessage, message.GetData()); err != nil {
				return
			}
		}
	})
	close(forwarding)
	// 该泵独占业务流的发送，心跳只调用可并发的 WriteControl。
	pumps.Go(func() {
		defer cancel()
		for {
			select {
			case <-ctx.Done():
				return
			case message := <-input:
				if err := stream.Send(message); err != nil {
					return
				}
			}
		}
	})
	<-ctx.Done()
}

func parsePTYSize(c *gin.Context) (*pb.PTYServerMessage, error) {
	size := &pb.PTYServerMessage{}
	query := c.Request.URL.Query()
	for name, target := range map[string]**int32{"height": &size.Height, "width": &size.Width} {
		if !query.Has(name) {
			continue
		}
		value, err := strconv.ParseInt(query.Get(name), 10, 32)
		if err != nil {
			return nil, fmt.Errorf("invalid terminal dimensions")
		}
		dimension := int32(value)
		*target = &dimension
	}
	return size, validatePTYSize(size.Height, size.Width)
}

func validatePTYSize(height, width *int32) error {
	if height == nil && width == nil {
		return nil
	}
	if height == nil || width == nil || *height < 1 || *height > 65535 || *width < 1 || *width > 65535 {
		return fmt.Errorf("height and width must both be between 1 and 65535")
	}
	return nil
}
