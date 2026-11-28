package agent

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/VaalaCat/frp-panel/conf"
	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/frpc"
	"github.com/VaalaCat/frp-panel/services/frps"
	"github.com/VaalaCat/frp-panel/services/wg"
	"github.com/VaalaCat/frp-panel/services/workerd"
	"github.com/sourcegraph/conc"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/proto"
)

type syncTestMaster struct {
	pb.MasterClient
	list       func(context.Context, *pb.ListFRPClientVersionsRequest) (*pb.ListFRPClientVersionsResponse, error)
	pull       func(context.Context, *pb.PullFRPClientConfigRequest) (*pb.PullFRPClientConfigResponse, error)
	listServer func(context.Context, *pb.ListFRPServerVersionsRequest) (*pb.ListFRPServerVersionsResponse, error)
	pullServer func(context.Context, *pb.PullFRPServerConfigRequest) (*pb.PullFRPServerConfigResponse, error)
	listWorker func(context.Context, *pb.ListWorkerVersionsRequest) (*pb.ListWorkerVersionsResponse, error)
	pullWorker func(context.Context, *pb.PullWorkerConfigRequest) (*pb.PullWorkerConfigResponse, error)
}

func (m *syncTestMaster) Call() pb.MasterClient { return m }

func (m *syncTestMaster) ReportFRPTraffic(context.Context, *pb.ReportFRPTrafficRequest, ...grpc.CallOption) (*pb.CommonResponse, error) {
	return &pb.CommonResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS}}, nil
}

func (m *syncTestMaster) ListFRPClientVersions(ctx context.Context, req *pb.ListFRPClientVersionsRequest, _ ...grpc.CallOption) (*pb.ListFRPClientVersionsResponse, error) {
	return m.list(ctx, req)
}

func (m *syncTestMaster) PullFRPClientConfig(ctx context.Context, req *pb.PullFRPClientConfigRequest, _ ...grpc.CallOption) (*pb.PullFRPClientConfigResponse, error) {
	return m.pull(ctx, req)
}

func (m *syncTestMaster) ListFRPServerVersions(ctx context.Context, req *pb.ListFRPServerVersionsRequest, _ ...grpc.CallOption) (*pb.ListFRPServerVersionsResponse, error) {
	if m.listServer == nil {
		return &pb.ListFRPServerVersionsResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS}}, nil
	}
	return m.listServer(ctx, req)
}

func (m *syncTestMaster) PullFRPServerConfig(ctx context.Context, req *pb.PullFRPServerConfigRequest, _ ...grpc.CallOption) (*pb.PullFRPServerConfigResponse, error) {
	return m.pullServer(ctx, req)
}

func (m *syncTestMaster) ListWorkerVersions(ctx context.Context, req *pb.ListWorkerVersionsRequest, _ ...grpc.CallOption) (*pb.ListWorkerVersionsResponse, error) {
	if m.listWorker == nil {
		return &pb.ListWorkerVersionsResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS}}, nil
	}
	return m.listWorker(ctx, req)
}

func (m *syncTestMaster) PullWorkerConfig(ctx context.Context, req *pb.PullWorkerConfigRequest, _ ...grpc.CallOption) (*pb.PullWorkerConfigResponse, error) {
	return m.pullWorker(ctx, req)
}

func syncTestList(version int64, desired pb.AgentDesiredState, clients ...*pb.FRPClientVersion) *pb.ListFRPClientVersionsResponse {
	return &pb.ListFRPClientVersionsResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS}, Agent: &pb.AgentInfo{AgentId: "agent", Version: version, DesiredState: desired}, Clients: clients}
}

func newSyncTestApp(master *syncTestMaster) app.Application {
	instance := app.NewApp()
	cfg := conf.Config{}
	cfg.Agent.ID, cfg.Agent.Secret = "agent", "secret"
	cfg.Agent.Features.EnableFunctions = true
	instance.SetConfig(cfg)
	instance.SetMasterCli(master)
	instance.SetFRPClientManager(frpc.NewFRPClientManager())
	instance.SetFRPServerManager(frps.NewFRPServerManager())
	instance.SetWorkersManager(workerd.NewWorkersManager())
	instance.SetWireGuardManager(wg.NewWireGuardManager(instance))
	return instance
}

func startSyncTest(t *testing.T, instance app.Application) (app.AgentController, context.CancelFunc) {
	t.Helper()
	root, cancel := context.WithCancel(context.Background())
	controller := NewAgentController(instance)
	instance.SetAgentController(controller)
	var workers conc.WaitGroup
	workers.Go(func() { controller.Run(root) })
	t.Cleanup(func() {
		cancel()
		workers.Wait()
		instance.GetFRPClientManager().DeleteAll()
		instance.GetFRPServerManager().DeleteAll()
		instance.GetWorkersManager().DeleteAllWorkers(app.NewContext(context.Background(), instance))
	})
	return controller, cancel
}

func TestValidateWorkerVersionList(t *testing.T) {
	tests := []struct {
		name string
		resp *pb.ListWorkerVersionsResponse
	}{
		{name: "unsuccessful response", resp: &pb.ListWorkerVersionsResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_INVALID}}},
		{name: "nil item", resp: &pb.ListWorkerVersionsResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS}, Workers: []*pb.WorkerVersion{nil}}},
		{name: "empty ID", resp: &pb.ListWorkerVersionsResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS}, Workers: []*pb.WorkerVersion{{Version: 1}}}},
		{name: "zero version", resp: &pb.ListWorkerVersionsResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS}, Workers: []*pb.WorkerVersion{{WorkerId: "one"}}}},
		{name: "duplicate ID", resp: &pb.ListWorkerVersionsResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS}, Workers: []*pb.WorkerVersion{{WorkerId: "one", Version: 1}, {WorkerId: "one", Version: 2}}}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := validateWorkerVersionList(test.resp)
			require.Error(t, err)
		})
	}

	ids, err := validateWorkerVersionList(&pb.ListWorkerVersionsResponse{
		Status:  &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS},
		Workers: []*pb.WorkerVersion{{WorkerId: "one", Version: 1}, {WorkerId: "two", Version: 2}},
	})
	require.NoError(t, err)
	require.Equal(t, []string{"one", "two"}, ids)
}

func TestWorkerVersionListFailureKeepsAllLocalInstances(t *testing.T) {
	master := &syncTestMaster{
		list: func(context.Context, *pb.ListFRPClientVersionsRequest) (*pb.ListFRPClientVersionsResponse, error) {
			return syncTestList(1, pb.AgentDesiredState_AGENT_DESIRED_STATE_RUNNING), nil
		},
		listWorker: func(context.Context, *pb.ListWorkerVersionsRequest) (*pb.ListWorkerVersionsResponse, error) {
			return nil, errors.New("worker list unavailable")
		},
	}
	instance := newSyncTestApp(master)
	cfg := instance.GetConfig()
	cfg.Agent.Features.EnableFunctions = true
	instance.SetConfig(cfg)
	ctx := app.NewContext(context.Background(), instance)
	require.NoError(t, ApplyFRPClient(context.Background(), instance.GetFRPClientManager(), &pb.FRPClientInfo{
		FrpClientId: "client", Version: 1, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED,
	}))
	require.NoError(t, instance.GetWorkersManager().RunWorker(ctx, "worker", testWorkerController{}))

	controller := NewAgentController(instance).(*agentControllerImpl)
	require.Error(t, controller.pullConfig(context.Background()))
	require.Equal(t, []string{"client"}, instance.GetFRPClientManager().List())
	require.Equal(t, []string{"worker"}, instance.GetWorkersManager().ListWorkers())
}

