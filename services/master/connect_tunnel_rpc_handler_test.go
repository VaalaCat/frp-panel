package master

import (
	"context"
	"fmt"
	"io"
	"net"
	"testing"
	"time"

	bizagent "github.com/VaalaCat/frp-panel/biz/agent"
	"github.com/VaalaCat/frp-panel/biz/master/tunnel"
	"github.com/VaalaCat/frp-panel/conf"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/agentrpc"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/rpc"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
)

func TestTunnelControlRequestRoundTrip(t *testing.T) {
	instance := newFRPRPCTestApp(t)
	instance.SetTunnelMgr(tunnel.NewTunnelMgr())
	require.NoError(t, instance.GetDBManager().GetDefaultDB().Model(&models.Agent{}).Where("agent_id = ?", "a1").Update("desired_state", pb.AgentDesiredState_AGENT_DESIRED_STATE_STOPPED).Error)
	client := agentControlClientForServer(t, instance)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer listener.Close()
	targetResult := make(chan error, 1)
	go func() {
		connection, err := listener.Accept()
		if err != nil {
			targetResult <- err
			return
		}
		defer connection.Close()
		_ = connection.SetDeadline(time.Now().Add(3 * time.Second))
		request, err := io.ReadAll(connection)
		if err != nil {
			targetResult <- err
			return
		}
		if string(request) != "request-before-half-close" {
			targetResult <- fmt.Errorf("unexpected target input %q", request)
			return
		}
		_, err = connection.Write([]byte("response-after-half-close"))
		targetResult <- err
	}()
	device := app.NewApp()
	cfg := conf.NewConfig()
	cfg.Agent.ID, cfg.Agent.Secret = "a1", "secret"
	cfg.Agent.Features.EnableRemoteDial = true
	device.SetConfig(cfg)
	device.SetMasterCli(&agentSyncMasterClient{client: client})
	handler := agentrpc.NewAgentRPCHandler(device, "a1", "secret", bizagent.HandleMasterMessage)
	ended := make(chan struct{})
	go func() { defer close(ended); handler.Run() }()
	defer func() {
		handler.Stop()
		select {
		case <-ended:
		case <-time.After(time.Second):
			t.Error("control handler stuck")
		}
	}()
	require.Eventually(t, func() bool { return instance.GetControlConnections().Get("a1") != nil }, time.Second, time.Millisecond)
	manager := instance.GetTunnelMgr()
	require.NoError(t, manager.Reserve("dial-roundtrip", "a1"))
	defer manager.Cancel("dial-roundtrip")
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	response, err := rpc.CallAgentConnector(app.NewContext(ctx, instance), instance.GetControlConnections().Get("a1"), pb.Event_EVENT_START_TUNNEL_DIAL, &pb.TunnelDialRequest{SessionId: "dial-roundtrip", Host: "127.0.0.1", Port: uint32(listener.Addr().(*net.TCPAddr).Port)})
	require.NoError(t, err)
	require.Equal(t, pb.Event_EVENT_START_TUNNEL_DIAL, response.GetEvent())
	payload := &pb.CommonResponse{}
	require.NoError(t, proto.Unmarshal(response.GetData(), payload))
	require.Equal(t, "dial-roundtrip", payload.GetData())
	stream, err := manager.WaitForStream(ctx, "dial-roundtrip")
	require.NoError(t, err)
	require.NoError(t, stream.Send(&pb.TunnelMessage{SessionId: "dial-roundtrip", Data: []byte("request-before-half-close")}))
	require.NoError(t, stream.Send(&pb.TunnelMessage{SessionId: "dial-roundtrip", Close: true}))
	var output []byte
	for {
		message, err := stream.Recv()
		require.NoError(t, err)
		if message.GetClose() {
			require.Empty(t, message.GetData())
			break
		}
		output = append(output, message.GetData()...)
	}
	require.Equal(t, "response-after-half-close", string(output))
	require.NoError(t, <-targetResult)
	manager.Cancel("dial-roundtrip")
	_, err = manager.Attach("dial-roundtrip", "a1", stream)
	require.Error(t, err)
}
