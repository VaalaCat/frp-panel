package master

import (
	"context"
	"testing"
	"time"

	frpserver "github.com/VaalaCat/frp-panel/biz/master/frp/server"
	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/frps"
	"github.com/samber/lo"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
)

func TestFRPServerRuntimeReportAndQuery(t *testing.T) {
	instance := newFRPRPCTestApp(t)
	instance.SetFRPServerRuntimeCache(frps.NewFRPServerRuntimeCache(instance.GetControlConnections()))
	require.NoError(t, instance.GetDBManager().GetDefaultDB().Create(&models.FRPServer{
		FRPServerID: "one", Name: "one", AgentID: lo.ToPtr("a1"), TenantID: 1, OwnerUserID: 1,
		Version: 6, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING,
	}).Error)
	client := agentControlClientForServer(t, instance)
	stream, ack := registerAgent(t, client)
	defer stream.CloseSend()
	require.Eventually(t, func() bool {
		return instance.GetControlConnections().AgentConnection("a1").GetSessionId() == ack.SessionId
	}, time.Second, time.Millisecond)
	req := &pb.ReportFRPServerRuntimeRequest{
		Base: &pb.AgentBase{AgentId: "a1", Secret: "secret"}, SessionId: ack.SessionId, Sequence: 1,
		Runtime: &pb.FRPServerRuntimeInfo{FrpServerId: "one", AttemptedVersion: 6, AppliedVersion: 5, Running: true, ApplyError: "invalid new config", DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING},
	}
	_, err := client.ReportFRPServerRuntime(context.Background(), req)
	require.NoError(t, err)
	ctx := app.NewContext(context.WithValue(context.Background(), defs.UserInfoKey, &models.UserEntity{TenantID: 1, UserID: 1}), instance)
	response, err := frpserver.GetFRPServerRuntime(ctx, &pb.GetFRPServerRuntimeRequest{FrpServerId: "one"})
	require.NoError(t, err)
	require.EqualValues(t, 6, response.TargetVersion)
	require.EqualValues(t, 5, response.Runtime.AppliedVersion)
	require.Equal(t, "invalid new config", response.Runtime.ApplyError)
	require.True(t, response.Runtime.Running)
	require.Equal(t, pb.FRPRuntimeFreshness_FRP_RUNTIME_FRESHNESS_FRESH, response.Freshness)
	received := response.ReceivedAtMs
	req.Runtime.Running = false
	_, err = client.ReportFRPServerRuntime(context.Background(), req)
	require.NoError(t, err)
	response, err = frpserver.GetFRPServerRuntime(ctx, &pb.GetFRPServerRuntimeRequest{FrpServerId: "one"})
	require.NoError(t, err)
	require.True(t, response.Runtime.Running, "重复序号不能改变状态")
	require.Equal(t, received, response.ReceivedAtMs)
	req.Sequence = 2
	_, err = client.ReportFRPServerRuntime(context.Background(), req)
	require.NoError(t, err)
	response, err = frpserver.GetFRPServerRuntime(ctx, &pb.GetFRPServerRuntimeRequest{FrpServerId: "one"})
	require.NoError(t, err)
	require.False(t, response.Runtime.Running)
	instance.GetControlConnections().Get("a1").Terminate(nil)
	response, err = frpserver.GetFRPServerRuntime(ctx, &pb.GetFRPServerRuntimeRequest{FrpServerId: "one"})
	require.NoError(t, err)
	require.Equal(t, pb.FRPRuntimeFreshness_FRP_RUNTIME_FRESHNESS_STALE, response.Freshness)
	instance.SetFRPServerRuntimeCache(frps.NewFRPServerRuntimeCache(instance.GetControlConnections()))
	response, err = frpserver.GetFRPServerRuntime(ctx, &pb.GetFRPServerRuntimeRequest{FrpServerId: "one"})
	require.NoError(t, err)
	require.Nil(t, response.Runtime)
	require.Equal(t, pb.FRPRuntimeFreshness_FRP_RUNTIME_FRESHNESS_UNKNOWN, response.Freshness)
}