func TestWorkerPullFailureDoesNotBlockOtherWorkers(t *testing.T) {
	master := &syncTestMaster{
		list: func(context.Context, *pb.ListFRPClientVersionsRequest) (*pb.ListFRPClientVersionsResponse, error) {
			return syncTestList(1, pb.AgentDesiredState_AGENT_DESIRED_STATE_RUNNING), nil
		},
		listWorker: func(context.Context, *pb.ListWorkerVersionsRequest) (*pb.ListWorkerVersionsResponse, error) {
			return &pb.ListWorkerVersionsResponse{
				Status:  &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS},
				Workers: []*pb.WorkerVersion{{WorkerId: "broken", Version: 1}, {WorkerId: "working", Version: 1}},
			}, nil
		},
	}
	master.pullWorker = func(_ context.Context, req *pb.PullWorkerConfigRequest) (*pb.PullWorkerConfigResponse, error) {
		if req.GetWorkerId() == "broken" {
			return nil, errors.New("pull failed")
		}
		worker := &pb.Worker{WorkerId: proto.String("working"), Version: 1, Code: proto.String("code")}
		workerd.FillWorkerValue(worker, 1)
		worker.AgentIds = []string{"agent"}
		return &pb.PullWorkerConfigResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS}, Worker: worker}, nil
	}
	instance := newSyncTestApp(master)
	cfg := instance.GetConfig()
	cfg.Agent.Worker.WorkerdWorkDir = t.TempDir()
	instance.SetConfig(cfg)
	instance.SetWorkerExecManager(noOpWorkerExecManager{})

	controller := NewAgentController(instance).(*agentControllerImpl)
	require.Error(t, controller.pullConfig(context.Background()))
	working, found := instance.GetWorkersManager().GetWorkerRuntime(app.NewContext(context.Background(), instance), "working")
	require.True(t, found)
	require.EqualValues(t, 1, working.GetAppliedVersion())
	broken, found := instance.GetWorkersManager().GetWorkerRuntime(app.NewContext(context.Background(), instance), "broken")
	require.True(t, found)
	require.EqualValues(t, 1, broken.GetAttemptedVersion())
	require.Contains(t, broken.GetApplyError(), "pull failed")
}

func TestStoppedAgentDeletesUnassignedWorkerAndKeepsAssignedConfig(t *testing.T) {
	master := &syncTestMaster{
		list: func(context.Context, *pb.ListFRPClientVersionsRequest) (*pb.ListFRPClientVersionsResponse, error) {
			return syncTestList(1, pb.AgentDesiredState_AGENT_DESIRED_STATE_STOPPED), nil
		},
		listWorker: func(context.Context, *pb.ListWorkerVersionsRequest) (*pb.ListWorkerVersionsResponse, error) {
			return &pb.ListWorkerVersionsResponse{
				Status:  &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS},
				Workers: []*pb.WorkerVersion{{WorkerId: "keep", Version: 1}},
			}, nil
		},
	}
	instance := newSyncTestApp(master)
	cfg := instance.GetConfig()
	cfg.Agent.Worker.WorkerdWorkDir = t.TempDir()
	instance.SetConfig(cfg)
	instance.SetWorkerExecManager(noOpWorkerExecManager{})
	workerCtx := app.NewContext(context.Background(), instance)
	for _, workerID := range []string{"keep", "delete"} {
		worker := &pb.Worker{WorkerId: proto.String(workerID), Version: 1, Code: proto.String(workerID), AgentIds: []string{"agent"}}
		workerd.FillWorkerValue(worker, 1)
		require.NoError(t, instance.GetWorkersManager().ApplyWorker(workerCtx, worker))
	}

	controller := NewAgentController(instance).(*agentControllerImpl)
	require.NoError(t, controller.pullConfig(context.Background()))
	require.Equal(t, []string{"keep"}, instance.GetWorkersManager().ListWorkers())
	runtimeInfo, found := instance.GetWorkersManager().GetWorkerRuntime(workerCtx, "keep")
	require.True(t, found)
	require.EqualValues(t, 1, runtimeInfo.GetAppliedVersion())
	require.False(t, runtimeInfo.GetRunning())
	_, found = instance.GetWorkersManager().GetWorkerRuntime(workerCtx, "delete")
	require.False(t, found)
}

type testWorkerController struct{}

func (testWorkerController) Init(*app.Context) error { return nil }
func (testWorkerController) RunWorker(*app.Context)  {}
func (testWorkerController) StopWorker(*app.Context) {}
func (testWorkerController) GarbageCollect()         {}

type noOpWorkerExecManager struct{}

func (noOpWorkerExecManager) RunCmd(string, string, []string) {}
func (noOpWorkerExecManager) ExitCmd(string)                  {}
func (noOpWorkerExecManager) ExitAllCmd()                     {}
func (noOpWorkerExecManager) UpdateBinaryPath(string)         {}

func awaitSyncSignal(t *testing.T, signal <-chan struct{}) {
	t.Helper()
	select {
	case <-signal:
	case <-time.After(3 * time.Second):
		t.Fatal("synchronization timeout")
	}
}

