package tunnel

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/VaalaCat/frp-panel/biz/master/websocketorigin"
	"github.com/VaalaCat/frp-panel/common"
	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/VaalaCat/frp-panel/services/rpc"
	"github.com/VaalaCat/frp-panel/utils/logger"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"github.com/sirupsen/logrus"
	"github.com/sourcegraph/conc"
	"google.golang.org/protobuf/proto"
)

const (
	maxWebSocketCloseReasonBytes = 123
	tunnelWebSocketCloseTimeout  = time.Second
)

type webSocketConn interface {
	ReadMessage() (messageType int, data []byte, err error)
	WriteMessage(messageType int, data []byte) error
	Close() error
}

type dialTarget struct {
	network string
	host    string
	port    uint16
}

type dialAudit struct {
	ctx      *gin.Context
	userID   int
	agentID  string
	network  string
	host     string
	port     string
	decision string
	outcome  string
	stage    string
}

func DialHandler(appInstance app.Application) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		dial(ctx, appInstance)
	}
}

func dial(ctx *gin.Context, appInstance app.Application) {
	agentID := ctx.Param("agentID")
	audit := newDialAudit(ctx, agentID)
	defer audit.write()
	if agentID == "" {
		ctx.JSON(http.StatusBadRequest, common.Err("invalid agent id"))
		return
	}

	appCtx := app.NewContext(ctx, appInstance)
	userInfo := common.GetUserInfo(appCtx)
	if userInfo != nil {
		audit.userID = userInfo.GetUserID()
	}
	audit.stage = "ownership"
	audit.outcome = "forbidden"
	if _, err := dao.NewQuery(appCtx).GetAgent(userInfo, agentID); err != nil {
		logger.Logger(ctx).WithError(err).Warn("tunnel dial: agent not owned")
		ctx.JSON(http.StatusForbidden, common.Err("forbidden"))
		return
	}

	audit.stage = "target"
	audit.outcome = "invalid_target"
	target, err := parseDialTarget(ctx)
	if err != nil {
		ctx.JSON(http.StatusBadRequest, common.Err("invalid tunnel target"))
		return
	}

	// 权限、目标与 Origin 均在预留及发送控制请求前校验。
	audit.stage = "origin"
	audit.outcome = "forbidden_origin"
	if !websocketorigin.AllowsSameHostOrMissing(ctx.Request) {
		ctx.JSON(http.StatusForbidden, common.Err("forbidden"))
		return
	}

	audit.stage = "agent_event"
	audit.outcome = "agent_unavailable"
	connector, err := rpc.GetAgentConnector(appInstance, agentID)
	if err != nil {
		ctx.JSON(http.StatusServiceUnavailable, common.Err("agent offline"))
		return
	}
	sessionID := uuid.NewString()
	manager := appInstance.GetTunnelMgr()
	if err := manager.Reserve(sessionID, agentID); err != nil {
		logger.Logger(ctx).WithError(err).Error("tunnel dial: failed to reserve session")
		ctx.JSON(http.StatusInternalServerError, common.Err("failed to reserve tunnel"))
		return
	}
	sessionCtx, cancel := context.WithCancel(ctx.Request.Context())
	var lifetime conc.WaitGroup
	defer func() { cancel(); manager.Cancel(sessionID); lifetime.Wait() }()
	lifetime.Go(func() {
		select {
		case <-sessionCtx.Done():
		case <-connector.Done():
			cancel()
		}
		manager.Cancel(sessionID)
	})
	startupCtx, stopStartup := context.WithTimeout(sessionCtx, 30*time.Second)
	defer stopStartup()
	response, err := rpc.CallAgentConnector(app.NewContext(startupCtx, appInstance), connector, pb.Event_EVENT_START_TUNNEL_DIAL, &pb.TunnelDialRequest{
		SessionId: sessionID,
		Net:       target.network,
		Host:      target.host,
		Port:      uint32(target.port),
	})
	if err != nil {
		audit.outcome = agentEventOutcome(err)
		writeStartTunnelError(ctx, err)
		return
	}

	payload := &pb.CommonResponse{}
	if err := proto.Unmarshal(response.GetData(), payload); err != nil || payload.GetData() != sessionID {
		ctx.JSON(http.StatusBadGateway, common.Err("invalid tunnel start response"))
		return
	}

	audit.stage = "websocket_upgrade"
	audit.outcome = "upgrade_failed"
	upgrader := dialUpgrader(ctx)
	webConn, err := upgrader.Upgrade(ctx.Writer, ctx.Request, nil)
	if err != nil {
		logger.Logger(ctx).WithError(err).Warn("tunnel dial: websocket upgrade failed")
		return
	}

	defer webConn.Close()
	lifetime.Go(func() { <-sessionCtx.Done(); _ = webConn.Close() })

	audit.stage = "reverse_stream_load"
	audit.outcome = "stream_unavailable"
	stream, err := manager.WaitForStream(startupCtx, sessionID)
	if err != nil {
		logger.Logger(ctx).WithError(err).Error("tunnel dial: reverse stream unavailable")
		_ = webConn.WriteMessage(websocket.CloseMessage, websocket.FormatCloseMessage(
			websocket.CloseInternalServerErr,
			"tunnel stream unavailable",
		))
		_ = webConn.Close()
		return
	}

	stopStartup()
	audit.stage = "bridge"
	audit.outcome = "bridge_interrupted"
	bridgeTunnel(webConn, stream, sessionID, func() {
		manager.Cancel(sessionID)
	})
	audit.decision = "allow"
	audit.outcome = "bridge_closed"
}

