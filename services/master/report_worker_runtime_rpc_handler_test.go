package master

import (
	"context"
	"testing"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
)

func TestWorkerRuntimeReportSeparatesAgents(t *testing.T) {
	instance, _ := newWorkerRuntimeTestApp(t)
	client := agentControlClientForServer(t, instance)
	for _, report := range []struct {
		agentID, secret, session string
		running                  bool
	}{
		{agentID: "a1", secret: "secret", session: "session-1", running: true},
		{agentID: "a2", secret: "secret-2", session: "session-2", running: false},
	} {
		response, err := client.ReportWorkerRuntime(context.Background(), &pb.ReportWorkerRuntimeRequest{
			Base:      &pb.AgentBase{AgentId: report.agentID, Secret: report.secret},
			SessionId: report.session,
			Sequence:  1,
			Runtime: &pb.WorkerRuntimeInfo{
				WorkerId: "worker", AttemptedVersion: 1, AppliedVersion: 1, Running: report.running,
			},
		})
		require.NoError(t, err)
		require.Equal(t, pb.RespCode_RESP_CODE_SUCCESS, response.GetStatus().GetCode())
	}
	require.True(t, instance.GetWorkerRuntimeCache().Get("a1", "worker").Runtime.GetRunning())
	require.False(t, instance.GetWorkerRuntimeCache().Get("a2", "worker").Runtime.GetRunning())
}

func TestWorkerRuntimeReportRejectsInvalidIdentityAndVersions(t *testing.T) {
	instance, owner := newWorkerRuntimeTestApp(t)
	client := agentControlClientForServer(t, instance)
	good := &pb.ReportWorkerRuntimeRequest{
		Base:      &pb.AgentBase{AgentId: "a1", Secret: "secret"},
		SessionId: "session-1",
		Sequence:  1,
		Runtime:   &pb.WorkerRuntimeInfo{WorkerId: "worker", AttemptedVersion: 1, AppliedVersion: 1},
	}
	for _, test := range []struct {
		name   string
		modify func(*pb.ReportWorkerRuntimeRequest)
		code   codes.Code
	}{
		{name: "credentials", modify: func(req *pb.ReportWorkerRuntimeRequest) { req.Base.Secret = "wrong" }, code: codes.Unauthenticated},
		{name: "old session", modify: func(req *pb.ReportWorkerRuntimeRequest) { req.SessionId = "old" }, code: codes.FailedPrecondition},
		{name: "zero sequence", modify: func(req *pb.ReportWorkerRuntimeRequest) { req.Sequence = 0 }, code: codes.InvalidArgument},
		{name: "nil runtime", modify: func(req *pb.ReportWorkerRuntimeRequest) { req.Runtime = nil }, code: codes.InvalidArgument},
		{name: "empty worker", modify: func(req *pb.ReportWorkerRuntimeRequest) { req.Runtime.WorkerId = "" }, code: codes.InvalidArgument},
		{name: "negative attempted", modify: func(req *pb.ReportWorkerRuntimeRequest) { req.Runtime.AttemptedVersion = -1 }, code: codes.InvalidArgument},
		{name: "negative applied", modify: func(req *pb.ReportWorkerRuntimeRequest) { req.Runtime.AppliedVersion = -1 }, code: codes.InvalidArgument},
		{name: "applied beyond attempted", modify: func(req *pb.ReportWorkerRuntimeRequest) { req.Runtime.AppliedVersion = 2 }, code: codes.InvalidArgument},
		{name: "future version", modify: func(req *pb.ReportWorkerRuntimeRequest) {
			req.Runtime.AttemptedVersion = 2
			req.Runtime.AppliedVersion = 1
		}, code: codes.InvalidArgument},
	} {
		t.Run(test.name, func(t *testing.T) {
			req := proto.Clone(good).(*pb.ReportWorkerRuntimeRequest)
			test.modify(req)
			_, err := client.ReportWorkerRuntime(context.Background(), req)
			require.Equal(t, test.code, status.Code(err))
		})
	}

	ctx := app.NewContext(context.WithValue(context.Background(), defs.UserInfoKey, owner), instance)
	worker, err := dao.NewQuery(ctx).GetWorkerForOwner(owner, "worker")
	require.NoError(t, err)
	worker.Agents = []models.Agent{{AgentID: "a2"}}
	_, err = dao.NewMutation(ctx).UpdateWorkerForAgents(owner, 1, worker)
	require.NoError(t, err)
	_, err = client.ReportWorkerRuntime(context.Background(), good)
	require.Equal(t, codes.NotFound, status.Code(err))
}
