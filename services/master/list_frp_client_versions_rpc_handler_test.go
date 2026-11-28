package master

import (
	"context"
	"testing"
	"time"

	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/samber/lo"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
)

func TestFRPClientVersionRPCIsolationAndRawConfig(t *testing.T) {
	instance := newFRPRPCTestApp(t)
	db := instance.GetDBManager().GetDefaultDB()
	records := []models.FRPClient{
		{FRPClientID: "one", AgentID: lo.ToPtr("a1"), TenantID: 1, OwnerUserID: 1, Version: 7, ConfigMode: models.FRPConfigModeRaw, RawConfig: []byte("# raw\r\n invalid\x00"), ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_YAML, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED},
		{FRPClientID: "two", AgentID: lo.ToPtr("a1"), TenantID: 1, OwnerUserID: 1, Version: 2, ConfigMode: models.FRPConfigModeRaw},
		{FRPClientID: "unbound", TenantID: 1, OwnerUserID: 1, Version: 1},
		{FRPClientID: "other-agent", AgentID: lo.ToPtr("a2"), TenantID: 1, OwnerUserID: 1, Version: 1},
		{FRPClientID: "other-owner", AgentID: lo.ToPtr("a1"), TenantID: 1, OwnerUserID: 2, Version: 1},
		{FRPClientID: "other-tenant", AgentID: lo.ToPtr("a1"), TenantID: 2, OwnerUserID: 1, Version: 1},
	}
	require.NoError(t, db.Create(&records).Error)
	client := agentControlClientForServer(t, instance)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	base := &pb.AgentBase{AgentId: "a1", Secret: "secret"}
	list, err := client.ListFRPClientVersions(ctx, &pb.ListFRPClientVersionsRequest{Base: base})
	require.NoError(t, err)
	require.Equal(t, pb.RespCode_RESP_CODE_SUCCESS, list.GetStatus().GetCode())
	require.Len(t, list.GetClients(), 2)
	require.Equal(t, "a1", list.GetAgent().GetAgentId())
	require.EqualValues(t, 1, list.GetAgent().GetVersion())
	require.Equal(t, pb.AgentDesiredState_AGENT_DESIRED_STATE_RUNNING, list.GetAgent().GetDesiredState())
	truncated, err := client.ListFRPClientVersions(ctx, &pb.ListFRPClientVersionsRequest{Base: base}, grpc.MaxCallRecvMsgSize(1))
	require.Equal(t, codes.ResourceExhausted, status.Code(err))
	require.Nil(t, truncated, "transport failure must not expose a partial success list")
	require.Equal(t, "one", list.Clients[0].GetFrpClientId())
	require.EqualValues(t, 7, list.Clients[0].GetVersion())
	require.Equal(t, "two", list.Clients[1].GetFrpClientId())
	got, err := client.PullFRPClientConfig(ctx, &pb.PullFRPClientConfigRequest{Base: base, FrpClientId: "one"})
	require.NoError(t, err)
	require.True(t, proto.Equal(records[0].ToPB(), got.GetClient()))
	empty, err := client.PullFRPClientConfig(ctx, &pb.PullFRPClientConfigRequest{Base: base, FrpClientId: "two"})
	require.NoError(t, err)
	require.Empty(t, empty.GetClient().GetRawConfig())
	for _, id := range []string{"unbound", "other-agent", "other-owner", "other-tenant", "missing"} {
		response, err := client.PullFRPClientConfig(ctx, &pb.PullFRPClientConfigRequest{Base: base, FrpClientId: id})
		require.Equal(t, codes.NotFound, status.Code(err), id)
		require.Nil(t, response)
	}
	require.NoError(t, db.Create(&models.Agent{AgentID: "zero", Secret: "zero-secret", OwnerUserID: 3}).Error)
	list, err = client.ListFRPClientVersions(ctx, &pb.ListFRPClientVersionsRequest{Base: &pb.AgentBase{AgentId: "zero", Secret: "zero-secret"}})
	require.NoError(t, err)
	require.Equal(t, pb.RespCode_RESP_CODE_SUCCESS, list.GetStatus().GetCode())
	require.Empty(t, list.GetClients())
}

func TestFRPClientVersionRPCErrors(t *testing.T) {
	instance := newFRPRPCTestApp(t)
	client := agentControlClientForServer(t, instance)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	for _, base := range []*pb.AgentBase{nil, {}, {AgentId: "a1"}, {AgentId: "a1", Secret: "wrong"}, {AgentId: "missing", Secret: "secret"}} {
		list, err := client.ListFRPClientVersions(ctx, &pb.ListFRPClientVersionsRequest{Base: base})
		require.Equal(t, codes.Unauthenticated, status.Code(err))
		require.Nil(t, list)
		got, err := client.PullFRPClientConfig(ctx, &pb.PullFRPClientConfigRequest{Base: base, FrpClientId: "one"})
		require.Equal(t, codes.Unauthenticated, status.Code(err))
		require.Nil(t, got)
	}
	base := &pb.AgentBase{AgentId: "a1", Secret: "secret"}
	_, err := client.PullFRPClientConfig(ctx, &pb.PullFRPClientConfigRequest{Base: base})
	require.Equal(t, codes.InvalidArgument, status.Code(err))
	canceled, stop := context.WithCancel(ctx)
	stop()
	_, err = client.ListFRPClientVersions(canceled, &pb.ListFRPClientVersionsRequest{Base: base})
	require.Equal(t, codes.Canceled, status.Code(err))
	require.NoError(t, instance.GetDBManager().GetDefaultDB().Migrator().DropTable(&models.FRPClient{}))
	list, err := client.ListFRPClientVersions(ctx, &pb.ListFRPClientVersionsRequest{Base: base})
	require.Equal(t, codes.Internal, status.Code(err))
	require.Nil(t, list, "query failure must not become a successful empty list")
	got, err := client.PullFRPClientConfig(ctx, &pb.PullFRPClientConfigRequest{Base: base, FrpClientId: "one"})
	require.Equal(t, codes.Internal, status.Code(err))
	require.Nil(t, got)
}