func TestAgentSyncCoalescesTriggersAndCancelsRequests(t *testing.T) {
	first, second := make(chan struct{}), make(chan struct{})
	release := make(chan struct{})
	canceled := make(chan struct{})
	var calls atomic.Int32
	master := &syncTestMaster{list: func(ctx context.Context, req *pb.ListFRPClientVersionsRequest) (*pb.ListFRPClientVersionsResponse, error) {
		if req.GetBase().GetAgentId() != "agent" || req.GetBase().GetSecret() != "secret" {
			return nil, errors.New("wrong credential")
		}
		deadline, ok := ctx.Deadline()
		if !ok || time.Until(deadline) > defs.PullConfigDuration {
			return nil, errors.New("missing request deadline")
		}
		switch calls.Add(1) {
		case 1:
			close(first)
			select {
			case <-release:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
			return syncTestList(1, pb.AgentDesiredState_AGENT_DESIRED_STATE_STOPPED), nil
		case 2:
			close(second)
			<-ctx.Done()
			close(canceled)
			return nil, ctx.Err()
		default:
			return nil, errors.New("unexpected concurrent round")
		}
	}}
	instance := newSyncTestApp(master)
	controller := NewAgentController(instance)
	// 启动前的触发也必须保留。
	controller.RequestSync()
	root, cancel := context.WithCancel(context.Background())
	var workers conc.WaitGroup
	workers.Go(func() { controller.Run(root) })
	defer func() { cancel(); workers.Wait() }()
	awaitSyncSignal(t, first)
	for range 20 {
		controller.RequestSync()
	}
	require.EqualValues(t, 1, calls.Load())
	close(release)
	awaitSyncSignal(t, second)
	require.EqualValues(t, 2, calls.Load())
	cancel()
	awaitSyncSignal(t, canceled)
}

func TestAgentSyncInstancesProceedIndependentlyAndPauseAfterRound(t *testing.T) {
	entered, release, stopped := make(chan struct{}), make(chan struct{}), make(chan struct{})
	var round atomic.Int32
	var runningBeforePause atomic.Bool
	var instance app.Application
	master := &syncTestMaster{}
	master.list = func(ctx context.Context, req *pb.ListFRPClientVersionsRequest) (*pb.ListFRPClientVersionsResponse, error) {
		if round.Add(1) == 1 {
			return syncTestList(1, pb.AgentDesiredState_AGENT_DESIRED_STATE_RUNNING, &pb.FRPClientVersion{FrpClientId: "slow", Version: 1}, &pb.FRPClientVersion{FrpClientId: "fast", Version: 1}), nil
		}
		state, _ := instance.GetFRPClientManager().GetRuntimeInfo("slow")
		runningBeforePause.Store(state.Running)
		close(stopped)
		return syncTestList(2, pb.AgentDesiredState_AGENT_DESIRED_STATE_STOPPED, &pb.FRPClientVersion{FrpClientId: "slow", Version: 1}, &pb.FRPClientVersion{FrpClientId: "fast", Version: 1}), nil
	}
	master.pull = func(ctx context.Context, req *pb.PullFRPClientConfigRequest) (*pb.PullFRPClientConfigResponse, error) {
		if req.GetFrpClientId() == "slow" {
			close(entered)
			select {
			case <-release:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		target := runningFRPClient(req.GetFrpClientId(), 1, `{"serverAddr":"127.0.0.1","serverPort":1,"loginFailExit":false}`)
		target.AgentId = proto.String("agent")
		return &pb.PullFRPClientConfigResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS}, Client: target}, nil
	}
	instance = newSyncTestApp(master)
	controller, _ := startSyncTest(t, instance)
	controller.RequestSync()
	awaitSyncSignal(t, entered)
	require.Eventually(t, func() bool {
		state, ok := instance.GetFRPClientManager().GetRuntimeInfo("fast")
		return ok && state.AppliedVersion == 1
	}, time.Second, time.Millisecond)
	controller.RequestSync()
	require.EqualValues(t, 1, round.Load())
	close(release)
	awaitSyncSignal(t, stopped)
	require.Eventually(t, func() bool {
		state, ok := instance.GetFRPClientManager().GetRuntimeInfo("slow")
		return ok && state.AppliedVersion == 1 && !state.Running
	}, time.Second, time.Millisecond)
	require.True(t, runningBeforePause.Load(), "暂停轮读取前，在途配置已经实际启动")
	for _, id := range []string{"slow", "fast"} {
		state, _ := instance.GetFRPClientManager().GetRuntimeInfo(id)
		require.Eventually(t, func() bool { state, _ = instance.GetFRPClientManager().GetRuntimeInfo(id); return !state.Running }, time.Second, time.Millisecond)
		require.Equal(t, pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING, state.DesiredState)
		require.EqualValues(t, 1, state.AppliedVersion)
	}
}

func TestAgentSyncRejectsInvalidListsAndKeepsInstances(t *testing.T) {
	tests := []struct {
		name    string
		list    *pb.ListFRPClientVersionsResponse
		listErr error
	}{
		{name: "RPC failure", listErr: errors.New("offline")},
		{name: "unsuccessful response", list: &pb.ListFRPClientVersionsResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_INVALID}, Agent: &pb.AgentInfo{AgentId: "agent", Version: 1, DesiredState: pb.AgentDesiredState_AGENT_DESIRED_STATE_RUNNING}}},
		{name: "missing state", list: &pb.ListFRPClientVersionsResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS}}},
		{name: "zero version", list: syncTestList(0, pb.AgentDesiredState_AGENT_DESIRED_STATE_RUNNING)},
		{name: "invalid desired", list: syncTestList(1, pb.AgentDesiredState_AGENT_DESIRED_STATE_UNSPECIFIED)},
		{name: "nil list item", list: syncTestList(1, pb.AgentDesiredState_AGENT_DESIRED_STATE_RUNNING, nil)},
		{name: "empty list ID", list: syncTestList(1, pb.AgentDesiredState_AGENT_DESIRED_STATE_RUNNING, &pb.FRPClientVersion{Version: 1})},
		{name: "zero client version", list: syncTestList(1, pb.AgentDesiredState_AGENT_DESIRED_STATE_RUNNING, &pb.FRPClientVersion{FrpClientId: "new"})},
		{name: "duplicate list ID", list: syncTestList(1, pb.AgentDesiredState_AGENT_DESIRED_STATE_RUNNING, &pb.FRPClientVersion{FrpClientId: "new", Version: 1}, &pb.FRPClientVersion{FrpClientId: "new", Version: 1})},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var calls atomic.Int32
			master := &syncTestMaster{list: func(context.Context, *pb.ListFRPClientVersionsRequest) (*pb.ListFRPClientVersionsResponse, error) {
				calls.Add(1)
				return test.list, test.listErr
			}, pull: func(context.Context, *pb.PullFRPClientConfigRequest) (*pb.PullFRPClientConfigResponse, error) {
				return nil, errors.New("unexpected pull")
			}}
			instance := newSyncTestApp(master)
			require.NoError(t, ApplyFRPClient(context.Background(), instance.GetFRPClientManager(), &pb.FRPClientInfo{FrpClientId: "existing", Version: 1, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED}))
			controller, _ := startSyncTest(t, instance)
			impl := controller.(*agentControllerImpl)
			controller.RequestSync()
			require.Eventually(t, func() bool { return calls.Load() == 1 }, time.Second, time.Millisecond)
			// 第二轮开始证明第一轮已经收尾。
			controller.RequestSync()
			require.Eventually(t, func() bool { return calls.Load() == 2 }, time.Second, time.Millisecond)
			require.Equal(t, []string{"existing"}, instance.GetFRPClientManager().List())
			require.Nil(t, impl.agent)
		})
	}
}

