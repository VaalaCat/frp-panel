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

func TestFRPServerVersionRPCIsolationAndRawConfig(t *testing.T) {
	instance := newFRPRPCTestApp(t)
	db := instance.GetDBManager().GetDefaultDB()
	records := []models.FRPServer{
		{FRPServerID: "one", AgentID: lo.ToPtr("a1"), TenantID: 1, OwnerUserID: 1, Version: 7, ConfigMode: models.FRPConfigModeRaw, RawConfig: []byte("# raw\r\n invalid\x00"), ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_YAML, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED},
		{FRPServerID: "two", AgentID: lo.ToPtr("a1"), TenantID: 1, OwnerUserID: 1, Version: 2, ConfigMode: models.FRPConfigModeRaw},
		{FRPServerID: "unbound", TenantID: 1, OwnerUserID: 1, Version: 1},
		{FRPServerID: "other-agent", AgentID: lo.ToPtr("a2"), TenantID: 1, OwnerUserID: 1, Version: 1},
		{FRPServerID: "other-owner", AgentID: lo.ToPtr("a1"), TenantID: 1, OwnerUserID: 2, Version: 1},
		{FRPServerID: "other-tenant", AgentID: lo.ToPtr("a1"), TenantID: 2, OwnerUserID: 1, Version: 1},
	}
	require.NoError(t, db.Create(&records).Error)
	client := agentControlClientForServer(t, instance)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	base := &pb.AgentBase{AgentId: "a1", Secret: "secret"}

	list, err := client.ListFRPServerVersions(ctx, &pb.ListFRPServerVersionsRequest{Base: base})
	require.NoError(t, err)
	require.Equal(t, pb.RespCode_RESP_CODE_SUCCESS, list.GetStatus().GetCode())
	require.Len(t, list.GetServers(), 2)
	require.Equal(t, "one", list.Servers[0].GetFrpServerId())
	require.EqualValues(t, 7, list.Servers[0].GetVersion())
	require.Equal(t, "two", list.Servers[1].GetFrpServerId())

	truncated, err := client.ListFRPServerVersions(ctx, &pb.ListFRPServerVersionsRequest{Base: base}, grpc.MaxCallRecvMsgSize(1))
	require.Equal(t, codes.ResourceExhausted, status.Code(err))
	require.Nil(t, truncated, "transport failure must not expose a partial success list")

	got, err := client.PullFRPServerConfig(ctx, &pb.PullFRPServerConfigRequest{Base: base, FrpServerId: "one"})
	require.NoError(t, err)
	require.True(t, proto.Equal(records[0].ToPB(), got.GetServer()))
	for _, id := range []string{"unbound", "other-agent", "other-owner", "other-tenant", "missing"} {
		response, err := client.PullFRPServerConfig(ctx, &pb.PullFRPServerConfigRequest{Base: base, FrpServerId: id})
		require.Equal(t, codes.NotFound, status.Code(err), id)
		require.Nil(t, response)
	}

	require.NoError(t, db.Create(&models.Agent{AgentID: "zero", Secret: "zero-secret", OwnerUserID: 3}).Error)
	list, err = client.ListFRPServerVersions(ctx, &pb.ListFRPServerVersionsRequest{Base: &pb.AgentBase{AgentId: "zero", Secret: "zero-secret"}})
	require.NoError(t, err)
	require.Empty(t, list.GetServers())
}

func TestFRPServerVersionRPCErrors(t *testing.T) {
	instance := newFRPRPCTestApp(t)
	client := agentControlClientForServer(t, instance)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	for _, base := range []*pb.AgentBase{nil, {}, {AgentId: "a1"}, {AgentId: "a1", Secret: "wrong"}, {AgentId: "missing", Secret: "secret"}} {
		list, err := client.ListFRPServerVersions(ctx, &pb.ListFRPServerVersionsRequest{Base: base})
		require.Equal(t, codes.Unauthenticated, status.Code(err))
		require.Nil(t, list)
		got, err := client.PullFRPServerConfig(ctx, &pb.PullFRPServerConfigRequest{Base: base, FrpServerId: "one"})
		require.Equal(t, codes.Unauthenticated, status.Code(err))
		require.Nil(t, got)
	}
	base := &pb.AgentBase{AgentId: "a1", Secret: "secret"}
	_, err := client.PullFRPServerConfig(ctx, &pb.PullFRPServerConfigRequest{Base: base})
	require.Equal(t, codes.InvalidArgument, status.Code(err))
	canceled, stop := context.WithCancel(ctx)
	stop()
	_, err = client.ListFRPServerVersions(canceled, &pb.ListFRPServerVersionsRequest{Base: base})
	require.Equal(t, codes.Canceled, status.Code(err))
	require.NoError(t, instance.GetDBManager().GetDefaultDB().Migrator().DropTable(&models.FRPServer{}))
	list, err := client.ListFRPServerVersions(ctx, &pb.ListFRPServerVersionsRequest{Base: base})
	require.Equal(t, codes.Internal, status.Code(err))
	require.Nil(t, list)
	got, err := client.PullFRPServerConfig(ctx, &pb.PullFRPServerConfigRequest{Base: base, FrpServerId: "one"})
	require.Equal(t, codes.Internal, status.Code(err))
	require.Nil(t, got)
}