func newDialAudit(ctx *gin.Context, agentID string) *dialAudit {
	network := ctx.Query("net")
	if network == "" {
		network = "tcp"
	}
	return &dialAudit{
		ctx:      ctx,
		agentID:  agentID,
		network:  network,
		host:     ctx.Query("host"),
		port:     ctx.Query("port"),
		decision: "reject",
		outcome:  "invalid_agent_id",
		stage:    "agent_id",
	}
}

func (a *dialAudit) write() {
	logger.Logger(a.ctx).WithFields(logrus.Fields{
		"user_id":  a.userID,
		"agent_id": a.agentID,
		"net":      a.network,
		"host":     a.host,
		"port":     a.port,
		"decision": a.decision,
		"outcome":  a.outcome,
		"stage":    a.stage,
	}).Info("tunnel dial audit")
}

func writeStartTunnelError(ctx *gin.Context, err error) {
	logger.Logger(ctx).WithError(err).Error("tunnel dial: failed to start agent event")
	ctx.JSON(http.StatusBadGateway, common.Err("failed to start tunnel"))
}

func agentEventOutcome(err error) string {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return "request_canceled"
	}
	return "agent_unavailable"
}

func dialUpgrader(ctx *gin.Context) websocket.Upgrader {
	return websocket.Upgrader{
		CheckOrigin: websocketorigin.AllowsSameHostOrMissing,
	}
}

func parseDialTarget(ctx *gin.Context) (dialTarget, error) {
	target := dialTarget{
		network: ctx.Query("net"),
		host:    ctx.Query("host"),
	}
	if target.network == "" {
		target.network = "tcp"
	}
	if target.host == "" {
		return dialTarget{}, fmt.Errorf("host is required")
	}

	port, err := strconv.ParseUint(ctx.Query("port"), 10, 16)
	if err != nil || port == 0 {
		return dialTarget{}, fmt.Errorf("port must be between 1 and 65535")
	}
	target.port = uint16(port)
	return target, nil
}

func bridgeTunnel(webConn webSocketConn, stream pb.Master_TunnelServer, sessionID string, sessionDone func()) {
	bridgeTunnelWithCloseTimerFactory(
		webConn,
		stream,
		sessionID,
		sessionDone,
		newTunnelWebSocketCloseTimer,
	)
}

