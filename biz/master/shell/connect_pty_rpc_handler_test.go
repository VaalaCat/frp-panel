package shell

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
)

type ptyTestServer struct {
	pb.UnimplementedMasterServer
	instance app.Application
}

func (s *ptyTestServer) PTYConnect(stream pb.Master_PTYConnectServer) error {
	return PTYConnect(app.NewContext(stream.Context(), s.instance), stream)
}

func TestPTYConnectAgentPairingRPC(t *testing.T) {
	instance, _ := newPTYHandlerTestCtx(t)
	require.NoError(t, instance.GetDBManager().GetDefaultDB().Create(&[]models.Agent{
		{AgentID: "agent-a", Secret: "secret-a", OwnerUserID: 1, TenantID: 1, DesiredState: pb.AgentDesiredState_AGENT_DESIRED_STATE_STOPPED},
		{AgentID: "agent-b", Secret: "secret-b", OwnerUserID: 1, TenantID: 1},
	}).Error)
	listener := bufconn.Listen(1024 * 1024)
	server := grpc.NewServer()
	pb.RegisterMasterServer(server, &ptyTestServer{instance: instance})
	go func() { _ = server.Serve(listener) }()
	defer server.Stop()
	defer listener.Close()
	connection, err := grpc.NewClient("passthrough:///pty", grpc.WithTransportCredentials(insecure.NewCredentials()), grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return listener.DialContext(ctx) }))
	require.NoError(t, err)
	defer connection.Close()
	client := pb.NewMasterClient(connection)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	manager := instance.GetShellPTYMgr()
	require.NoError(t, manager.Reserve("session", "agent-a"))
	connect := func(base *pb.AgentBase) (pb.Master_PTYConnectClient, error) {
		stream, err := client.PTYConnect(ctx)
		require.NoError(t, err)
		require.NoError(t, stream.Send(&pb.PTYClientMessage{Base: base, SessionId: "session"}))
		_, err = stream.Recv()
		return stream, err
	}
	for _, tt := range []struct {
		base *pb.AgentBase
		code codes.Code
	}{
		{nil, codes.Unauthenticated},
		{&pb.AgentBase{AgentId: "agent-a", Secret: "wrong"}, codes.Unauthenticated},
		{&pb.AgentBase{AgentId: "agent-b", Secret: "secret-b"}, codes.PermissionDenied},
	} {
		_, err := connect(tt.base)
		require.Equal(t, tt.code, status.Code(err))
	}
	correct, err := connect(&pb.AgentBase{AgentId: "agent-a", Secret: "secret-a"})
	require.NoError(t, err)
	_, err = connect(&pb.AgentBase{AgentId: "agent-a", Secret: "secret-a"})
	require.Equal(t, codes.AlreadyExists, status.Code(err))
	manager.Cancel("session")
	manager.Cancel("session")
	_, err = correct.Recv()
	require.Error(t, err)
	_, err = connect(&pb.AgentBase{AgentId: "agent-a", Secret: "secret-a"})
	require.Equal(t, codes.NotFound, status.Code(err))
}