func TestFRPServerRuntimeReportRejectsInvalidIdentityAndVersions(t *testing.T) {
	instance := newFRPRPCTestApp(t)
	instance.SetFRPServerRuntimeCache(frps.NewFRPServerRuntimeCache(instance.GetControlConnections()))
	instance.GetControlConnections().Publish(defs.NewConnector("a1", "s", nil))
	for _, record := range []models.FRPServer{
		{FRPServerID: "one", Name: "one", AgentID: lo.ToPtr("a1"), TenantID: 1, OwnerUserID: 1, Version: 3},
		{FRPServerID: "unbound", Name: "unbound", TenantID: 1, OwnerUserID: 1, Version: 3, ConfigMode: models.FRPConfigModeStructured},
		{FRPServerID: "foreign", Name: "foreign", AgentID: lo.ToPtr("a2"), TenantID: 1, OwnerUserID: 1, Version: 3},
		{FRPServerID: "foreign-owner", Name: "foreign-owner", AgentID: lo.ToPtr("a1"), TenantID: 1, OwnerUserID: 2, Version: 3},
		{FRPServerID: "foreign-tenant", Name: "foreign-tenant", AgentID: lo.ToPtr("a1"), TenantID: 2, OwnerUserID: 1, Version: 3},
	} {
		record.ConfigFormat = pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON
		record.DesiredState = pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING
		require.NoError(t, instance.GetDBManager().GetDefaultDB().Create(&record).Error)
	}
	client := agentControlClientForServer(t, instance)
	good := &pb.ReportFRPServerRuntimeRequest{
		Base: &pb.AgentBase{AgentId: "a1", Secret: "secret"}, SessionId: "s", Sequence: 1,
		Runtime: &pb.FRPServerRuntimeInfo{FrpServerId: "one", AttemptedVersion: 1, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING, ApplyError: "cannot apply"},
	}
	for _, test := range []struct {
		name   string
		modify func(*pb.ReportFRPServerRuntimeRequest)
		code   codes.Code
	}{
		{"credentials", func(r *pb.ReportFRPServerRuntimeRequest) { r.Base.Secret = "wrong" }, codes.Unauthenticated},
		{"old session", func(r *pb.ReportFRPServerRuntimeRequest) { r.SessionId = "old" }, codes.FailedPrecondition},
		{"zero sequence", func(r *pb.ReportFRPServerRuntimeRequest) { r.Sequence = 0 }, codes.InvalidArgument},
		{"nil runtime", func(r *pb.ReportFRPServerRuntimeRequest) { r.Runtime = nil }, codes.InvalidArgument},
		{"future version", func(r *pb.ReportFRPServerRuntimeRequest) { r.Runtime.AttemptedVersion = 4 }, codes.InvalidArgument},
		{"zero attempt", func(r *pb.ReportFRPServerRuntimeRequest) { r.Runtime.AttemptedVersion = 0 }, codes.InvalidArgument},
		{"negative applied", func(r *pb.ReportFRPServerRuntimeRequest) { r.Runtime.AppliedVersion = -1 }, codes.InvalidArgument},
		{"applied beyond attempted", func(r *pb.ReportFRPServerRuntimeRequest) { r.Runtime.AppliedVersion = 2 }, codes.InvalidArgument},
		{"invalid desired", func(r *pb.ReportFRPServerRuntimeRequest) {
			r.Runtime.DesiredState = pb.FRPDesiredState_FRP_DESIRED_STATE_UNSPECIFIED
		}, codes.InvalidArgument},
	} {
		t.Run(test.name, func(t *testing.T) {
			req := proto.Clone(good).(*pb.ReportFRPServerRuntimeRequest)
			test.modify(req)
			_, err := client.ReportFRPServerRuntime(context.Background(), req)
			require.Equal(t, test.code, status.Code(err))
		})
	}
	for _, id := range []string{"unbound", "foreign", "foreign-owner", "foreign-tenant", "missing"} {
		req := proto.Clone(good).(*pb.ReportFRPServerRuntimeRequest)
		req.Runtime.FrpServerId = id
		_, err := client.ReportFRPServerRuntime(context.Background(), req)
		require.Equal(t, codes.NotFound, status.Code(err), id)
	}
	ctx := app.NewContext(context.WithValue(context.Background(), defs.UserInfoKey, &models.UserEntity{TenantID: 1, UserID: 1}), instance)
	unbound, err := frpserver.GetFRPServerRuntime(ctx, &pb.GetFRPServerRuntimeRequest{FrpServerId: "unbound"})
	require.NoError(t, err)
	require.Nil(t, unbound.Runtime)
	require.Nil(t, unbound.AgentConnection)
	require.Equal(t, pb.FRPRuntimeFreshness_FRP_RUNTIME_FRESHNESS_UNKNOWN, unbound.Freshness)
	require.Nil(t, instance.GetFRPServerRuntimeCache().Get("a1", "one"))
	_, err = client.ReportFRPServerRuntime(context.Background(), good)
	require.NoError(t, err)
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = client.ReportFRPServerRuntime(canceled, good)
	require.Equal(t, codes.Canceled, status.Code(err))
	require.NoError(t, instance.GetDBManager().GetDefaultDB().Migrator().DropTable(&models.FRPServer{}))
	_, err = client.ReportFRPServerRuntime(context.Background(), good)
	require.Equal(t, codes.Internal, status.Code(err))
}
