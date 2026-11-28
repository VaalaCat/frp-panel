package master

import (
	"context"
	"testing"
	"time"

	bizagent "github.com/VaalaCat/frp-panel/biz/agent"
	"github.com/VaalaCat/frp-panel/biz/master/shell"
	"github.com/VaalaCat/frp-panel/conf"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/agentrpc"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/rpc"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
)

func TestPTYControlRequestRoundTrip(t *testing.T) {
	instance := newFRPRPCTestApp(t)
	instance.SetShellPTYMgr(shell.NewPTYMgr())
	client := agentControlClientForServer(t, instance)
	device := app.NewApp()
	cfg := conf.NewConfig()
	cfg.Agent.ID, cfg.Agent.Secret = "a1", "secret"
	cfg.Agent.Features.EnableRemoteShell = true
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
	require.NoError(t, instance.GetShellPTYMgr().Reserve("pty-roundtrip", "a1"))
	defer instance.GetShellPTYMgr().Cancel("pty-roundtrip")
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	response, err := rpc.CallAgentConnector(app.NewContext(ctx, instance), instance.GetControlConnections().Get("a1"), pb.Event_EVENT_START_PTY_CONNECT, &pb.StartPTYConnectRequest{SessionId: "pty-roundtrip"})
	require.NoError(t, err)
	require.Equal(t, pb.Event_EVENT_START_PTY_CONNECT, response.GetEvent())
	payload := &pb.CommonResponse{}
	require.NoError(t, proto.Unmarshal(response.GetData(), payload))
	require.Equal(t, "pty-roundtrip", payload.GetData())
}
