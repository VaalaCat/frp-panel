package streamlog

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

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
	"github.com/sourcegraph/conc"
)

const stopStreamLogTimeout = 2 * time.Second

func GetLogHandler(instance app.Application) gin.HandlerFunc {
	return func(c *gin.Context) { getLogHandler(c, instance) }
}

func getLogHandler(c *gin.Context, instance app.Application) {
	agentID := c.Param("agentID")
	if agentID == "" {
		c.JSON(http.StatusBadRequest, common.Err("agent id is empty"))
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
	limit := logger.MaxLogPageEntries
	if value := c.Query("limit"); value != "" {
		limit, err = strconv.Atoi(value)
		if err != nil || limit < 1 || limit > logger.MaxLogPageEntries {
			c.JSON(http.StatusBadRequest, common.Err("invalid history limit"))
			return
		}
	}
	pkgs := strings.Split(c.Query("pkgs"), ",")
	if pkgs[0] == "all" || c.Query("pkgs") == "" {
		pkgs = nil
	}
	upgrader := websocket.Upgrader{CheckOrigin: websocketorigin.AllowsSameHostOrMissing}
	web, err := upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		return
	}
	defer web.Close()
	sessionID := uuid.NewString()
	manager := instance.GetAgentLogManager()
	subscription, err := manager.Subscribe(agentID, sessionID)
	if err != nil {
		return
	}
	ctx, cancel := context.WithCancel(c.Request.Context())
	var workers conc.WaitGroup
	stopStreamOnExit := false
	defer func() {
		cancel()
		manager.StopIfCurrent(agentID, subscription)
		_ = web.Close()
		workers.Wait()
		if stopStreamOnExit {
			stopAgentLogStream(instance, connector, sessionID)
		}
	}()
	web.SetReadLimit(1024)
	_ = web.SetReadDeadline(time.Now().Add(30 * time.Second))
	web.SetPongHandler(func(string) error { return web.SetReadDeadline(time.Now().Add(30 * time.Second)) })
	workers.Go(func() {
		defer cancel()
		for {
			if _, _, err := web.ReadMessage(); err != nil {
				return
			}
		}
	})
	workers.Go(func() {
		select {
		case <-ctx.Done():
		case <-connector.Done():
		case <-subscription.Done():
		}
		cancel()
		_ = web.Close()
	})
	workers.Go(func() {
		defer cancel()
		ticker := time.NewTicker(10 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if err := web.WriteControl(websocket.PingMessage, nil, time.Now().Add(5*time.Second)); err != nil {
					return
				}
			}
		}
	})
	startupCtx, stopStartup := context.WithTimeout(ctx, 30*time.Second)
	defer stopStartup()
	_, err = rpc.CallAgentConnector(app.NewContext(startupCtx, instance), connector, pb.Event_EVENT_START_STREAM_LOG, &pb.StartSteamLogRequest{
		SessionId:   sessionID,
		Pkgs:        pkgs,
		Before:      c.Query("before"),
		Limit:       uint32(limit),
		HistoryOnly: c.Query("follow") == "false",
	})
	stopStreamOnExit = !errors.Is(err, defs.ErrConnectorSendNotAttempted)
	if err != nil {
		_ = web.SetWriteDeadline(time.Now().Add(5 * time.Second))
		_ = web.WriteJSON(map[string]string{"type": "error", "message": err.Error()})
		return
	}
	stopStartup()
	workers.Go(func() {
		defer cancel()
		for {
			select {
			case <-ctx.Done():
				return
			case frame := <-subscription.Logs():
				subscription.Received(frame)
				if len(frame) > 12<<20 {
					return
				}
				_ = web.SetWriteDeadline(time.Now().Add(5 * time.Second))
				if err := web.WriteMessage(websocket.TextMessage, []byte(frame)); err != nil {
					return
				}
			}
		}
	})
	<-ctx.Done()
}

func stopAgentLogStream(instance app.Application, connector *defs.Connector, sessionID string) {
	ctx, cancel := context.WithTimeout(context.Background(), stopStreamLogTimeout)
	defer cancel()
	_, _ = rpc.CallAgentConnector(app.NewContext(ctx, instance), connector, pb.Event_EVENT_STOP_STREAM_LOG, &pb.StopStreamLogRequest{SessionId: sessionID})
}
