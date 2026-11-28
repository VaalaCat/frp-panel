package worker

import (
	"context"
	"sync"
	"testing"

	bizagent "github.com/VaalaCat/frp-panel/biz/agent"
	"github.com/VaalaCat/frp-panel/conf"
	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/internal/testutil/rpctest"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/VaalaCat/frp-panel/services/workerd"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/proto"
)

type redeployControlStream struct {
	grpc.ServerStream
	master, agent app.Application
	beforeSend    func()
}

func (*redeployControlStream) Recv() (*pb.AgentMessage, error) { return nil, context.Canceled }

func (s *redeployControlStream) Send(message *pb.MasterMessage) error {
	if s.beforeSend != nil && message.GetEvent() == pb.Event_EVENT_REDEPLOY_WORKER {
		s.beforeSend()
	}
	response := bizagent.HandleMasterMessage(app.NewContext(context.Background(), s.agent), message)
	rpctest.Reply(s.master, message, response)
	return nil
}

type redeployMasterClient struct {
	pb.MasterClient
	master app.Application
}

func (c redeployMasterClient) Call() pb.MasterClient { return c }

func (c redeployMasterClient) PullWorkerConfig(ctx context.Context, req *pb.PullWorkerConfigRequest, _ ...grpc.CallOption) (*pb.PullWorkerConfigResponse, error) {
	return PullWorkerConfig(app.NewContext(ctx, c.master), req)
}

type redeployExecutor struct {
	mu     sync.Mutex
	starts map[string]int
}

func (e *redeployExecutor) RunCmd(id, _ string, _ []string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.starts[id]++
}

func (*redeployExecutor) ExitCmd(string) {}

func (*redeployExecutor) ExitAllCmd() {}

func (*redeployExecutor) UpdateBinaryPath(string) {}

func (e *redeployExecutor) count(id string) int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.starts[id]
}

