package rpc

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/VaalaCat/frp-panel/conf"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/wsgrpc"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/protobuf/proto"
)

func TestWebSocketRPCThroughVersionedReverseProxy(t *testing.T) {
	listener := wsgrpc.NewWSListener("rpc-test", "ws", 10)
	server := grpc.NewServer()
	healthpb.RegisterHealthServer(server, health.NewServer())
	go server.Serve(listener)
	defer server.Stop()
	defer listener.Close()
	router := gin.New()
	router.GET("/api/v2/wsgrpc", wsgrpc.GinWSHandler(listener, nil))
	upstream := httptest.NewServer(router)
	defer upstream.Close()
	target, err := url.Parse(upstream.URL)
	require.NoError(t, err)
	proxy := httputil.NewSingleHostReverseProxy(target)
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/panel/api/v2/") {
			r.URL.Path = strings.TrimPrefix(r.URL.Path, "/panel")
			proxy.ServeHTTP(w, r)
		} else if strings.HasPrefix(r.URL.Path, "/api/v2/") {
			proxy.ServeHTTP(w, r)
		} else {
			_, _ = w.Write([]byte("legacy"))
		}
	}))
	defer front.Close()
	for _, path := range []string{"", "/panel/api/v2/wsgrpc"} {
		info, err := conf.ParseRPCConnInfo("ws" + strings.TrimPrefix(front.URL, "http") + path)
		require.NoError(t, err)
		client, err := NewMasterCli(info, nil, false)
		require.NoError(t, err)
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		response, err := healthpb.NewHealthClient(client.conn).Check(ctx, &healthpb.HealthCheckRequest{})
		cancel()
		_ = client.Close()
		require.NoError(t, err)
		require.Equal(t, healthpb.HealthCheckResponse_SERVING, response.GetStatus())
	}
	for _, path := range []string{"/wsgrpc", "/api/v1/agent"} {
		response, err := http.Get(front.URL + path)
		require.NoError(t, err)
		body, err := io.ReadAll(response.Body)
		response.Body.Close()
		require.NoError(t, err)
		require.Equal(t, "legacy", string(body))
	}
}

func TestGetAgentCertWithTrailingSlash(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v2/agent/cert" {
			http.NotFound(w, r)
			return
		}
		raw, err := io.ReadAll(r.Body)
		require.NoError(t, err)
		request := &pb.GetAgentCertRequest{}
		require.NoError(t, proto.Unmarshal(raw, request))
		require.Equal(t, "agent", request.GetAgentId())
		require.Equal(t, "secret", request.GetSecret())
		payload, err := proto.Marshal(&pb.GetAgentCertResponse{
			Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS}, Cert: []byte("certificate"),
		})
		require.NoError(t, err)
		_, _ = w.Write(payload)
	}))
	defer server.Close()
	cert, err := GetAgentCert(context.Background(), conf.Config{Agent: conf.AgentConfig{
		ID: "agent", Secret: "secret", APIURL: server.URL + "/",
	}})
	require.NoError(t, err)
	require.Equal(t, []byte("certificate"), cert)
}

func TestCreateAgentReportsDuplicateName(t *testing.T) {
	payload, err := proto.Marshal(&pb.CommonResponse{
		Status: &pb.Status{Code: pb.RespCode_RESP_CODE_CONFLICT, Message: "名字不唯一"},
	})
	require.NoError(t, err)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/x-protobuf")
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write(payload)
	}))
	defer server.Close()

	_, err = CreateAgent(context.Background(), conf.AgentConfig{APIURL: server.URL}, "token", "host", true)
	require.EqualError(t, err, "agent name is not unique; rename or delete the duplicate nodes")
}

func TestCreateAgentRequestFailureDoesNotRetry(t *testing.T) {
	for _, failure := range []string{"lost response", "HTTP failure", "business failure", "missing identity", "invalid protobuf", "redirect"} {
		t.Run(failure, func(t *testing.T) {
			var requests, redirected atomic.Int32
			target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { redirected.Add(1) }))
			defer target.Close()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				switch failure {
				case "lost response":
					conn, _, err := w.(http.Hijacker).Hijack()
					require.NoError(t, err)
					conn.Close()
				case "HTTP failure":
					http.Error(w, "sensitive-token sensitive-secret", http.StatusUnauthorized)
				case "redirect":
					http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
				case "invalid protobuf":
					_, _ = w.Write([]byte("sensitive-secret"))
				default:
					response := &pb.CreateAgentResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS}}
					if failure == "business failure" {
						response.Status.Code = pb.RespCode_RESP_CODE_INVALID
						response.Status.Message = "sensitive-secret"
					}
					payload, _ := proto.Marshal(response)
					_, _ = w.Write(payload)
				}
			}))
			defer server.Close()
			_, err := CreateAgent(context.Background(), conf.AgentConfig{APIURL: server.URL}, "sensitive-token", "host", false)
			require.Error(t, err)
			require.NotContains(t, err.Error(), "sensitive-token")
			require.NotContains(t, err.Error(), "sensitive-secret")
			require.EqualValues(t, 1, requests.Load())
			require.Zero(t, redirected.Load())
		})
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := CreateAgent(ctx, conf.AgentConfig{APIURL: "http://127.0.0.1:1"}, "token", "host", false)
	require.ErrorIs(t, err, context.Canceled)
}
