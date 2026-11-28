package streamlog

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/internal/testutil/rpctest"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/proto"
	"gorm.io/gorm"
)

type streamLogEvent struct {
	request      *pb.MasterMessage
	subscription app.AgentLogSubscription
}

type streamLogControlStream struct {
	grpc.ServerStream
	app         app.Application
	agentID     string
	events      chan streamLogEvent
	mode        string
	stopRelease <-chan struct{}
}

func (s *streamLogControlStream) Send(request *pb.MasterMessage) error {
	var subscription app.AgentLogSubscription
	if request.Event == pb.Event_EVENT_START_STREAM_LOG {
		payload := &pb.StartSteamLogRequest{}
		if err := proto.Unmarshal(request.Data, payload); err != nil {
			return err
		}
		var err error
		subscription, err = s.app.GetAgentLogManager().Attach(s.agentID, payload.SessionId)
		if err != nil {
			return err
		}
	}
	s.events <- streamLogEvent{request: request, subscription: subscription}
	if request.Event == pb.Event_EVENT_STOP_STREAM_LOG && s.stopRelease != nil {
		<-s.stopRelease
		return nil
	}
	if request.Event == pb.Event_EVENT_START_STREAM_LOG {
		if s.mode == "lost response" {
			return nil
		}
		if s.mode == "send failure" {
			return io.ErrClosedPipe
		}
		if s.mode == "business error" {
			rpctest.Reply(s.app, request, &pb.AgentMessage{Event: pb.Event_EVENT_ERROR, Data: []byte("start failed")})
			return nil
		}
	}
	response, _ := proto.Marshal(&pb.CommonResponse{})
	rpctest.Reply(s.app, request, &pb.AgentMessage{Data: response})
	return nil
}

func (*streamLogControlStream) Recv() (*pb.AgentMessage, error) { return nil, context.Canceled }

func publishStreamLogAgent(t *testing.T, instance app.Application, agentID, mode string) *streamLogControlStream {
	t.Helper()
	stream := &streamLogControlStream{app: instance, agentID: agentID, mode: mode, events: make(chan streamLogEvent, 8)}
	connector := rpctest.NewConnector(agentID, stream)
	connector.AgentID = agentID
	rpctest.For(instance).Publish(connector)
	return stream
}

func newGetLogHandlerTestCtx(t *testing.T) (app.Application, models.UserInfo) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:?_pragma=foreign_keys(1)"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { sqlDB.Close() })
	require.NoError(t, db.AutoMigrate(&models.Agent{}))
	manager := models.NewDBManager(defs.DBTypeSQLite3)
	manager.SetDB(defs.DBTypeSQLite3, defs.DBRoleDefault, db)
	instance := app.NewApp()
	instance.SetDBManager(manager)
	instance.SetAgentLogManager(NewAgentLogManager())
	instance.SetAgentRecvMap(&sync.Map{})
	rpctest.NewBindings(t, instance)
	return instance, &models.UserEntity{UserID: 1, TenantID: 1}
}

func seedOwnedStreamLogAgent(t *testing.T, instance app.Application, owner models.UserInfo, id string) {
	t.Helper()
	require.NoError(t, instance.GetDBManager().GetDefaultDB().Create(&models.Agent{AgentID: id, Secret: "secret", OwnerUserID: owner.GetUserID(), TenantID: owner.GetTenantID(), DesiredState: pb.AgentDesiredState_AGENT_DESIRED_STATE_STOPPED}).Error)
}

func receiveStreamLogEvent(t *testing.T, events <-chan streamLogEvent) streamLogEvent {
	t.Helper()
	select {
	case event := <-events:
		return event
	case <-time.After(time.Second):
		t.Fatal("missing control event")
		return streamLogEvent{}
	}
}

func requireSignalClosed(t *testing.T, done <-chan struct{}, operation string) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("timed out: " + operation)
	}
}

func logSessionID(t *testing.T, request *pb.MasterMessage) string {
	t.Helper()
	payload := &pb.StartSteamLogRequest{}
	require.NoError(t, proto.Unmarshal(request.Data, payload))
	return payload.SessionId
}

func newStreamLogWebSocketServer(t *testing.T, instance app.Application, owner models.UserInfo) *httptest.Server {
	t.Helper()
	router := gin.New()
	router.GET("/api/v2/agent/:agentID/log", func(c *gin.Context) { c.Set(defs.UserInfoKey, owner); GetLogHandler(instance)(c) })
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	return server
}

