package shared

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/rpc"
	"github.com/VaalaCat/wsgrpc"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/protobuf/proto"
)

func TestRuntimeConfigWebSocketPeer(t *testing.T) {
	// 1. 用真实的 WS handler 和 gRPC 服务注册节点。
	master := newFreshInstallMaster(t, filepath.Join(t.TempDir(), "master.db"))
	db := master.dbManager.GetDefaultDB()
	listener := wsgrpc.NewWSListener("agent-test", "ws", 8)
	server := NewHTTPMasterService(master.instance).GetServer()
	serveDone := make(chan struct{})
	go func() {
		defer close(serveDone)
		_ = server.Serve(listener)
	}()
	defer func() {
		server.Stop()
		<-serveDone
	}()
	router := gin.New()
	router.GET(defs.DefaultRPCWSPath, NewWSGrpcHandler(master.instance, listener))
	web := httptest.NewServer(router)
	defer web.Close()
	wsURL := "ws" + strings.TrimPrefix(web.URL, "http") + defs.DefaultRPCWSPath

	// 2. 同一路由读取最新配置，覆盖多头顺序、XFF 链和 socket 回退。
	for _, tc := range []struct {
		name          string
		headers       []string
		wantIP        string
		forwarded     bool
		xForwardedFor []string
	}{
		{"empty config", nil, "127.0.0.1", false, nil},
		{"first header", []string{"EO-Connecting-IP", "X-Forwarded-For"}, "8.8.8.8", true, nil},
		{"first valid XFF address", []string{"X-Invalid", "X-Forwarded-For", "EO-Connecting-IP"}, "2001:4860:4860::8888", true, nil},
		{"multiple XFF lines", []string{"X-Forwarded-For", "EO-Connecting-IP"}, "1.1.1.1", true, []string{"invalid, unknown", "invalid, 1.1.1.1, 9.9.9.9"}},
		{"invalid header", []string{"X-Invalid"}, "127.0.0.1", false, nil},
		{"same as socket", []string{"X-Socket-IP"}, "127.0.0.1", false, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			master.instance.SetRuntimeConfig(models.RuntimeConfig{ClientIPHeaders: tc.headers})
			id := strings.ReplaceAll(tc.name, " ", "-")
			require.NoError(t, db.Create(&models.Agent{AgentID: id, Name: id, Secret: "test-secret"}).Error)
			requestHeaders := http.Header{
				"Eo-Connecting-Ip": {"8.8.8.8:8080"},
				"X-Forwarded-For":  {"invalid, [2001:4860:4860::8888]:443, 1.1.1.1"},
				"X-Invalid":        {"invalid, another-invalid"},
				"X-Socket-Ip":      {"127.0.0.1"},
			}
			if tc.xForwardedFor != nil {
				requestHeaders["X-Forwarded-For"] = tc.xForwardedFor
			}
			dial := wsgrpc.WebsocketDialer(wsURL, requestHeaders, false)
			conn, err := grpc.NewClient("passthrough:///ws", grpc.WithTransportCredentials(insecure.NewCredentials()),
				grpc.WithContextDialer(dial))
			require.NoError(t, err)
			defer conn.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			stream, err := pb.NewMasterClient(conn).Connect(ctx)
			require.NoError(t, err)
			data, err := proto.Marshal(&pb.AgentRegistration{ProtocolVersion: 1})
			require.NoError(t, err)
			require.NoError(t, stream.Send(&pb.AgentMessage{
				AgentId: id, Secret: "test-secret", Event: pb.Event_EVENT_REGISTER_AGENT,
				Kind: pb.MessageKind_MESSAGE_KIND_REQUEST, RequestId: "register", Data: data,
			}))
			ack, err := stream.Recv()
			require.NoError(t, err)
			require.NotEmpty(t, ack.GetSessionId())

			// 3. 实时 peer 和注册记录都使用本次握手的地址。
			connections := master.instance.GetControlConnections()
			require.Eventually(t, func() bool { return connections.Get(id) != nil }, time.Second, time.Millisecond)
			addr := rpc.ConnectorAddr(connections.Get(id))
			if tc.forwarded {
				require.Equal(t, tc.wantIP, addr)
			} else {
				host, port, err := net.SplitHostPort(addr)
				require.NoError(t, err)
				require.Equal(t, tc.wantIP, host)
				require.NotEmpty(t, port)
			}
			require.Eventually(t, func() bool {
				var saved models.Agent
				return db.First(&saved, "agent_id = ?", id).Error == nil && saved.LastRemoteIP == tc.wantIP
			}, time.Second, 5*time.Millisecond)
		})
	}
}