func TestAgentSyncAcceptsEmptyCompleteList(t *testing.T) {
	var pulls atomic.Int32
	master := &syncTestMaster{
		list: func(context.Context, *pb.ListFRPClientVersionsRequest) (*pb.ListFRPClientVersionsResponse, error) {
			return syncTestList(1, pb.AgentDesiredState_AGENT_DESIRED_STATE_RUNNING), nil
		},
		pull: func(context.Context, *pb.PullFRPClientConfigRequest) (*pb.PullFRPClientConfigResponse, error) {
			pulls.Add(1)
			return nil, errors.New("unexpected pull")
		},
	}
	instance := newSyncTestApp(master)
	manager := instance.GetFRPClientManager()
	defer manager.DeleteAll()
	for _, id := range []string{"one", "two"} {
		require.NoError(t, ApplyFRPClient(context.Background(), manager, &pb.FRPClientInfo{FrpClientId: id, Version: 1, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED}))
	}
	controller := NewAgentController(instance).(*agentControllerImpl)
	require.NoError(t, controller.pullConfig(context.Background()))
	require.Empty(t, manager.List())
	require.Zero(t, pulls.Load())
}

func TestAgentSyncRequiresBothCompleteListsBeforeChangingInstances(t *testing.T) {
	serverListCalled := make(chan struct{})
	master := &syncTestMaster{
		list: func(context.Context, *pb.ListFRPClientVersionsRequest) (*pb.ListFRPClientVersionsResponse, error) {
			return syncTestList(1, pb.AgentDesiredState_AGENT_DESIRED_STATE_RUNNING), nil
		},
		listServer: func(context.Context, *pb.ListFRPServerVersionsRequest) (*pb.ListFRPServerVersionsResponse, error) {
			close(serverListCalled)
			return nil, errors.New("server list unavailable")
		},
		pull: func(context.Context, *pb.PullFRPClientConfigRequest) (*pb.PullFRPClientConfigResponse, error) {
			return nil, errors.New("unexpected client pull")
		},
		pullServer: func(context.Context, *pb.PullFRPServerConfigRequest) (*pb.PullFRPServerConfigResponse, error) {
			return nil, errors.New("unexpected server pull")
		},
	}
	instance := newSyncTestApp(master)
	clientManager := instance.GetFRPClientManager()
	serverManager := instance.GetFRPServerManager()
	defer clientManager.DeleteAll()
	defer serverManager.DeleteAll()
	require.NoError(t, ApplyFRPClient(context.Background(), clientManager, &pb.FRPClientInfo{FrpClientId: "client", Version: 1, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED}))
	require.NoError(t, ApplyFRPServer(context.Background(), serverManager, &pb.FRPServerInfo{FrpServerId: "server", Version: 1, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED}, nil))

	controller := NewAgentController(instance).(*agentControllerImpl)
	require.Error(t, controller.pullConfig(context.Background()))
	awaitSyncSignal(t, serverListCalled)
	require.Equal(t, []string{"client"}, clientManager.List())
	require.Equal(t, []string{"server"}, serverManager.List())
	require.Nil(t, controller.agent)
}

func TestAgentSyncRejectsInvalidServerListBeforeChangingInstances(t *testing.T) {
	for _, servers := range [][]*pb.FRPServerVersion{
		{nil},
		{{Version: 1}},
		{{FrpServerId: "server"}},
		{{FrpServerId: "server", Version: 1}, {FrpServerId: "server", Version: 1}},
	} {
		t.Run(fmt.Sprintf("%v", servers), func(t *testing.T) {
			master := &syncTestMaster{
				list: func(context.Context, *pb.ListFRPClientVersionsRequest) (*pb.ListFRPClientVersionsResponse, error) {
					return syncTestList(1, pb.AgentDesiredState_AGENT_DESIRED_STATE_RUNNING), nil
				},
				listServer: func(context.Context, *pb.ListFRPServerVersionsRequest) (*pb.ListFRPServerVersionsResponse, error) {
					return &pb.ListFRPServerVersionsResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS}, Servers: servers}, nil
				},
			}
			instance := newSyncTestApp(master)
			serverManager := instance.GetFRPServerManager()
			defer serverManager.DeleteAll()
			require.NoError(t, ApplyFRPServer(context.Background(), serverManager, &pb.FRPServerInfo{FrpServerId: "existing", Version: 1, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED}, nil))

			controller := NewAgentController(instance).(*agentControllerImpl)
			require.Error(t, controller.pullConfig(context.Background()))
			require.Equal(t, []string{"existing"}, serverManager.List())
			require.Nil(t, controller.agent)
		})
	}
}

func TestAgentSyncReconcilesCompleteServerList(t *testing.T) {
	master := &syncTestMaster{
		list: func(context.Context, *pb.ListFRPClientVersionsRequest) (*pb.ListFRPClientVersionsResponse, error) {
			return syncTestList(1, pb.AgentDesiredState_AGENT_DESIRED_STATE_RUNNING), nil
		},
		listServer: func(context.Context, *pb.ListFRPServerVersionsRequest) (*pb.ListFRPServerVersionsResponse, error) {
			return &pb.ListFRPServerVersionsResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS}, Servers: []*pb.FRPServerVersion{{FrpServerId: "keep", Version: 2}}}, nil
		},
		pullServer: func(_ context.Context, req *pb.PullFRPServerConfigRequest) (*pb.PullFRPServerConfigResponse, error) {
			return &pb.PullFRPServerConfigResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS}, Server: &pb.FRPServerInfo{FrpServerId: req.GetFrpServerId(), AgentId: proto.String("agent"), Version: 2, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED}}, nil
		},
	}
	instance := newSyncTestApp(master)
	manager := instance.GetFRPServerManager()
	defer manager.DeleteAll()
	for _, id := range []string{"keep", "delete"} {
		require.NoError(t, ApplyFRPServer(context.Background(), manager, &pb.FRPServerInfo{FrpServerId: id, Version: 1, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED}, nil))
	}

	controller := NewAgentController(instance).(*agentControllerImpl)
	require.NoError(t, controller.pullConfig(context.Background()))
	require.Equal(t, []string{"keep"}, manager.List())
	state, found := manager.GetRuntimeInfo("keep")
	require.True(t, found)
	require.EqualValues(t, 2, state.AppliedVersion)
}

func TestAgentSyncStopsBothManagersAndReconcilesBeforePause(t *testing.T) {
	port := freeFRPServerPort(t)
	master := &syncTestMaster{
		list: func(context.Context, *pb.ListFRPClientVersionsRequest) (*pb.ListFRPClientVersionsResponse, error) {
			return syncTestList(1, pb.AgentDesiredState_AGENT_DESIRED_STATE_STOPPED), nil
		},
		listServer: func(context.Context, *pb.ListFRPServerVersionsRequest) (*pb.ListFRPServerVersionsResponse, error) {
			return &pb.ListFRPServerVersionsResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS}, Servers: []*pb.FRPServerVersion{{FrpServerId: "keep", Version: 1}}}, nil
		},
	}
	instance := newSyncTestApp(master)
	manager := instance.GetFRPServerManager()
	defer manager.DeleteAll()
	require.NoError(t, ApplyFRPServer(context.Background(), manager, runningFRPServer("keep", 1, port), nil))
	require.NoError(t, ApplyFRPServer(context.Background(), manager, &pb.FRPServerInfo{FrpServerId: "delete", Version: 1, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED}, nil))

	controller := NewAgentController(instance).(*agentControllerImpl)
	require.NoError(t, controller.pullConfig(context.Background()))
	require.Equal(t, []string{"keep"}, manager.List())
	state, found := manager.GetRuntimeInfo("keep")
	require.True(t, found)
	require.False(t, state.Running)
	require.EqualValues(t, 1, state.AppliedVersion)
}

