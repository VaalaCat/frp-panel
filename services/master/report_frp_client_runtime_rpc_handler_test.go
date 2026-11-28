package master

import (
	"context"
	"testing"
	"time"

	frpclient "github.com/VaalaCat/frp-panel/biz/master/frp/client"
	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/frpc"
	"github.com/samber/lo"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
)

func TestFRPClientRuntimeReportAndQuery(t *testing.T) {
	instance := newFRPRPCTestApp(t)
	instance.SetFRPClientRuntimeCache(frpc.NewFRPClientRuntimeCache(instance.GetControlConnections()))
	require.NoError(t, instance.GetDBManager().GetDefaultDB().Create(&models.FRPClient{FRPClientID: "one", AgentID: lo.ToPtr("a1"), TenantID: 1, OwnerUserID: 1, Version: 6}).Error)
	client := agentControlClientForServer(t, instance)
	stream, ack := registerAgent(t, client)
	defer stream.CloseSend()
	require.Eventually(t, func() bool {
		return instance.GetControlConnections().AgentConnection("a1").GetSessionId() == ack.SessionId
	}, time.Second, time.Millisecond)
	req := &pb.ReportFRPClientRuntimeRequest{Base: &pb.AgentBase{AgentId: "a1", Secret: "secret"}, SessionId: ack.SessionId, Sequence: 1, Runtime: &pb.FRPClientRuntimeInfo{FrpClientId: "one", AttemptedVersion: 6, AppliedVersion: 5, Running: true, ApplyError: "invalid new config", DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING}}
	_, err := client.ReportFRPClientRuntime(context.Background(), req)
	require.NoError(t, err)
	ctx := app.NewContext(context.WithValue(context.Background(), defs.UserInfoKey, &models.UserEntity{TenantID: 1, UserID: 1}), instance)
	response, err := frpclient.GetFRPClientRuntime(ctx, &pb.GetFRPClientRuntimeRequest{FrpClientId: "one"})
	require.NoError(t, err)
	require.EqualValues(t, 6, response.TargetVersion)
	require.EqualValues(t, 5, response.Runtime.AppliedVersion)
	require.Equal(t, "invalid new config", response.Runtime.ApplyError)
	require.True(t, response.Runtime.Running)
	require.Equal(t, pb.FRPRuntimeFreshness_FRP_RUNTIME_FRESHNESS_FRESH, response.Freshness)
	received := response.ReceivedAtMs
	require.NoError(t, stream.Send(agentPing(ack)))
	_, err = stream.Recv()
	require.NoError(t, err)
	require.Equal(t, received, instance.GetFRPClientRuntimeCache().Get("a1", "one").ReceivedAt.UnixMilli(), "心跳不刷新实例报告时间")
	req.Runtime.Running = false
	_, err = client.ReportFRPClientRuntime(context.Background(), req)
	require.NoError(t, err)
	response, err = frpclient.GetFRPClientRuntime(ctx, &pb.GetFRPClientRuntimeRequest{FrpClientId: "one"})
	require.NoError(t, err)
	require.True(t, response.Runtime.Running, "重复序号不能改变状态")
	require.Equal(t, received, response.ReceivedAtMs)
	req.Sequence = 2
	_, err = client.ReportFRPClientRuntime(context.Background(), req)
	require.NoError(t, err)
	response, err = frpclient.GetFRPClientRuntime(ctx, &pb.GetFRPClientRuntimeRequest{FrpClientId: "one"})
	require.NoError(t, err)
	require.False(t, response.Runtime.Running, "配置版本不变也应更新运行退出")
	instance.GetControlConnections().Get("a1").Terminate(nil)
	response, err = frpclient.GetFRPClientRuntime(ctx, &pb.GetFRPClientRuntimeRequest{FrpClientId: "one"})
	require.NoError(t, err)
	require.Equal(t, pb.FRPRuntimeFreshness_FRP_RUNTIME_FRESHNESS_STALE, response.Freshness)
	instance.SetFRPClientRuntimeCache(frpc.NewFRPClientRuntimeCache(instance.GetControlConnections()))
	response, err = frpclient.GetFRPClientRuntime(ctx, &pb.GetFRPClientRuntimeRequest{FrpClientId: "one"})
	require.NoError(t, err)
	require.Nil(t, response.Runtime)
	require.Equal(t, pb.FRPRuntimeFreshness_FRP_RUNTIME_FRESHNESS_UNKNOWN, response.Freshness)
}