func openStreamLogSocket(t *testing.T, server *httptest.Server, query string) *websocket.Conn {
	t.Helper()
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http")+"/api/v2/agent/agent-a/log"+query, nil)
	require.NoError(t, err)
	t.Cleanup(func() { conn.Close() })
	return conn
}

func TestGetLogHandlerRejectsForbiddenOfflineAndForeignOrigins(t *testing.T) {
	instance, owner := newGetLogHandlerTestCtx(t)
	seedOwnedStreamLogAgent(t, instance, owner, "agent-a")
	seedOwnedStreamLogAgent(t, instance, &models.UserEntity{UserID: 2, TenantID: 1}, "foreign")
	server := newStreamLogWebSocketServer(t, instance, owner)
	for _, tt := range []struct {
		id   string
		code int
	}{{"missing", 403}, {"foreign", 403}, {"agent-a", 503}} {
		response, err := http.Get(server.URL + "/api/v2/agent/" + tt.id + "/log")
		require.NoError(t, err)
		response.Body.Close()
		require.Equal(t, tt.code, response.StatusCode)
	}
	stream := publishStreamLogAgent(t, instance, "agent-a", "")
	_, response, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http")+"/api/v2/agent/agent-a/log", http.Header{"Origin": []string{"https://foreign.example"}})
	require.Error(t, err)
	require.Equal(t, 403, response.StatusCode)
	response.Body.Close()
	require.Empty(t, stream.events)
}

func TestGetLogHandlerIndependentSocketsAndPinnedGeneration(t *testing.T) {
	instance, owner := newGetLogHandlerTestCtx(t)
	seedOwnedStreamLogAgent(t, instance, owner, "agent-a")
	stream := publishStreamLogAgent(t, instance, "agent-a", "")
	server := newStreamLogWebSocketServer(t, instance, owner)
	first := openStreamLogSocket(t, server, "?pkgs=frp&limit=100")
	start1 := receiveStreamLogEvent(t, stream.events)
	second := openStreamLogSocket(t, server, "")
	start2 := receiveStreamLogEvent(t, stream.events)
	require.NotSame(t, start1.subscription, start2.subscription)
	payload := &pb.StartSteamLogRequest{}
	require.NoError(t, proto.Unmarshal(start1.request.Data, payload))
	require.Equal(t, []string{"frp"}, payload.Pkgs)
	require.EqualValues(t, 100, payload.Limit)
	require.True(t, start1.subscription.Push(`{"type":"log","entries":[]}`))
	require.True(t, start2.subscription.Push(`{"type":"history","entries":[]}`))
	for _, conn := range []*websocket.Conn{first, second} {
		conn.SetReadDeadline(time.Now().Add(time.Second))
		_, _, err := conn.ReadMessage()
		require.NoError(t, err)
	}
	first.Close()
	stop := receiveStreamLogEvent(t, stream.events)
	require.Equal(t, pb.Event_EVENT_STOP_STREAM_LOG, stop.request.Event)
	requireSignalClosed(t, start1.subscription.Done(), "closed browser subscription")
	require.True(t, start2.subscription.Push("still connected"))
	_, raw, err := second.ReadMessage()
	require.NoError(t, err)
	require.Equal(t, "still connected", string(raw))
	publishStreamLogAgent(t, instance, "agent-a", "")
	second.SetReadDeadline(time.Now().Add(time.Second))
	_, _, err = second.ReadMessage()
	require.Error(t, err)
	requireSignalClosed(t, start2.subscription.Done(), "replaced connector subscription")
}

func TestGetLogHandlerStartupFailureAndBrowserCancellation(t *testing.T) {
	for _, mode := range []string{"business error", "lost response"} {
		t.Run(mode, func(t *testing.T) {
			instance, owner := newGetLogHandlerTestCtx(t)
			seedOwnedStreamLogAgent(t, instance, owner, "agent-a")
			stream := publishStreamLogAgent(t, instance, "agent-a", mode)
			server := newStreamLogWebSocketServer(t, instance, owner)
			conn := openStreamLogSocket(t, server, "")
			start := receiveStreamLogEvent(t, stream.events)
			if mode == "lost response" {
				conn.Close()
			} else {
				conn.SetReadDeadline(time.Now().Add(time.Second))
				_, raw, err := conn.ReadMessage()
				require.NoError(t, err)
				require.Contains(t, string(raw), "start failed")
			}
			requireSignalClosed(t, start.subscription.Done(), "failed or canceled startup")
			stop := receiveStreamLogEvent(t, stream.events)
			require.Equal(t, pb.Event_EVENT_STOP_STREAM_LOG, stop.request.Event)
		})
	}
}