func TestAgentSyncFRPServerFailureDoesNotBlockOtherInstance(t *testing.T) {
	master := &syncTestMaster{
		list: func(context.Context, *pb.ListFRPClientVersionsRequest) (*pb.ListFRPClientVersionsResponse, error) {
			return syncTestList(1, pb.AgentDesiredState_AGENT_DESIRED_STATE_RUNNING), nil
		},
		listServer: func(context.Context, *pb.ListFRPServerVersionsRequest) (*pb.ListFRPServerVersionsResponse, error) {
			return &pb.ListFRPServerVersionsResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS}, Servers: []*pb.FRPServerVersion{
				{FrpServerId: "failed", Version: 1},
				{FrpServerId: "healthy", Version: 1},
			}}, nil
		},
		pullServer: func(_ context.Context, req *pb.PullFRPServerConfigRequest) (*pb.PullFRPServerConfigResponse, error) {
			if req.GetFrpServerId() == "failed" {
				return nil, errors.New("temporary failure")
			}
			return &pb.PullFRPServerConfigResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS}, Server: &pb.FRPServerInfo{
				FrpServerId: req.GetFrpServerId(), AgentId: proto.String("agent"), Version: 1, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED,
			}}, nil
		},
	}
	instance := newSyncTestApp(master)
	manager := instance.GetFRPServerManager()
	defer manager.DeleteAll()

	controller := NewAgentController(instance).(*agentControllerImpl)
	require.Error(t, controller.pullConfig(context.Background()))
	state, found := manager.GetRuntimeInfo("healthy")
	require.True(t, found)
	require.EqualValues(t, 1, state.AppliedVersion)
	_, found = manager.GetRuntimeInfo("failed")
	require.False(t, found)
}

func TestAgentSyncReconcilesCompleteClientList(t *testing.T) {
	list := syncTestList(1, pb.AgentDesiredState_AGENT_DESIRED_STATE_RUNNING, &pb.FRPClientVersion{FrpClientId: "keep", Version: 2})
	master := &syncTestMaster{
		list: func(context.Context, *pb.ListFRPClientVersionsRequest) (*pb.ListFRPClientVersionsResponse, error) {
			return list, nil
		},
		pull: func(context.Context, *pb.PullFRPClientConfigRequest) (*pb.PullFRPClientConfigResponse, error) {
			return &pb.PullFRPClientConfigResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS}, Client: &pb.FRPClientInfo{FrpClientId: "keep", AgentId: proto.String("agent"), Version: 2, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED}}, nil
		},
	}
	instance := newSyncTestApp(master)
	manager := instance.GetFRPClientManager()
	defer manager.DeleteAll()
	for _, id := range []string{"keep", "delete"} {
		require.NoError(t, ApplyFRPClient(context.Background(), manager, &pb.FRPClientInfo{FrpClientId: id, Version: 1, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED}))
	}
	controller := NewAgentController(instance).(*agentControllerImpl)
	require.NoError(t, controller.pullConfig(context.Background()))
	require.Equal(t, []string{"keep"}, manager.List())
	state, found := manager.GetRuntimeInfo("keep")
	require.True(t, found)
	require.EqualValues(t, 2, state.AppliedVersion)
}

func TestAgentSyncReconcilesBeforePause(t *testing.T) {
	var pulls atomic.Int32
	master := &syncTestMaster{
		list: func(context.Context, *pb.ListFRPClientVersionsRequest) (*pb.ListFRPClientVersionsResponse, error) {
			return syncTestList(1, pb.AgentDesiredState_AGENT_DESIRED_STATE_STOPPED, &pb.FRPClientVersion{FrpClientId: "keep", Version: 1}), nil
		},
		pull: func(context.Context, *pb.PullFRPClientConfigRequest) (*pb.PullFRPClientConfigResponse, error) {
			pulls.Add(1)
			return nil, errors.New("unexpected pull")
		},
	}
	instance := newSyncTestApp(master)
	manager := instance.GetFRPClientManager()
	defer manager.DeleteAll()
	for _, id := range []string{"keep", "delete"} {
		require.NoError(t, ApplyFRPClient(context.Background(), manager, &pb.FRPClientInfo{FrpClientId: id, Version: 1, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED}))
	}
	controller := NewAgentController(instance).(*agentControllerImpl)
	require.NoError(t, controller.pullConfig(context.Background()))
	require.Equal(t, []string{"keep"}, manager.List())
	require.Zero(t, pulls.Load())
}

func TestAgentSyncKeepsReconciliationWhenTargetPullFails(t *testing.T) {
	master := &syncTestMaster{
		list: func(context.Context, *pb.ListFRPClientVersionsRequest) (*pb.ListFRPClientVersionsResponse, error) {
			return syncTestList(1, pb.AgentDesiredState_AGENT_DESIRED_STATE_RUNNING, &pb.FRPClientVersion{FrpClientId: "target", Version: 1}), nil
		},
		pull: func(context.Context, *pb.PullFRPClientConfigRequest) (*pb.PullFRPClientConfigResponse, error) {
			return nil, errors.New("temporary failure")
		},
	}
	instance := newSyncTestApp(master)
	manager := instance.GetFRPClientManager()
	defer manager.DeleteAll()
	require.NoError(t, ApplyFRPClient(context.Background(), manager, &pb.FRPClientInfo{FrpClientId: "local-only", Version: 1, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED}))
	controller := NewAgentController(instance).(*agentControllerImpl)
	require.Error(t, controller.pullConfig(context.Background()))
	require.Empty(t, manager.List())
}

