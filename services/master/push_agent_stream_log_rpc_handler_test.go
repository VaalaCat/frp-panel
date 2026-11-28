package master

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	bizagent "github.com/VaalaCat/frp-panel/biz/agent"
	bizcommon "github.com/VaalaCat/frp-panel/biz/common"
	"github.com/VaalaCat/frp-panel/biz/master/streamlog"
	"github.com/VaalaCat/frp-panel/conf"
	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/agentrpc"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/utils/logger"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/require"
)

func TestAgentStreamLogControlAndWebSocketRoundTrip(t *testing.T) {
	instance := newControlServerTestApp(t)
	instance.SetAgentLogManager(streamlog.NewAgentLogManager())
	require.NoError(t, instance.GetDBManager().GetDefaultDB().Model(&models.Agent{}).Where("agent_id = ?", "a1").Update("desired_state", pb.AgentDesiredState_AGENT_DESIRED_STATE_STOPPED).Error)
	client := agentControlClientForServer(t, instance)
	device := app.NewApp()
	cfg := conf.NewConfig()
	cfg.Agent.ID, cfg.Agent.Secret = "a1", "secret"
	device.SetConfig(cfg)
	device.SetMasterCli(&agentSyncMasterClient{client: client})
	log := logrus.New()
	log.SetOutput(io.Discard)
	log.SetFormatter(logger.NewCustomFormatter(false, true))
	history, err := logger.OpenLogHistory(filepath.Join(t.TempDir(), "logs"), 64<<20)
	require.NoError(t, err)
	hook := bizcommon.NewHookMgr(log)
	hook.SetHistory(history)
	device.SetStreamLogHookMgr(hook)
	defer hook.Close()
	for i := 0; i < 401; i++ {
		log.WithField("pkg", "frp").Info(fmt.Sprintf("saved %03d", i))
	}
	log.WithField("pkg", "frp").Info("historic before browser opened\n  中文原文")
	log.WithField("pkg", "wg").Info("different package")
	handler := agentrpc.NewAgentRPCHandler(device, "a1", "secret", bizagent.HandleMasterMessage)
	stopped := make(chan struct{})
	go func() { defer close(stopped); handler.Run() }()
	defer func() {
		handler.Stop()
		select {
		case <-stopped:
		case <-time.After(time.Second):
			t.Error("control loop stuck")
		}
	}()
	require.Eventually(t, func() bool { return instance.GetControlConnections().Get("a1") != nil }, time.Second, time.Millisecond)
	router := gin.New()
	router.GET("/api/v2/agent/:agentID/log", func(c *gin.Context) {
		c.Set(defs.UserInfoKey, &models.UserEntity{UserID: 1, TenantID: 1})
		streamlog.GetLogHandler(instance)(c)
	})
	server := httptest.NewServer(router)
	defer server.Close()
	open := func(query string) *websocket.Conn {
		conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http")+"/api/v2/agent/a1/log"+query, nil)
		require.NoError(t, err)
		t.Cleanup(func() { conn.Close() })
		return conn
	}
	read := func(conn *websocket.Conn) logger.LogFrame {
		conn.SetReadDeadline(time.Now().Add(3 * time.Second))
		_, raw, err := conn.ReadMessage()
		require.NoError(t, err)
		var frame logger.LogFrame
		require.NoError(t, json.Unmarshal(raw, &frame))
		return frame
	}
	first, second := open("?pkgs=frp&limit=1"), open("?pkgs=frp")
	page := read(first)
	require.Equal(t, "history", page.Type)
	require.Len(t, page.Entries, 1)
	require.Contains(t, page.Entries[0].Raw, "historic before browser opened\n  中文原文")
	require.Equal(t, page.Entries[0].ID, read(second).Entries[199].ID)
	log.WithField("pkg", "wg").Info("excluded from live")
	log.WithField("pkg", "frp").Info("live first")
	for _, conn := range []*websocket.Conn{first, second} {
		frame := read(conn)
		require.Equal(t, "log", frame.Type)
		require.Contains(t, frame.Entries[0].Raw, "live first")
	}
	first.Close()
	log.WithField("pkg", "frp").Info("survives first close")
	require.Contains(t, read(second).Entries[0].Raw, "survives first close")
	historical := open("?follow=false&before=" + url.QueryEscape(page.Before))
	older := read(historical)
	require.Len(t, older.Entries, 200)
	require.True(t, older.HasMore)
	require.Less(t, older.Entries[199].ID, page.Entries[0].ID)
	historical.Close()
	handler.Stop()
	second.SetReadDeadline(time.Now().Add(3 * time.Second))
	_, _, err = second.ReadMessage()
	require.Error(t, err)
}

func TestAgentStreamLogUploadRemainsBoundToSubscription(t *testing.T) {
	instance := newControlServerTestApp(t)
	manager := streamlog.NewAgentLogManager()
	instance.SetAgentLogManager(manager)
	client := agentControlClientForServer(t, instance)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	first, err := manager.Subscribe("a1", "logs-1")
	require.NoError(t, err)
	defer manager.StopIfCurrent("a1", first)
	stream, err := client.PushAgentStreamLog(ctx)
	require.NoError(t, err)
	require.NoError(t, stream.Send(&pb.PushAgentStreamLogReq{Base: &pb.AgentBase{AgentId: "a1", Secret: "secret"}, SessionId: "logs-1"}))
	require.NoError(t, stream.Send(&pb.PushAgentStreamLogReq{Log: []byte("first")}))
	select {
	case line := <-first.Logs():
		require.Equal(t, "first", line)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	duplicate, err := client.PushAgentStreamLog(ctx)
	require.NoError(t, err)
	require.NoError(t, duplicate.Send(&pb.PushAgentStreamLogReq{Base: &pb.AgentBase{AgentId: "a1", Secret: "secret"}, SessionId: "logs-1"}))
	_, err = duplicate.CloseAndRecv()
	require.Error(t, err)
	require.True(t, manager.StopIfCurrent("a1", first))
	second, err := manager.Subscribe("a1", "logs-2")
	require.NoError(t, err)
	defer manager.StopIfCurrent("a1", second)
	_ = stream.Send(&pb.PushAgentStreamLogReq{Log: []byte("late log")})
	_, err = stream.CloseAndRecv()
	require.Error(t, err)
	require.False(t, manager.StopIfCurrent("a1", first))
	require.True(t, second.Push("new log"))
	select {
	case line := <-second.Logs():
		require.Equal(t, "new log", line)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
}
