package master

import (
	"context"
	"testing"
	"time"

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

func TestWorkerVersionAndConfigRPC(t *testing.T) {
	instance := newControlServerTestApp(t)
	db := instance.GetDBManager().GetDefaultDB()
	require.NoError(t, db.AutoMigrate(&models.Worker{}, &models.FRPClient{}, &models.FRPClientProxy{}, &models.FRPClientVisitor{}))
	owner := &models.UserEntity{UserID: 1, TenantID: 1}
	ctx := app.NewContext(context.WithValue(context.Background(), defs.UserInfoKey, owner), instance)
	require.NoError(t, dao.NewMutation(ctx).CreateAgent(owner, &models.Agent{
		AgentID: "a2", Name: "a2", Secret: "secret-2",
	}))
	worker := &models.Worker{
		WorkerEntity: &models.WorkerEntity{
			ID: "worker", Name: "worker", CodeEntry: "entry.js", Code: "export default {}", ConfigTemplate: "config",
		},
		Agents: []models.Agent{{AgentID: "a1"}, {AgentID: "a2"}},
	}
	require.NoError(t, dao.NewMutation(ctx).CreateWorkerForAgents(owner, worker))

	client := agentControlClientForServer(t, instance)
	rpcCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	base := &pb.AgentBase{AgentId: "a1", Secret: "secret"}
	versions, err := client.ListWorkerVersions(rpcCtx, &pb.ListWorkerVersionsRequest{Base: base})
	require.NoError(t, err)
	require.Equal(t, pb.RespCode_RESP_CODE_SUCCESS, versions.GetStatus().GetCode())
	require.Equal(t, []*pb.WorkerVersion{{WorkerId: "worker", Version: 1}}, versions.GetWorkers())

	pulled, err := client.PullWorkerConfig(rpcCtx, &pb.PullWorkerConfigRequest{Base: base, WorkerId: "worker"})
	require.NoError(t, err)
	require.True(t, proto.Equal(worker.ToPB(), pulled.GetWorker()))

	for _, invalidBase := range []*pb.AgentBase{
		{AgentId: "a1", Secret: "wrong"},
		{AgentId: "missing", Secret: "secret"},
	} {
		response, err := client.ListWorkerVersions(rpcCtx, &pb.ListWorkerVersionsRequest{Base: invalidBase})
		require.Equal(t, codes.Unauthenticated, status.Code(err))
		require.Nil(t, response)
		pulled, err := client.PullWorkerConfig(rpcCtx, &pb.PullWorkerConfigRequest{Base: invalidBase, WorkerId: "worker"})
		require.Equal(t, codes.Unauthenticated, status.Code(err))
		require.Nil(t, pulled)
	}
	response, err := client.PullWorkerConfig(rpcCtx, &pb.PullWorkerConfigRequest{Base: base})
	require.Equal(t, codes.InvalidArgument, status.Code(err))
	require.Nil(t, response)

	worker.Agents = []models.Agent{{AgentID: "a2"}}
	_, err = dao.NewMutation(ctx).UpdateWorkerForAgents(owner, 1, worker)
	require.NoError(t, err)
	response, err = client.PullWorkerConfig(rpcCtx, &pb.PullWorkerConfigRequest{Base: base, WorkerId: "worker"})
	require.Equal(t, codes.NotFound, status.Code(err))
	require.Nil(t, response)
}