func TestRedeployWorkerV2TargetsExistingAssignmentsWithoutChangingVersion(t *testing.T) {
	ctx, owner := newWorkerV2TestContext(t)
	instance := ctx.GetApp()
	instance.SetAgentRecvMap(&sync.Map{})
	bindings := rpctest.NewBindings(t, instance)
	created, err := CreateWorkerV2(ctx, &pb.CreateWorkerRequest{AgentIds: []string{"agent-a", "agent-b"}, Worker: &pb.Worker{Name: proto.String("redeployed"), Code: proto.String("same-version")}})
	require.NoError(t, err)
	executors := map[string]*redeployExecutor{}
	connectors := map[string]*defs.Connector{}
	streams := map[string]*redeployControlStream{}
	for _, id := range []string{"agent-a", "agent-b"} {
		device := app.NewApp()
		cfg := conf.Config{}
		cfg.Agent.ID, cfg.Agent.Secret = id, id+"-secret"
		cfg.Agent.Features.EnableFunctions = true
		cfg.Agent.Worker.WorkerdWorkDir = t.TempDir()
		device.SetConfig(cfg)
		device.SetMasterCli(redeployMasterClient{master: instance})
		executor := &redeployExecutor{starts: map[string]int{}}
		device.SetWorkerExecManager(executor)
		manager := workerd.NewWorkersManager()
		device.SetWorkersManager(manager)
		require.NoError(t, manager.ApplyWorker(app.NewContext(t.Context(), device), created.GetWorker()))
		stream := &redeployControlStream{master: instance, agent: device}
		connector := rpctest.NewConnector(id, stream)
		bindings.Publish(connector)
		executors[id], connectors[id], streams[id] = executor, connector, stream
	}
	req := &pb.RedeployWorkerRequest{WorkerId: created.GetWorkerId(), AgentIds: []string{"agent-a"}, ExpectedVersion: 1}
	response, err := RedeployWorkerV2(ctx, req)
	require.NoError(t, err)
	require.Equal(t, pb.RespCode_RESP_CODE_SUCCESS, response.GetStatus().GetCode())
	require.Equal(t, 2, executors["agent-a"].count(req.WorkerId))
	require.Equal(t, 1, executors["agent-b"].count(req.WorkerId))

	for _, user := range []*models.UserEntity{{UserID: 2, TenantID: 1}, {UserID: 1, TenantID: 2}} {
		_, err := RedeployWorkerV2(app.NewContext(context.WithValue(t.Context(), defs.UserInfoKey, user), instance), req)
		require.Error(t, err)
	}
	for _, invalid := range []*pb.RedeployWorkerRequest{
		{WorkerId: req.WorkerId, AgentIds: []string{"agent-a", "unassigned"}, ExpectedVersion: 1},
		{WorkerId: req.WorkerId, AgentIds: []string{"agent-a"}, ExpectedVersion: 2},
	} {
		_, err := RedeployWorkerV2(ctx, invalid)
		require.Error(t, err)
	}
	instance.GetControlConnections().RemoveIfCurrent("agent-b", connectors["agent-b"])
	_, err = RedeployWorkerV2(ctx, &pb.RedeployWorkerRequest{WorkerId: req.WorkerId, ExpectedVersion: 1})
	require.Error(t, err, "offline selection rejects whole batch")
	require.Equal(t, 2, executors["agent-a"].count(req.WorkerId), "rejected batch must not restart first target")
	bindings.Publish(rpctest.NewConnector("agent-b", streams["agent-b"]))
	_, err = RedeployWorkerV2(ctx, &pb.RedeployWorkerRequest{WorkerId: req.WorkerId, ExpectedVersion: 1})
	require.NoError(t, err, "empty selection redeploys all assignments")
	require.Equal(t, 3, executors["agent-a"].count(req.WorkerId))
	require.Equal(t, 2, executors["agent-b"].count(req.WorkerId))
	stored, err := dao.NewQuery(ctx).GetWorkerForOwner(owner, req.WorkerId)
	require.NoError(t, err)
	require.EqualValues(t, 1, stored.Version)
	require.Equal(t, []string{"agent-a", "agent-b"}, stored.ToPB().GetAgentIds())

	// 捕获连接后整体 Agent 被暂停，单 Worker 命令不能绕过暂停。
	agent, err := dao.NewQuery(ctx).GetAgent(owner, "agent-a")
	require.NoError(t, err)
	var updateErr error
	streams["agent-a"].beforeSend = func() {
		agent.DesiredState = pb.AgentDesiredState_AGENT_DESIRED_STATE_STOPPED
		updateErr = dao.NewMutation(ctx).UpdateAgentState(owner, agent.Version, agent)
	}
	_, err = RedeployWorkerV2(ctx, req)
	require.NoError(t, updateErr)
	require.Error(t, err)
	require.Equal(t, 3, executors["agent-a"].count(req.WorkerId), "paused agent must not restart the worker")
	agent.DesiredState = pb.AgentDesiredState_AGENT_DESIRED_STATE_RUNNING
	require.NoError(t, dao.NewMutation(ctx).UpdateAgentState(owner, agent.Version, agent))

	// 第一条发送时替换第二个连接，剩余命令只能失败，不能重放给新会话。
	streams["agent-a"].beforeSend = func() { bindings.Publish(rpctest.NewConnector("agent-b", streams["agent-b"])) }
	_, err = RedeployWorkerV2(ctx, &pb.RedeployWorkerRequest{WorkerId: req.WorkerId, ExpectedVersion: 1})
	require.Error(t, err)
	require.Equal(t, 2, executors["agent-b"].count(req.WorkerId), "replacement must not receive captured command")

	// 命令捕获连接后配置被更新，Agent 必须重新读取并拒绝旧版本。
	streams["agent-a"].beforeSend = func() {
		stored.Code = "new-version"
		_, updateErr = dao.NewMutation(ctx).UpdateWorkerForAgents(owner, 1, stored)
	}
	before := executors["agent-a"].count(req.WorkerId)
	_, err = RedeployWorkerV2(ctx, req)
	require.NoError(t, updateErr)
	require.Error(t, err)
	require.Equal(t, before, executors["agent-a"].count(req.WorkerId), "stale command must not restart the worker")

	// 分配撤销后迟到的命令同样不能重新部署到原 Agent。
	streams["agent-a"].beforeSend = func() {
		stored.Agents = workerAgents([]string{"agent-b"})
		_, updateErr = dao.NewMutation(ctx).UpdateWorkerForAgents(owner, 2, stored)
	}
	req.ExpectedVersion = 2
	_, err = RedeployWorkerV2(ctx, req)
	require.NoError(t, updateErr)
	require.Error(t, err)
	require.Equal(t, before, executors["agent-a"].count(req.WorkerId), "unassigned agent must not restart the worker")

	_, err = bizagent.RedeployWorker(app.NewContext(t.Context(), streams["agent-a"].agent), &pb.RedeployWorkerRequest{
		WorkerId: req.WorkerId, AgentIds: []string{"agent-b"}, ExpectedVersion: 3,
	})
	require.Error(t, err, "another agent's command must be rejected")
	require.Equal(t, before, executors["agent-a"].count(req.WorkerId))
}