func TestAgentSyncPauseResumeVersionsAndRetry(t *testing.T) {
	root, cancel := context.WithCancel(context.Background())
	defer cancel()
	targets := map[string]*pb.FRPClientInfo{
		"running": runningFRPClient("running", 1, `{"serverAddr":"127.0.0.1","serverPort":1,"loginFailExit":false}`),
		"stopped": {FrpClientId: "stopped", Version: 1, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED},
	}
	for _, target := range targets {
		target.AgentId = proto.String("agent")
	}
	list := syncTestList(1, pb.AgentDesiredState_AGENT_DESIRED_STATE_RUNNING, &pb.FRPClientVersion{FrpClientId: "running", Version: 1}, &pb.FRPClientVersion{FrpClientId: "stopped", Version: 1})
	var pulls atomic.Int32
	var pullErr error
	master := &syncTestMaster{list: func(context.Context, *pb.ListFRPClientVersionsRequest) (*pb.ListFRPClientVersionsResponse, error) {
		return proto.Clone(list).(*pb.ListFRPClientVersionsResponse), nil
	}, pull: func(ctx context.Context, req *pb.PullFRPClientConfigRequest) (*pb.PullFRPClientConfigResponse, error) {
		pulls.Add(1)
		if pullErr != nil {
			return nil, pullErr
		}
		return &pb.PullFRPClientConfigResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS}, Client: proto.Clone(targets[req.GetFrpClientId()]).(*pb.FRPClientInfo)}, nil
	}}
	instance := newSyncTestApp(master)
	ctrl := instance.GetFRPClientManager()
	defer ctrl.DeleteAll()
	controller := NewAgentController(instance).(*agentControllerImpl)
	require.NoError(t, controller.pullConfig(root))
	require.EqualValues(t, 2, pulls.Load())
	original := ctrl.Get("running")
	require.NotNil(t, original)
	require.NoError(t, controller.pullConfig(root))
	require.EqualValues(t, 2, pulls.Load(), "健康的同版本实例不重复拉取")
	list.Agent.DesiredState = pb.AgentDesiredState_AGENT_DESIRED_STATE_STOPPED
	require.Error(t, controller.pullConfig(root), "同版本不允许改变整体期望")
	stateBeforePause, _ := ctrl.GetRuntimeInfo("running")
	require.True(t, stateBeforePause.Running)
	list.Agent.Version = 2
	list.Agent.DesiredState = pb.AgentDesiredState_AGENT_DESIRED_STATE_STOPPED
	require.NoError(t, controller.pullConfig(root))
	state, _ := ctrl.GetRuntimeInfo("running")
	require.False(t, state.Running)
	require.EqualValues(t, 1, state.AppliedVersion)
	require.Equal(t, pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING, state.DesiredState)
	require.NoError(t, root.Err())
	targets["running"].Version = 2
	list.Clients[0].Version = 2
	require.NoError(t, controller.pullConfig(root))
	require.EqualValues(t, 2, pulls.Load(), "暂停时新配置不启动")
	list.Agent.Version = 1
	list.Agent.DesiredState = pb.AgentDesiredState_AGENT_DESIRED_STATE_RUNNING
	require.NoError(t, controller.pullConfig(root))
	require.EqualValues(t, 2, pulls.Load(), "旧 Agent 版本不解除暂停")
	list.Agent.Version = 3
	require.NoError(t, controller.pullConfig(root))
	require.NotSame(t, original, ctrl.Get("running"))
	state, _ = ctrl.GetRuntimeInfo("stopped")
	require.False(t, state.Running)
	ctrl.Stop("running")
	previous := ctrl.Get("running")
	require.NoError(t, controller.pullConfig(root))
	require.NotSame(t, previous, ctrl.Get("running"), "版本相同但已退出也要恢复")
	list.Clients[0].Version = 3
	targets["running"].Version = 3
	pullErr = errors.New("temporary failure")
	require.Error(t, controller.pullConfig(root))
	state, _ = ctrl.GetRuntimeInfo("running")
	require.EqualValues(t, 2, state.AppliedVersion)
	pullErr = nil
	require.NoError(t, controller.pullConfig(root))
	state, _ = ctrl.GetRuntimeInfo("running")
	require.EqualValues(t, 3, state.AppliedVersion)
	cancel()
	require.Eventually(t, func() bool { state, _ := ctrl.GetRuntimeInfo("running"); return !state.Running }, time.Second, time.Millisecond)
}

func TestAgentSyncPartialFailureAndSameVersionApplyRetry(t *testing.T) {
	root, cancel := context.WithCancel(context.Background())
	defer cancel()
	list := syncTestList(1, pb.AgentDesiredState_AGENT_DESIRED_STATE_RUNNING,
		&pb.FRPClientVersion{FrpClientId: "failed", Version: 1},
		&pb.FRPClientVersion{FrpClientId: "healthy", Version: 1})
	var failedPulls atomic.Int32
	master := &syncTestMaster{
		list: func(context.Context, *pb.ListFRPClientVersionsRequest) (*pb.ListFRPClientVersionsResponse, error) {
			return list, nil
		},
		pull: func(_ context.Context, req *pb.PullFRPClientConfigRequest) (*pb.PullFRPClientConfigResponse, error) {
			target := &pb.FRPClientInfo{FrpClientId: req.GetFrpClientId(), AgentId: proto.String("agent"), Version: 1, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED}
			if req.GetFrpClientId() == "failed" {
				switch failedPulls.Add(1) {
				case 1:
					return nil, errors.New("temporary pull failure")
				default:
					// 空配置使 Apply 失败，下一轮保持目标不变以验证重试。
					target.DesiredState = pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING
				}
			}
			return &pb.PullFRPClientConfigResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS}, Client: target}, nil
		},
	}
	instance := newSyncTestApp(master)
	ctrl := instance.GetFRPClientManager()
	defer ctrl.DeleteAll()
	controller := NewAgentController(instance).(*agentControllerImpl)
	require.Error(t, controller.pullConfig(root))
	state, found := ctrl.GetRuntimeInfo("healthy")
	require.True(t, found)
	require.EqualValues(t, 1, state.AppliedVersion, "一个实例读取失败不阻止另一实例应用")
	require.Error(t, controller.pullConfig(root))
	state, found = ctrl.GetRuntimeInfo("failed")
	require.True(t, found)
	require.NotEmpty(t, state.ApplyError)
	require.EqualValues(t, 1, state.AttemptedVersion)
	require.Error(t, controller.pullConfig(root))
	state, _ = ctrl.GetRuntimeInfo("failed")
	require.NotEmpty(t, state.ApplyError)
	require.Zero(t, state.AppliedVersion)
	require.EqualValues(t, 3, failedPulls.Load())
}

type reportTestMaster struct {
	*syncTestMaster
	report       func(context.Context, *pb.ReportFRPClientRuntimeRequest) (*pb.ReportFRPClientRuntimeResponse, error)
	reportServer func(context.Context, *pb.ReportFRPServerRuntimeRequest) (*pb.ReportFRPServerRuntimeResponse, error)
	reportWorker func(context.Context, *pb.ReportWorkerRuntimeRequest) (*pb.ReportWorkerRuntimeResponse, error)
}

func (m *reportTestMaster) Call() pb.MasterClient { return m }
func (m *reportTestMaster) ReportFRPClientRuntime(ctx context.Context, req *pb.ReportFRPClientRuntimeRequest, _ ...grpc.CallOption) (*pb.ReportFRPClientRuntimeResponse, error) {
	return m.report(ctx, req)
}

func (m *reportTestMaster) ReportFRPServerRuntime(ctx context.Context, req *pb.ReportFRPServerRuntimeRequest, _ ...grpc.CallOption) (*pb.ReportFRPServerRuntimeResponse, error) {
	return m.reportServer(ctx, req)
}

func (m *reportTestMaster) ReportWorkerRuntime(ctx context.Context, req *pb.ReportWorkerRuntimeRequest, _ ...grpc.CallOption) (*pb.ReportWorkerRuntimeResponse, error) {
	return m.reportWorker(ctx, req)
}

type reportTestSession struct {
	app.AgentRPCHandler
	id atomic.Value
}

func (s *reportTestSession) GetSessionID() string { value, _ := s.id.Load().(string); return value }