func bridgeTunnelWithCloseTimerFactory(
	webConn webSocketConn,
	stream pb.Master_TunnelServer,
	sessionID string,
	sessionDone func(),
	newCloseTimer func() (<-chan time.Time, func()),
) {
	var finishOnce sync.Once
	finish := func() {
		finishOnce.Do(func() {
			sessionDone()
			_ = webConn.Close()
		})
	}

	inputDone := make(chan struct{}, 1)
	outputDone := make(chan bool, 1)
	var waitGroup conc.WaitGroup
	waitGroup.Go(func() {
		pumpWebSocketToTunnel(webConn, stream, sessionID)
		inputDone <- struct{}{}
	})
	waitGroup.Go(func() {
		outputDone <- pumpTunnelToWebSocket(stream, webConn)
	})

	select {
	case <-inputDone:
		finish()
	case closeFrameSent := <-outputDone:
		if !closeFrameSent {
			finish()
			break
		}
		// behavior change: keep the transport open until the peer acknowledges our Close frame.
		waitForTunnelWebSocketPeerClose(inputDone, finish, newCloseTimer)
	}
	waitGroup.Wait()
}

func waitForTunnelWebSocketPeerClose(
	inputDone <-chan struct{},
	finish func(),
	newCloseTimer func() (<-chan time.Time, func()),
) {
	select {
	case <-inputDone:
		finish()
		return
	default:
	}

	timeout, stopTimer := newCloseTimer()
	defer stopTimer()
	select {
	case <-inputDone:
		finish()
	case <-timeout:
		finish()
		<-inputDone
	}
}

func newTunnelWebSocketCloseTimer() (<-chan time.Time, func()) {
	timer := time.NewTimer(tunnelWebSocketCloseTimeout)
	return timer.C, func() { timer.Stop() }
}

func pumpWebSocketToTunnel(webConn webSocketConn, stream pb.Master_TunnelServer, sessionID string) {
	writeHalfClosed := false
	for {
		messageType, data, err := webConn.ReadMessage()
		if err != nil {
			_ = stream.Send(&pb.TunnelMessage{SessionId: sessionID, Close: true})
			return
		}

		switch messageType {
		case websocket.TextMessage:
			if string(data) != defs.TunnelWebSocketCloseWriteControl || writeHalfClosed {
				continue
			}
			// behavior change: forward write half-close without ending the response direction.
			if err := stream.Send(&pb.TunnelMessage{SessionId: sessionID, Close: true}); err != nil {
				return
			}
			writeHalfClosed = true
		case websocket.BinaryMessage:
			if writeHalfClosed {
				_ = stream.Send(&pb.TunnelMessage{
					SessionId: sessionID,
					Close:     true,
					Data:      []byte("tunnel data received after close-write"),
				})
				return
			}
			if err := stream.Send(&pb.TunnelMessage{SessionId: sessionID, Data: data}); err != nil {
				return
			}
		default:
			continue
		}
	}
}

func pumpTunnelToWebSocket(stream pb.Master_TunnelServer, webConn webSocketConn) bool {
	for {
		message, err := stream.Recv()
		if err != nil {
			return false
		}
		if message.GetClose() {
			return writeTunnelClose(webConn, message.GetData()) == nil
		}
		if err := webConn.WriteMessage(websocket.BinaryMessage, message.GetData()); err != nil {
			return false
		}
	}
}

func writeTunnelClose(webConn webSocketConn, data []byte) error {
	closeCode := websocket.CloseNormalClosure
	reason := ""
	if len(data) != 0 {
		closeCode = websocket.CloseInternalServerErr
		reason = webSocketCloseReason(data)
	}
	return webConn.WriteMessage(websocket.CloseMessage, websocket.FormatCloseMessage(closeCode, reason))
}

func webSocketCloseReason(data []byte) string {
	reason := strings.ToValidUTF8(string(data), "\uFFFD")
	if len(reason) <= maxWebSocketCloseReasonBytes {
		return reason
	}

	reason = reason[:maxWebSocketCloseReasonBytes]
	for !utf8.ValidString(reason) {
		reason = reason[:len(reason)-1]
	}
	return reason
}