func TestFRPClientRuntimeReportRejectsInvalidIdentityAndVersions(t *testing.T) {
	instance := newFRPRPCTestApp(t)
	instance.SetFRPClientRuntimeCache(frpc.NewFRPClientRuntimeCache(instance.GetControlConnections()))
	instance.GetControlConnections().Publish(defs.NewConnector("a1", "s", nil))
	for _, record := range []models.FRPClient{
		{FRPClientID: "one", AgentID: lo.ToPtr("a1"), TenantID: 1, OwnerUserID: 1, Version: 3},
		{FRPClientID: "unbound", TenantID: 1, OwnerUserID: 1, Version: 3, ConfigMode: models.FRPConfigModeStructured},
		{FRPClientID: "foreign", AgentID: lo.ToPtr("a2"), TenantID: 1, OwnerUserID: 1, Version: 3},
		{FRPClientID: "foreign-owner", AgentID: lo.ToPtr("a1"), TenantID: 1, OwnerUserID: 2, Version: 3},
		{FRPClientID: "foreign-tenant", AgentID: lo.ToPtr("a1"), TenantID: 2, OwnerUserID: 1, Version: 3},
	} {
		require.NoError(t, instance.GetDBManager().GetDefaultDB().Create(&record).Error)
	}
	client := agentControlClientForServer(t, instance)
	good := &pb.ReportFRPClientRuntimeRequest{Base: &pb.AgentBase{AgentId: "a1", Secret: "secret"}, SessionId: "s", Sequence: 1, Runtime: &pb.FRPClientRuntimeInfo{FrpClientId: "one", AttemptedVersion: 1, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING, ApplyError: "cannot apply"}}
	for _, test := range []struct {
		name   string
		modify func(*pb.ReportFRPClientRuntimeRequest)
		code   codes.Code
	}{
		{"credentials", func(r *pb.ReportFRPClientRuntimeRequest) { r.Base.Secret = "wrong" }, codes.Unauthenticated},
		{"old session", func(r *pb.ReportFRPClientRuntimeRequest) { r.SessionId = "old" }, codes.FailedPrecondition},
		{"zero sequence", func(r *pb.ReportFRPClientRuntimeRequest) { r.Sequence = 0 }, codes.InvalidArgument},
		{"nil runtime", func(r *pb.ReportFRPClientRuntimeRequest) { r.Runtime = nil }, codes.InvalidArgument},
		{"future version", func(r *pb.ReportFRPClientRuntimeRequest) { r.Runtime.AttemptedVersion = 4 }, codes.InvalidArgument},
		{"zero attempt", func(r *pb.ReportFRPClientRuntimeRequest) { r.Runtime.AttemptedVersion = 0 }, codes.InvalidArgument},
		{"negative applied", func(r *pb.ReportFRPClientRuntimeRequest) { r.Runtime.AppliedVersion = -1 }, codes.InvalidArgument},
		{"applied beyond attempted", func(r *pb.ReportFRPClientRuntimeRequest) { r.Runtime.AppliedVersion = 2 }, codes.InvalidArgument},
		{"invalid desired", func(r *pb.ReportFRPClientRuntimeRequest) {
			r.Runtime.DesiredState = pb.FRPDesiredState_FRP_DESIRED_STATE_UNSPECIFIED
		}, codes.InvalidArgument},
	} {
		t.Run(test.name, func(t *testing.T) {
			req := proto.Clone(good).(*pb.ReportFRPClientRuntimeRequest)
			test.modify(req)
			_, err := client.ReportFRPClientRuntime(context.Background(), req)
			require.Equal(t, test.code, status.Code(err))
		})
	}
	for _, id := range []string{"unbound", "foreign", "foreign-owner", "foreign-tenant", "missing"} {
		req := proto.Clone(good).(*pb.ReportFRPClientRuntimeRequest)
		req.Runtime.FrpClientId = id
		_, err := client.ReportFRPClientRuntime(context.Background(), req)
		require.Equal(t, codes.NotFound, status.Code(err), id)
	}
	ctx := app.NewContext(context.WithValue(context.Background(), defs.UserInfoKey, &models.UserEntity{TenantID: 1, UserID: 1}), instance)
	unbound, err := frpclient.GetFRPClientRuntime(ctx, &pb.GetFRPClientRuntimeRequest{FrpClientId: "unbound"})
	require.NoError(t, err)
	require.Nil(t, unbound.Runtime)
	require.Nil(t, unbound.AgentConnection)
	require.Equal(t, pb.FRPRuntimeFreshness_FRP_RUNTIME_FRESHNESS_UNKNOWN, unbound.Freshness)
	require.Nil(t, instance.GetFRPClientRuntimeCache().Get("a1", "one"))
	_, err = client.ReportFRPClientRuntime(context.Background(), good)
	require.NoError(t, err, "首次应用失败允许 applied_version 为 0")
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = client.ReportFRPClientRuntime(canceled, good)
	require.Equal(t, codes.Canceled, status.Code(err))
	require.NoError(t, instance.GetDBManager().GetDefaultDB().Migrator().DropTable(&models.FRPClient{}))
	_, err = client.ReportFRPClientRuntime(context.Background(), good)
	require.Equal(t, codes.Internal, status.Code(err))
}