func TestAgentReportsCurrentSnapshotsAndSkipsBusyInstances(t *testing.T) {
	master := &reportTestMaster{syncTestMaster: &syncTestMaster{}}
	instance := newSyncTestApp(master.syncTestMaster)
	instance.SetMasterCli(master)
	session := &reportTestSession{}
	instance.SetAgentRPCHandler(session)
	manager := instance.GetFRPClientManager()
	require.NoError(t, ApplyFRPClient(context.Background(), manager, &pb.FRPClientInfo{FrpClientId: "one", Version: 1, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED}))
	controller := NewAgentController(instance).(*agentControllerImpl)
	calls := make(chan *pb.ReportFRPClientRuntimeRequest, 8)
	master.report = func(ctx context.Context, req *pb.ReportFRPClientRuntimeRequest) (*pb.ReportFRPClientRuntimeResponse, error) {
		deadline, ok := ctx.Deadline()
		if !ok || time.Until(deadline) > 5*time.Second {
			return nil, errors.New("missing report deadline")
		}
		calls <- proto.Clone(req).(*pb.ReportFRPClientRuntimeRequest)
		return &pb.ReportFRPClientRuntimeResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS}}, nil
	}
	require.NoError(t, controller.reportRuntime(context.Background()))
	require.Empty(t, calls, "未注册时不能发送报告")
	session.id.Store("first")
	require.NoError(t, controller.reportRuntime(context.Background()))
	first := <-calls
	require.Equal(t, "agent", first.GetBase().GetAgentId())
	require.Equal(t, "secret", first.GetBase().GetSecret())
	require.Equal(t, "first", first.SessionId)
	require.EqualValues(t, 1, first.Runtime.AppliedVersion)
	require.False(t, first.Runtime.Running)
	require.Positive(t, first.Sequence)
	entered, release := make(chan struct{}), make(chan struct{})
	var workers conc.WaitGroup
	workers.Go(func() {
		_ = manager.WithClientLock("busy", func(app.FRPClientInstance) error { close(entered); <-release; return nil })
	})
	<-entered
	defer func() { close(release); workers.Wait() }()
	for range 2 {
		require.NoError(t, controller.reportRuntime(context.Background()))
		current := <-calls
		require.Equal(t, "one", current.Runtime.FrpClientId)
		require.Greater(t, current.Sequence, first.Sequence)
	}
	session.id.Store("second")
	require.NoError(t, controller.reportRuntime(context.Background()))
	require.Equal(t, "second", (<-calls).SessionId)
}

func TestAgentReportFailureIsolationCancellationAndPendingTrigger(t *testing.T) {
	master := &reportTestMaster{syncTestMaster: &syncTestMaster{}}
	instance := newSyncTestApp(master.syncTestMaster)
	instance.SetMasterCli(master)
	session := &reportTestSession{}
	session.id.Store("s")
	instance.SetAgentRPCHandler(session)
	for _, id := range []string{"slow", "fast"} {
		require.NoError(t, ApplyFRPClient(context.Background(), instance.GetFRPClientManager(), &pb.FRPClientInfo{FrpClientId: id, Version: 1, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED}))
	}
	slow, fast, canceled := make(chan struct{}), make(chan struct{}), make(chan struct{})
	master.report = func(ctx context.Context, req *pb.ReportFRPClientRuntimeRequest) (*pb.ReportFRPClientRuntimeResponse, error) {
		if req.Runtime.FrpClientId == "slow" {
			close(slow)
			<-ctx.Done()
			close(canceled)
			return nil, ctx.Err()
		}
		close(fast)
		return nil, errors.New("temporary report failure")
	}
	controller, cancel := startSyncTest(t, instance)
	controller.RequestReport()
	awaitSyncSignal(t, slow)
	awaitSyncSignal(t, fast)
	for range 10 {
		controller.RequestReport()
	}
	cancel()
	awaitSyncSignal(t, canceled)
}

func TestAgentReportTriggersAfterApplyFailureAndPause(t *testing.T) {
	for _, invalid := range []bool{false, true} {
		t.Run(map[bool]string{false: "applied", true: "failed"}[invalid], func(t *testing.T) {
			master := &syncTestMaster{}
			instance := newSyncTestApp(master)
			controller := NewAgentController(instance).(*agentControllerImpl)
			target := &pb.FRPClientInfo{FrpClientId: "one", AgentId: proto.String("agent"), Version: 1, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED}
			if invalid {
				target.DesiredState = pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING
				target.RawConfig = []byte("invalid")
			}
			master.pull = func(context.Context, *pb.PullFRPClientConfigRequest) (*pb.PullFRPClientConfigResponse, error) {
				return &pb.PullFRPClientConfigResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS}, Client: target}, nil
			}
			err := controller.pullFRPClient(context.Background(), &pb.AgentBase{AgentId: "agent"}, &pb.FRPClientVersion{FrpClientId: "one", Version: 1})
			if invalid {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
			awaitSyncSignal(t, controller.pendingReports)
			runtime, ok := instance.GetFRPClientManager().TryGetRuntime("one")
			require.True(t, ok)
			require.EqualValues(t, 1, runtime.AttemptedVersion)
			require.Equal(t, invalid, runtime.ApplyError != "")
			master.list = func(context.Context, *pb.ListFRPClientVersionsRequest) (*pb.ListFRPClientVersionsResponse, error) {
				return syncTestList(1, pb.AgentDesiredState_AGENT_DESIRED_STATE_STOPPED), nil
			}
			require.NoError(t, controller.pullConfig(context.Background()))
			awaitSyncSignal(t, controller.pendingReports)
		})
	}
}

func TestAgentReportRetrySamplesLatestStateInOriginalSession(t *testing.T) {
	master := &reportTestMaster{syncTestMaster: &syncTestMaster{}}
	instance := newSyncTestApp(master.syncTestMaster)
	instance.SetMasterCli(master)
	session := &reportTestSession{}
	session.id.Store("old")
	instance.SetAgentRPCHandler(session)
	manager := instance.GetFRPClientManager()
	require.NoError(t, ApplyFRPClient(context.Background(), manager, &pb.FRPClientInfo{FrpClientId: "one", Version: 1, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED}))
	controller := NewAgentController(instance).(*agentControllerImpl)
	var first *pb.ReportFRPClientRuntimeRequest
	master.report = func(_ context.Context, req *pb.ReportFRPClientRuntimeRequest) (*pb.ReportFRPClientRuntimeResponse, error) {
		first = req
		session.id.Store("new")
		return nil, errors.New("connection lost")
	}
	require.Error(t, controller.reportRuntime(context.Background()))
	require.Equal(t, "old", first.SessionId)
	require.NoError(t, ApplyFRPClient(context.Background(), manager, &pb.FRPClientInfo{FrpClientId: "one", Version: 2, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED}))
	master.report = func(_ context.Context, req *pb.ReportFRPClientRuntimeRequest) (*pb.ReportFRPClientRuntimeResponse, error) {
		if req.SessionId != "new" || req.Runtime.AppliedVersion != 2 || req.Sequence <= first.Sequence {
			return nil, errors.New("retried historical observation")
		}
		return &pb.ReportFRPClientRuntimeResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS}}, nil
	}
	require.NoError(t, controller.reportRuntime(context.Background()))
}

