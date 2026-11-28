package shell

import (
	"context"
	"errors"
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

type rejectingPTYControlStream struct {
	grpc.ServerStream
	events chan *pb.MasterMessage
}

func (s *rejectingPTYControlStream) Send(message *pb.MasterMessage) error {
	s.events <- message
	return errors.New("stop after recording pty event")
}

func (*rejectingPTYControlStream) Recv() (*pb.AgentMessage, error) { return nil, errors.New("closed") }

func TestPTYHandlerAgentOwnership(t *testing.T) {
	for _, tt := range []struct {
		name             string
		owner, tenant    int
		offline, missing bool
		origin, query    string
		status           int
	}{
		{name: "owned", owner: 1, tenant: 1, status: 101},
		{name: "same host and dimensions", owner: 1, tenant: 1, origin: "same", query: "?height=32&width=100", status: 101},
		{name: "foreign user", owner: 2, tenant: 1, status: 403},
		{name: "foreign tenant", owner: 1, tenant: 2, status: 403},
		{name: "missing", missing: true, status: 403},
		{name: "offline", owner: 1, tenant: 1, offline: true, status: 503},
		{name: "cross origin", owner: 1, tenant: 1, origin: "https://evil.example", status: 403},
		{name: "single dimension", owner: 1, tenant: 1, query: "?height=32", status: 400},
		{name: "empty dimension", owner: 1, tenant: 1, query: "?height=&width=100", status: 400},
		{name: "negative dimension", owner: 1, tenant: 1, query: "?height=-1&width=100", status: 400},
		{name: "zero dimension", owner: 1, tenant: 1, query: "?height=0&width=100", status: 400},
		{name: "overflow dimension", owner: 1, tenant: 1, query: "?height=65536&width=100", status: 400},
	} {
		t.Run(tt.name, func(t *testing.T) {
			instance, user := newPTYHandlerTestCtx(t)
			if !tt.missing {
				require.NoError(t, instance.GetDBManager().GetDefaultDB().Create(&models.Agent{AgentID: "agent-a", Secret: "secret", OwnerUserID: tt.owner, TenantID: tt.tenant, DesiredState: pb.AgentDesiredState_AGENT_DESIRED_STATE_STOPPED}).Error)
			}
			events := make(chan *pb.MasterMessage, 1)
			if !tt.offline {
				connector := rpctest.NewConnector("agent-a", &rejectingPTYControlStream{events: events})
				connector.AgentID = "agent-a"
				rpctest.For(instance).Publish(connector)
			}
			router := gin.New()
			router.GET("/api/v2/agent/:agentID/pty", func(c *gin.Context) { c.Set(defs.UserInfoKey, user); PTYHandler(instance)(c) })
			server := httptest.NewServer(router)
			defer server.Close()
			header := http.Header{}
			if tt.origin == "same" {
				header.Set("Origin", server.URL)
			} else if tt.origin != "" {
				header.Set("Origin", tt.origin)
			}
			conn, response, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http")+"/api/v2/agent/agent-a/pty"+tt.query, header)
			if conn != nil {
				defer conn.Close()
			}
			require.NotNil(t, response)
			defer response.Body.Close()
			require.Equal(t, tt.status, response.StatusCode, "dial error: %v", err)
			if tt.status == 101 {
				select {
				case event := <-events:
					require.Equal(t, pb.Event_EVENT_START_PTY_CONNECT, event.Event)
				case <-time.After(time.Second):
					t.Fatal("missing control request")
				}
			} else {
				select {
				case <-events:
					t.Fatal("rejected request sent a control event")
				default:
				}
			}
		})
	}
}

func newPTYHandlerTestCtx(t *testing.T) (app.Application, models.UserInfo) {
	t.Helper()
	memDB, err := gorm.Open(sqlite.Open(":memory:?_pragma=foreign_keys(1)"), &gorm.Config{})
	require.NoError(t, err)
	if sqlDB, err := memDB.DB(); err != nil {
		t.Fatalf("get underlying sql.DB failed: %v", err)
	} else {
		sqlDB.SetMaxOpenConns(1)
	}
	require.NoError(t, memDB.AutoMigrate(&models.Agent{}))

	dbManager := models.NewDBManager(defs.DBTypeSQLite3)
	dbManager.SetDB(defs.DBTypeSQLite3, defs.DBRoleDefault, memDB)

	appInstance := app.NewApp()
	appInstance.SetDBManager(dbManager)
	rpctest.NewBindings(t, appInstance)
	appInstance.SetAgentRecvMap(&sync.Map{})
	appInstance.SetShellPTYMgr(NewPTYMgr())

	userInfo := &models.UserEntity{UserID: 1, TenantID: 1}
	return appInstance, userInfo
}

type ptyHandlerControlStream struct {
	pb.Master_ConnectServer
	send func(*pb.MasterMessage) error
}

func (s *ptyHandlerControlStream) Send(message *pb.MasterMessage) error { return s.send(message) }

type ptyHandlerReverseStream struct {
	pb.Master_PTYConnectServer
	ctx    context.Context
	input  chan *pb.PTYServerMessage
	output chan *pb.PTYClientMessage
}

func (s *ptyHandlerReverseStream) Context() context.Context { return s.ctx }

func (s *ptyHandlerReverseStream) Send(message *pb.PTYServerMessage) error {
	select {
	case s.input <- message:
		return nil
	case <-s.ctx.Done():
		return s.ctx.Err()
	}
}

func (s *ptyHandlerReverseStream) Recv() (*pb.PTYClientMessage, error) {
	select {
	case message, ok := <-s.output:
		if !ok {
			return nil, io.EOF
		}
		return message, nil
	case <-s.ctx.Done():
		return nil, s.ctx.Err()
	}
}

func TestPTYHandlerAgentLifecycle(t *testing.T) {
	for _, mode := range []string{"browser close", "control replaced", "reverse EOF", "startup response lost", "startup input overflow", "wrong session response", "invalid resize", "default size"} {
		t.Run(mode, func(t *testing.T) {
			startupPending := mode == "startup response lost" || mode == "startup input overflow"
			instance, user := newPTYHandlerTestCtx(t)
			require.NoError(t, instance.GetDBManager().GetDefaultDB().Create(&models.Agent{AgentID: "agent-a", Secret: "secret", OwnerUserID: 1, TenantID: 1}).Error)
			reverseCtx, stopReverse := context.WithCancel(context.Background())
			defer stopReverse()
			reverse := &ptyHandlerReverseStream{ctx: reverseCtx, input: make(chan *pb.PTYServerMessage, 4), output: make(chan *pb.PTYClientMessage, 4)}
			sessions := make(chan string, 1)
			paired := make(chan (<-chan struct{}), 1)
			control := &ptyHandlerControlStream{send: func(message *pb.MasterMessage) error {
				request := &pb.StartPTYConnectRequest{}
				if err := proto.Unmarshal(message.Data, request); err != nil {
					return err
				}
				done, err := instance.GetShellPTYMgr().Attach(request.SessionId, "agent-a", reverse)
				if err != nil {
					return err
				}
				sessions <- request.SessionId
				paired <- done
				if !startupPending {
					responseID := request.SessionId
					if mode == "wrong session response" {
						responseID = "other-session"
					}
					data, _ := proto.Marshal(&pb.CommonResponse{Data: &responseID})
					rpctest.Reply(instance, message, &pb.AgentMessage{Event: message.Event, Data: data})
				}
				return nil
			}}
			connector := rpctest.NewConnector("agent-a", control)
			connector.AgentID = "agent-a"
			rpctest.For(instance).Publish(connector)
			router := gin.New()
			handlerExited := make(chan struct{})
			router.GET("/pty/:agentID", func(c *gin.Context) {
				defer close(handlerExited)
				c.Set(defs.UserInfoKey, user)
				PTYHandler(instance)(c)
			})
			server := httptest.NewServer(router)
			defer server.Close()
			query := "?height=32&width=100"
			if mode == "default size" {
				query = ""
			}
			browser, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http")+"/pty/agent-a"+query, nil)
			require.NoError(t, err)
			defer browser.Close()
			var session string
			select {
			case session = <-sessions:
			case <-time.After(time.Second):
				t.Fatal("no PTY reservation")
			}
			done := <-paired
			reverseEnded := make(chan struct{})
			go func() {
				defer close(reverseEnded)
				select {
				case <-done:
					stopReverse()
				case <-reverseCtx.Done():
				}
			}()
			defer func() { stopReverse(); <-reverseEnded }()
			if !startupPending && mode != "wrong session response" {
				if mode != "default size" {
					select {
					case size := <-reverse.input:
						require.EqualValues(t, 32, size.GetHeight())
						require.EqualValues(t, 100, size.GetWidth())
					case <-time.After(time.Second):
						t.Fatal("missing initial size")
					}
				}
				require.NoError(t, browser.WriteJSON(map[string]any{"data": "echo hello\n"}))
				select {
				case data := <-reverse.input:
					require.Nil(t, data.Height)
					require.Nil(t, data.Width)
					require.Equal(t, "echo hello\n", string(data.Data))
				case <-time.After(time.Second):
					t.Fatal("input not forwarded")
				}
				reverse.output <- &pb.PTYClientMessage{Data: []byte("hello\r\n")}
				require.NoError(t, browser.SetReadDeadline(time.Now().Add(time.Second)))
				kind, data, err := browser.ReadMessage()
				require.NoError(t, err)
				require.Equal(t, websocket.BinaryMessage, kind)
				require.Equal(t, "hello\r\n", string(data))
			}
			if mode == "startup response lost" {
				require.NoError(t, browser.WriteJSON(map[string]int{"height": 32, "width": 100}))
				require.NoError(t, browser.WriteJSON(map[string]string{"data": "whoami\n"}))
			}
			if mode == "startup input overflow" {
				for range 32 {
					if err := browser.WriteJSON(map[string]string{"data": "x"}); err != nil {
						break
					}
				}
			}
			switch mode {
			case "startup input overflow":
			case "control replaced":
				replacement := rpctest.NewConnector("agent-a", nil)
				replacement.AgentID = "agent-a"
				rpctest.For(instance).Publish(replacement)
			case "reverse EOF":
				close(reverse.output)
			case "wrong session response":
			case "invalid resize":
				require.NoError(t, browser.WriteJSON(map[string]int{"height": 65536, "width": 100}))
			default:
				require.NoError(t, browser.Close())
			}
			select {
			case <-done:
			case <-time.After(time.Second):
				t.Fatal("PTY reservation survived disconnect")
			}
			select {
			case <-handlerExited:
			case <-time.After(time.Second):
				t.Fatal("handler pumps did not exit")
			}
			_, err = instance.GetShellPTYMgr().Attach(session, "agent-a", reverse)
			require.Error(t, err, "late stream must not attach")
		})
	}
}
