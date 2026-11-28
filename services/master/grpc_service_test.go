package master

import (
	"context"
	"crypto/x509"
	"net"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	bizagent "github.com/VaalaCat/frp-panel/biz/agent"
	"github.com/VaalaCat/frp-panel/conf"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/agentrpc"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/rpc"
	"github.com/VaalaCat/wsgrpc"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/sourcegraph/conc"
	"github.com/sourcegraph/conc/pool"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
)

func TestAgentClientConnectsAcrossTransports(t *testing.T) {
	for _, transport := range []string{"grpc", "tls", "ws", "wss", "untrusted tls", "untrusted wss"} {
		t.Run(transport, func(t *testing.T) {
			master := newControlServerTestApp(t)
			cfg := conf.Config{}
			cfg.Agent.ID, cfg.Agent.Secret = "a1", "secret"
			serverCred := insecure.NewCredentials()
			var clientCred credentials.TransportCredentials
			var listener net.Listener
			var web *httptest.Server
			var err error
			if strings.Contains(transport, "ws") {
				ws := wsgrpc.NewWSListener("agent", "ws", 8)
				listener = ws
				router := gin.New()
				router.GET("/api/v2/wsgrpc", wsgrpc.GinWSHandler(ws, &websocket.Upgrader{}))
				if strings.Contains(transport, "wss") {
					web = httptest.NewTLSServer(router)
				} else {
					web = httptest.NewServer(router)
				}
				cfg.Agent.RPCURL = strings.Replace(web.URL, "http", "ws", 1)
				cfg.Agent.TLSInsecureSkipVerify = transport != "untrusted wss"
			} else {
				listener, err = net.Listen("tcp", "127.0.0.1:0")
				require.NoError(t, err)
				cfg.Agent.RPCURL = "grpc://" + listener.Addr().String()
				if transport != "grpc" {
					certificate := httptest.NewTLSServer(nil)
					serverCred = credentials.NewTLS(certificate.TLS.Clone())
					roots := x509.NewCertPool()
					if transport == "tls" {
						roots.AddCert(certificate.Certificate())
					}
					clientCred = credentials.NewClientTLSFromCert(roots, "")
					cfg.Agent.TLSRPC = true
					certificate.Close()
				}
			}
			server := newRpcServer(master, serverCred)
			var workers conc.WaitGroup
			workers.Go(func() { _ = server.Serve(listener) })
			t.Cleanup(func() {
				server.Stop()
				listener.Close()
				if web != nil {
					web.Close()
				}
				workers.Wait()
			})
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			instance := app.NewApp()
			instance.SetConfig(cfg)
			instance.SetRPCCred(clientCred)
			info, err := conf.ParseRPCConnInfo(cfg.Agent.RPCURL)
			require.NoError(t, err)
			rpcCli, err := rpc.NewMasterCli(info, clientCred, cfg.Agent.TLSInsecureSkipVerify)
			require.NoError(t, err)
			instance.SetMasterCli(rpcCli)
			defer rpcCli.Close()
			if strings.HasPrefix(transport, "untrusted") {
				stream, err := rpcCli.Call().Connect(ctx)
				if err == nil {
					err = stream.Send(agentRegistration("a1", "secret", 1))
				}
				if err == nil {
					_, err = stream.Recv()
				}
				require.Error(t, err)
				require.Nil(t, master.GetControlConnections().Get("a1"))
				return
			}
			connection := agentrpc.NewAgentRPCHandler(instance, cfg.Agent.ID, cfg.Agent.Secret, bizagent.HandleMasterMessage)
			result := make(chan struct{})
			workers.Go(func() { connection.Run(); close(result) })
			defer func() { connection.Stop(); <-result }()
			require.Eventually(t, func() bool { return master.GetControlConnections().Get("a1") != nil }, time.Second, time.Millisecond)
			calls := pool.New().WithMaxGoroutines(8).WithErrors()
			for range 16 {
				calls.Go(func() error {
					response, err := rpc.CallAgent(app.NewContext(ctx, master), "a1", pb.Event_EVENT_PING, &pb.CommonRequest{})
					if err != nil {
						return err
					}
					out := &pb.AgentVersion{}
					if err := proto.Unmarshal(response.GetData(), out); err != nil {
						return err
					}
					if !proto.Equal(out, conf.GetVersion().ToProto()) {
						return status.Error(codes.Internal, "invalid decoded version")
					}
					return nil
				})
			}
			require.NoError(t, calls.Wait())
			_, err = rpc.CallAgent(app.NewContext(ctx, master), "a1", pb.Event(9999), &pb.CommonRequest{})
			require.Equal(t, codes.Unimplemented, status.Code(err))
			connection.Stop()
			<-result
			require.Eventually(t, func() bool { return master.GetControlConnections().Get("a1") == nil }, time.Second, time.Millisecond)
		})
	}
}