func TestAgentReportsFRPServerRuntime(t *testing.T) {
	master := &reportTestMaster{syncTestMaster: &syncTestMaster{}}
	instance := newSyncTestApp(master.syncTestMaster)
	instance.SetMasterCli(master)
	session := &reportTestSession{}
	session.id.Store("session")
	instance.SetAgentRPCHandler(session)
	require.NoError(t, ApplyFRPServer(context.Background(), instance.GetFRPServerManager(), &pb.FRPServerInfo{FrpServerId: "one", Version: 2, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED}, nil))
	calls := make(chan *pb.ReportFRPServerRuntimeRequest, 1)
	master.reportServer = func(ctx context.Context, req *pb.ReportFRPServerRuntimeRequest) (*pb.ReportFRPServerRuntimeResponse, error) {
		deadline, ok := ctx.Deadline()
		if !ok || time.Until(deadline) > 5*time.Second {
			return nil, errors.New("missing report deadline")
		}
		calls <- proto.Clone(req).(*pb.ReportFRPServerRuntimeRequest)
		return &pb.ReportFRPServerRuntimeResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS}}, nil
	}

	controller := NewAgentController(instance).(*agentControllerImpl)
	require.NoError(t, controller.reportRuntime(context.Background()))
	var report *pb.ReportFRPServerRuntimeRequest
	select {
	case report = <-calls:
	case <-time.After(time.Second):
		t.Fatal("frp server runtime was not reported")
	}
	require.Equal(t, "agent", report.GetBase().GetAgentId())
	require.Equal(t, "secret", report.GetBase().GetSecret())
	require.Equal(t, "session", report.GetSessionId())
	require.Equal(t, "one", report.GetRuntime().GetFrpServerId())
	require.EqualValues(t, 2, report.GetRuntime().GetAppliedVersion())
	require.False(t, report.GetRuntime().GetRunning())
	require.Positive(t, report.GetSequence())
}

func TestAgentReportsWorkerRuntime(t *testing.T) {
	master := &reportTestMaster{syncTestMaster: &syncTestMaster{}}
	instance := newSyncTestApp(master.syncTestMaster)
	instance.SetMasterCli(master)
	session := &reportTestSession{}
	session.id.Store("session")
	instance.SetAgentRPCHandler(session)
	cfg := instance.GetConfig()
	cfg.Agent.Worker.WorkerdWorkDir = t.TempDir()
	instance.SetConfig(cfg)
	instance.SetWorkerExecManager(noOpWorkerExecManager{})
	worker := &pb.Worker{WorkerId: proto.String("worker"), Version: 2, Code: proto.String("code")}
	workerd.FillWorkerValue(worker, 1)
	require.NoError(t, instance.GetWorkersManager().ApplyWorker(app.NewContext(t.Context(), instance), worker))
	calls := make(chan *pb.ReportWorkerRuntimeRequest, 1)
	master.reportWorker = func(ctx context.Context, req *pb.ReportWorkerRuntimeRequest) (*pb.ReportWorkerRuntimeResponse, error) {
		deadline, ok := ctx.Deadline()
		if !ok || time.Until(deadline) > 5*time.Second {
			return nil, errors.New("missing report deadline")
		}
		calls <- proto.Clone(req).(*pb.ReportWorkerRuntimeRequest)
		return &pb.ReportWorkerRuntimeResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS}}, nil
	}

	controller := NewAgentController(instance).(*agentControllerImpl)
	require.NoError(t, controller.reportRuntime(context.Background()))
	select {
	case report := <-calls:
		require.Equal(t, "agent", report.GetBase().GetAgentId())
		require.Equal(t, "secret", report.GetBase().GetSecret())
		require.Equal(t, "session", report.GetSessionId())
		require.Equal(t, "worker", report.GetRuntime().GetWorkerId())
		require.EqualValues(t, 2, report.GetRuntime().GetAppliedVersion())
		require.Positive(t, report.GetSequence())
	case <-time.After(time.Second):
		t.Fatal("worker runtime was not reported")
	}
}

func TestAgentRuntimeReportFailureDoesNotBlockOtherResourceType(t *testing.T) {
	master := &reportTestMaster{syncTestMaster: &syncTestMaster{}}
	instance := newSyncTestApp(master.syncTestMaster)
	instance.SetMasterCli(master)
	session := &reportTestSession{}
	session.id.Store("session")
	instance.SetAgentRPCHandler(session)
	require.NoError(t, ApplyFRPClient(context.Background(), instance.GetFRPClientManager(), &pb.FRPClientInfo{FrpClientId: "client", Version: 1, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED}))
	require.NoError(t, ApplyFRPServer(context.Background(), instance.GetFRPServerManager(), &pb.FRPServerInfo{FrpServerId: "server", Version: 1, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED}, nil))
	serverReported := make(chan struct{})
	master.report = func(context.Context, *pb.ReportFRPClientRuntimeRequest) (*pb.ReportFRPClientRuntimeResponse, error) {
		return nil, errors.New("client report failed")
	}
	master.reportServer = func(context.Context, *pb.ReportFRPServerRuntimeRequest) (*pb.ReportFRPServerRuntimeResponse, error) {
		close(serverReported)
		return &pb.ReportFRPServerRuntimeResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS}}, nil
	}

	controller := NewAgentController(instance).(*agentControllerImpl)
	require.Error(t, controller.reportRuntime(context.Background()))
	awaitSyncSignal(t, serverReported)
}

func TestAgentReportTriggersAfterFRPServerApply(t *testing.T) {
	master := &syncTestMaster{
		pullServer: func(context.Context, *pb.PullFRPServerConfigRequest) (*pb.PullFRPServerConfigResponse, error) {
			return &pb.PullFRPServerConfigResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS}, Server: &pb.FRPServerInfo{FrpServerId: "one", AgentId: proto.String("agent"), Version: 1, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED}}, nil
		},
	}
	instance := newSyncTestApp(master)
	controller := NewAgentController(instance).(*agentControllerImpl)
	require.NoError(t, controller.pullFRPServer(context.Background(), &pb.AgentBase{AgentId: "agent"}, &pb.FRPServerVersion{FrpServerId: "one", Version: 1}))
	awaitSyncSignal(t, controller.pendingReports)
	runtime, ok := instance.GetFRPServerManager().TryGetRuntime("one")
	require.True(t, ok)
	require.EqualValues(t, 1, runtime.AppliedVersion)
}

func (m *syncTestMaster) ListAgentWireGuards(context.Context, *pb.ListAgentWireGuardsRequest, ...grpc.CallOption) (*pb.ListAgentWireGuardsResponse, error) {
	return &pb.ListAgentWireGuardsResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS}}, nil
}
