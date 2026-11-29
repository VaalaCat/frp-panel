package shared

import (
	"context"
	"embed"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	bizagent "github.com/VaalaCat/frp-panel/biz/agent"
	bizcommon "github.com/VaalaCat/frp-panel/biz/common"
	"github.com/VaalaCat/frp-panel/biz/master/shell"
	"github.com/VaalaCat/frp-panel/biz/master/tunnel"
	"github.com/VaalaCat/frp-panel/conf"
	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/rpc"
	"github.com/VaalaCat/frp-panel/services/watcher"
	"github.com/VaalaCat/frp-panel/services/wg"
	"github.com/VaalaCat/frp-panel/services/workerd"
	"github.com/ilyakaznacheev/cleanenv"
	"github.com/sirupsen/logrus"
	"github.com/sourcegraph/conc"
	"github.com/stretchr/testify/require"
	"go.uber.org/fx"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/proto"
)

func TestAgentCredentialsValidateCertificateAndHTTPErrors(t *testing.T) {
	certificate := httptest.NewTLSServer(nil)
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certificate.Certificate().Raw})
	certificate.Close()
	for _, test := range []struct {
		name     string
		cert     []byte
		status   int
		canceled bool
		success  bool
	}{
		{"valid", certPEM, http.StatusOK, false, true},
		{"invalid PEM", []byte("invalid"), http.StatusOK, false, false},
		{"empty", nil, http.StatusOK, false, false},
		{"rejected", certPEM, http.StatusUnauthorized, false, false},
		{"canceled", certPEM, http.StatusOK, true, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/api/v2/agent/cert" || r.Method != http.MethodPost {
					t.Error("unexpected certificate request")
				}
				data, _ := proto.Marshal(&pb.GetAgentCertResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS}, Cert: test.cert})
				w.WriteHeader(test.status)
				_, _ = w.Write(data)
			}))
			defer server.Close()
			cfg := conf.Config{}
			cfg.Agent.ID, cfg.Agent.Secret = "a1", "secret"
			cfg.Agent.APIURL, cfg.Agent.RPCURL, cfg.Agent.TLSRPC = server.URL, "grpc://localhost:9001", true
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			if test.canceled {
				cancel()
			}
			credentials, err := agentCredentials(ctx, cfg)
			if test.success {
				require.NoError(t, err)
				require.NotNil(t, credentials)
			} else {
				require.Error(t, err)
				require.Nil(t, credentials)
			}
		})
	}
}

type agentLifecycleServer struct {
	pb.UnimplementedMasterServer
	registered   chan struct{}
	disconnected chan struct{}
}

func (s *agentLifecycleServer) Connect(stream pb.Master_ConnectServer) error {
	registration, err := stream.Recv()
	if err != nil {
		return err
	}
	data, _ := proto.Marshal(&pb.AgentRegistered{ProtocolVersion: 1})
	if err := stream.Send(&pb.MasterMessage{AgentId: registration.GetAgentId(), SessionId: "lifecycle", RequestId: registration.GetRequestId(), Kind: pb.MessageKind_MESSAGE_KIND_RESPONSE, Event: pb.Event_EVENT_REGISTER_AGENT, Data: data}); err != nil {
		return err
	}
	close(s.registered)
	<-stream.Context().Done()
	close(s.disconnected)
	return stream.Context().Err()
}

func (s *agentLifecycleServer) ListFRPServerVersions(context.Context, *pb.ListFRPServerVersionsRequest) (*pb.ListFRPServerVersionsResponse, error) {
	return &pb.ListFRPServerVersionsResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS}}, nil
}

func (s *agentLifecycleServer) ListWorkerVersions(context.Context, *pb.ListWorkerVersionsRequest) (*pb.ListWorkerVersionsResponse, error) {
	return &pb.ListWorkerVersionsResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS}}, nil
}

func TestAgentFxLifecycleConnectsAndStops(t *testing.T) {
	t.Setenv("HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("XDG_STATE_HOME", "")
	t.Setenv("TMPDIR", t.TempDir())
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	server := grpc.NewServer()
	device := &agentLifecycleServer{registered: make(chan struct{}), disconnected: make(chan struct{})}
	pb.RegisterMasterServer(server, device)
	var workers conc.WaitGroup
	workers.Go(func() { _ = server.Serve(listener) })
	defer func() { server.Stop(); workers.Wait() }()
	cfg := conf.Config{}
	cfg.Agent.ID, cfg.Agent.Secret = "a1", "secret"
	cfg.Agent.Worker.WorkerdWorkDir = t.TempDir()
	cfg.Agent.RPCURL = "grpc://" + listener.Addr().String()
	var instance app.Application
	container := newAgentApp(cfg, fx.Populate(&instance))
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	require.NoError(t, container.Start(ctx))
	defer container.Stop(context.Background())
	select {
	case <-device.registered:
	case <-ctx.Done():
		t.Fatal("agent registration timeout")
	}
	require.NotNil(t, instance.GetAgentController())
	require.NotNil(t, instance.GetFRPClientManager())
	require.NotNil(t, instance.GetFRPServerManager())
	require.NotNil(t, instance.GetWorkersManager())
	reserved, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	frpsPort := reserved.Addr().(*net.TCPAddr).Port
	require.NoError(t, reserved.Close())
	serverManager := instance.GetFRPServerManager()
	require.NoError(t, bizagent.ApplyFRPServer(context.Background(), serverManager, &pb.FRPServerInfo{
		FrpServerId: "server", Version: 1, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING,
		ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON,
		RawConfig:    []byte(fmt.Sprintf(`{"bindAddr":"127.0.0.1","bindPort":%d}`, frpsPort)),
	}, nil))
	require.Eventually(t, func() bool {
		state, found := serverManager.GetRuntimeInfo("server")
		return found && state.Running
	}, time.Second, time.Millisecond)
	require.NoError(t, container.Stop(ctx))
	require.Empty(t, serverManager.List())
	rebound, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", frpsPort))
	require.NoError(t, err)
	require.NoError(t, rebound.Close())
	select {
	case <-device.disconnected:
	case <-ctx.Done():
		t.Fatal("agent did not disconnect")
	}
}

func TestAgentConfigUsesSeparateEnvironmentIdentity(t *testing.T) {
	t.Setenv("AGENT_ID", "agent-id")
	t.Setenv("AGENT_SECRET", "agent-secret")
	t.Setenv("CLIENT_ID", "client-id")
	var cfg conf.Config
	require.NoError(t, cleanenv.ReadEnv(&cfg))
	require.Equal(t, "agent-id", cfg.Agent.ID)
	require.Equal(t, "agent-secret", cfg.Agent.Secret)
}

type agentTestLifecycle struct{ hook fx.Hook }

func (l *agentTestLifecycle) Append(h fx.Hook) { l.hook = h }

type agentTestTasks struct {
	watcher.Client
	wgReportTick   func() error
	tick           func()
	reportTick     func()
	reportDuration time.Duration
	duration       time.Duration
	stopped        bool
	addErr         error
}

func (s *agentTestTasks) AddDurationTask(duration time.Duration, task any, args ...any) error {
	if duration == defs.ReportWireGuardRuntimeInfoDuration {
		s.wgReportTick = func() error {
			return task.(func(*app.Context, string, string) error)(args[0].(*app.Context), args[1].(string), args[2].(string))
		}
	} else if s.tick != nil {
		s.reportTick = task.(func())
		s.reportDuration = duration
	} else {
		s.duration = duration
		s.tick = task.(func())
	}
	return s.addErr
}

func (s *agentTestTasks) Run() {}

func (s *agentTestTasks) Stop() { s.stopped = true }

type agentSyncLifecycleServer struct {
	agentLifecycleServer
	calls    atomic.Int32
	pulls    atomic.Int32
	block    atomic.Bool
	running  bool
	entered  chan struct{}
	canceled chan struct{}
	report   func(context.Context, *pb.ReportFRPClientRuntimeRequest) (*pb.ReportFRPClientRuntimeResponse, error)
	worker   *pb.Worker
}

func setAgentWorkerTestManager(instance app.Application) {
	instance.SetWorkersManager(workerd.NewWorkersManager())
}

func (s *agentSyncLifecycleServer) ReportFRPClientRuntime(ctx context.Context, req *pb.ReportFRPClientRuntimeRequest) (*pb.ReportFRPClientRuntimeResponse, error) {
	if s.report != nil {
		return s.report(ctx, req)
	}
	return &pb.ReportFRPClientRuntimeResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS}}, nil
}

func (s *agentSyncLifecycleServer) ListFRPClientVersions(ctx context.Context, _ *pb.ListFRPClientVersionsRequest) (*pb.ListFRPClientVersionsResponse, error) {
	s.calls.Add(1)
	if s.running {
		if s.worker != nil {
			return &pb.ListFRPClientVersionsResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS}, Agent: &pb.AgentInfo{AgentId: "a1", Version: 1, DesiredState: pb.AgentDesiredState_AGENT_DESIRED_STATE_RUNNING}}, nil
		}
		clients := []*pb.FRPClientVersion{{FrpClientId: "one", Version: 1}}
		if s.block.Load() {
			clients = append(clients, &pb.FRPClientVersion{FrpClientId: "blocked", Version: 1})
		}
		return &pb.ListFRPClientVersionsResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS}, Agent: &pb.AgentInfo{AgentId: "a1", Version: 1, DesiredState: pb.AgentDesiredState_AGENT_DESIRED_STATE_RUNNING}, Clients: clients}, nil
	}
	if s.block.Load() {
		close(s.entered)
		<-ctx.Done()
		close(s.canceled)
		return nil, ctx.Err()
	}
	return &pb.ListFRPClientVersionsResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS}, Agent: &pb.AgentInfo{AgentId: "a1", Version: 1, DesiredState: pb.AgentDesiredState_AGENT_DESIRED_STATE_STOPPED}, Clients: []*pb.FRPClientVersion{{FrpClientId: "one", Version: 1}}}, nil
}

func (s *agentSyncLifecycleServer) ListWorkerVersions(context.Context, *pb.ListWorkerVersionsRequest) (*pb.ListWorkerVersionsResponse, error) {
	workers := []*pb.WorkerVersion{}
	if s.worker != nil {
		workers = append(workers, &pb.WorkerVersion{WorkerId: s.worker.GetWorkerId(), Version: s.worker.GetVersion()})
	}
	return &pb.ListWorkerVersionsResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS}, Workers: workers}, nil
}

func (s *agentSyncLifecycleServer) PullWorkerConfig(_ context.Context, req *pb.PullWorkerConfigRequest) (*pb.PullWorkerConfigResponse, error) {
	if s.worker == nil || req.GetWorkerId() != s.worker.GetWorkerId() {
		return nil, errors.New("worker not found")
	}
	return &pb.PullWorkerConfigResponse{
		Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS},
		Worker: proto.Clone(s.worker).(*pb.Worker),
	}, nil
}

func (s *agentSyncLifecycleServer) PullFRPClientConfig(ctx context.Context, req *pb.PullFRPClientConfigRequest) (*pb.PullFRPClientConfigResponse, error) {
	s.pulls.Add(1)
	if s.running {
		if req.GetFrpClientId() == "blocked" {
			close(s.entered)
			<-ctx.Done()
			close(s.canceled)
			return nil, ctx.Err()
		}
		return &pb.PullFRPClientConfigResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS}, Client: &pb.FRPClientInfo{
			FrpClientId: "one", AgentId: proto.String("a1"), Version: 1, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING,
			ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, RawConfig: []byte(`{"serverAddr":"127.0.0.1","serverPort":1,"loginFailExit":false}`),
		}}, nil
	}
	return nil, errors.New("paused agent must not pull")
}

func TestAgentLifecyclePausedStartupPeriodicTriggerAndExit(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	server := grpc.NewServer()
	service := &agentSyncLifecycleServer{agentLifecycleServer: agentLifecycleServer{registered: make(chan struct{}), disconnected: make(chan struct{})}, entered: make(chan struct{}), canceled: make(chan struct{})}
	pb.RegisterMasterServer(server, service)
	var workers conc.WaitGroup
	workers.Go(func() { _ = server.Serve(listener) })
	defer func() { server.Stop(); workers.Wait() }()
	instance := app.NewApp()
	instance.SetStreamLogHookMgr(bizcommon.NewHookMgr(logrus.New()))
	cfg := conf.Config{}
	cfg.Agent.ID, cfg.Agent.Secret = "a1", "secret"
	cfg.Agent.RPCURL = "grpc://" + listener.Addr().String()
	instance.SetConfig(cfg)
	setAgentWorkerTestManager(instance)
	lifecycle, tasks := &agentTestLifecycle{}, &agentTestTasks{}
	runAgent(runAgentParam{Lc: lifecycle, AppInstance: instance, Cfg: cfg, TaskManager: tasks, WorkersManager: instance.GetWorkersManager(), WireGuardManager: wg.NewWireGuardManager(instance)})
	startCtx, cancelStart := context.WithCancel(context.Background())
	require.NoError(t, lifecycle.hook.OnStart(startCtx))
	defer lifecycle.hook.OnStop(context.Background())
	cancelStart()
	require.Eventually(t, func() bool { return service.calls.Load() > 0 }, time.Second, time.Millisecond)
	require.Zero(t, service.pulls.Load())
	require.Empty(t, instance.GetFRPClientManager().List())
	require.Equal(t, defs.PullConfigDuration, tasks.duration)
	require.NotNil(t, tasks.reportTick)
	service.block.Store(true)
	tasks.tick()
	select {
	case <-service.entered:
	case <-time.After(time.Second):
		t.Fatal("periodic trigger did not pull")
	}
	require.NoError(t, lifecycle.hook.OnStop(context.Background()))
	require.True(t, tasks.stopped)
	select {
	case <-service.canceled:
	case <-time.After(time.Second):
		t.Fatal("exit did not cancel request")
	}
	require.Empty(t, instance.GetFRPClientManager().List())
}

func TestAgentLifecycleExitStopsAndDeletesWorker(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	server := grpc.NewServer()
	worker := &pb.Worker{WorkerId: proto.String("worker-one"), Version: 1, Code: proto.String("worker-code"), AgentIds: []string{"a1"}}
	workerd.FillWorkerValue(worker, 1)
	service := &agentSyncLifecycleServer{
		agentLifecycleServer: agentLifecycleServer{registered: make(chan struct{}), disconnected: make(chan struct{})},
		running:              true,
		worker:               worker,
		entered:              make(chan struct{}),
		canceled:             make(chan struct{}),
	}
	pb.RegisterMasterServer(server, service)
	var serverWorkers conc.WaitGroup
	serverWorkers.Go(func() { _ = server.Serve(listener) })
	defer func() { server.Stop(); serverWorkers.Wait() }()

	workerdWorkDir := t.TempDir()
	binaryPath := filepath.Join(t.TempDir(), "test-workerd")
	require.NoError(t, os.WriteFile(binaryPath, []byte(`#!/bin/sh
cp src/entry.js observed-code
echo $$ > worker.pid
while :; do sleep 1; done
`), 0o755))
	instance := app.NewApp()
	instance.SetStreamLogHookMgr(bizcommon.NewHookMgr(logrus.New()))
	cfg := conf.Config{}
	cfg.Agent.ID, cfg.Agent.Secret = "a1", "secret"
	cfg.Agent.Worker.WorkerdWorkDir = workerdWorkDir
	cfg.Agent.Features.EnableFunctions = true
	cfg.Agent.RPCURL = "grpc://" + listener.Addr().String()
	instance.SetConfig(cfg)
	execManager := workerd.NewExecManager(binaryPath, nil)
	instance.SetWorkerExecManager(execManager)
	instance.SetWorkersManager(workerd.NewWorkersManager())
	lifecycle, tasks := &agentTestLifecycle{}, &agentTestTasks{}
	runAgent(runAgentParam{Lc: lifecycle, AppInstance: instance, Cfg: cfg, TaskManager: tasks, WorkersManager: instance.GetWorkersManager(), WireGuardManager: wg.NewWireGuardManager(instance)})
	require.NoError(t, lifecycle.hook.OnStart(context.Background()))
	var stopOnce sync.Once
	stop := func() { stopOnce.Do(func() { require.NoError(t, lifecycle.hook.OnStop(context.Background())) }) }
	t.Cleanup(stop)

	workerDir := workerd.WorkerCWDPath(context.Background(), worker, workerdWorkDir)
	var workerPID int
	require.Eventually(t, func() bool {
		rawPID, readErr := os.ReadFile(filepath.Join(workerDir, "worker.pid"))
		if readErr != nil {
			return false
		}
		workerPID, readErr = strconv.Atoi(strings.TrimSpace(string(rawPID)))
		return readErr == nil
	}, 3*time.Second, 20*time.Millisecond)
	require.Equal(t, "worker-code", string(requireReadFile(t, filepath.Join(workerDir, "observed-code"))))

	stop()
	require.Empty(t, instance.GetWorkersManager().ListWorkers())
	_, err = os.Stat(workerDir)
	require.ErrorIs(t, err, os.ErrNotExist)
	require.Eventually(t, func() bool {
		return syscall.Kill(workerPID, 0) != nil
	}, 3*time.Second, 20*time.Millisecond)
}

func requireReadFile(t *testing.T, path string) []byte {
	t.Helper()
	content, err := os.ReadFile(path)
	require.NoError(t, err)
	return content
}

func TestAgentLifecycleStartFailureStopsScheduler(t *testing.T) {
	for _, kind := range []string{"credential", "schedule"} {
		t.Run(kind, func(t *testing.T) {
			endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusUnauthorized) }))
			defer endpoint.Close()
			instance := app.NewApp()
			instance.SetStreamLogHookMgr(bizcommon.NewHookMgr(logrus.New()))
			cfg := conf.Config{}
			cfg.Agent.ID, cfg.Agent.Secret = "a1", "secret"
			cfg.Agent.RPCURL = "grpc://127.0.0.1:1"
			cfg.Agent.APIURL = endpoint.URL
			cfg.Agent.TLSRPC = kind == "credential"
			instance.SetConfig(cfg)
			setAgentWorkerTestManager(instance)
			lifecycle, tasks := &agentTestLifecycle{}, &agentTestTasks{}
			if kind == "schedule" {
				tasks.addErr = errors.New("schedule rejected")
			}
			runAgent(runAgentParam{Lc: lifecycle, AppInstance: instance, Cfg: cfg, TaskManager: tasks, WorkersManager: instance.GetWorkersManager(), WireGuardManager: wg.NewWireGuardManager(instance)})
			require.Error(t, lifecycle.hook.OnStart(context.Background()))
			require.True(t, tasks.stopped, "当前 hook 启动失败时 Fx 不会自动调用它的 OnStop")
		})
	}
}

func TestAgentLifecycleExitStopsRunningInstanceAndConfigRequest(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	server := grpc.NewServer()
	service := &agentSyncLifecycleServer{agentLifecycleServer: agentLifecycleServer{registered: make(chan struct{}), disconnected: make(chan struct{})}, running: true, entered: make(chan struct{}), canceled: make(chan struct{})}
	pb.RegisterMasterServer(server, service)
	var workers conc.WaitGroup
	workers.Go(func() { _ = server.Serve(listener) })
	defer func() { server.Stop(); workers.Wait() }()
	instance := app.NewApp()
	instance.SetStreamLogHookMgr(bizcommon.NewHookMgr(logrus.New()))
	cfg := conf.Config{}
	cfg.Agent.ID, cfg.Agent.Secret = "a1", "secret"
	cfg.Agent.RPCURL = "grpc://" + listener.Addr().String()
	instance.SetConfig(cfg)
	setAgentWorkerTestManager(instance)
	lifecycle, tasks := &agentTestLifecycle{}, &agentTestTasks{}
	runAgent(runAgentParam{Lc: lifecycle, AppInstance: instance, Cfg: cfg, TaskManager: tasks, WorkersManager: instance.GetWorkersManager(), WireGuardManager: wg.NewWireGuardManager(instance)})
	require.NoError(t, lifecycle.hook.OnStart(context.Background()))
	defer lifecycle.hook.OnStop(context.Background())
	ctrl := instance.GetFRPClientManager()
	require.Eventually(t, func() bool {
		state, found := ctrl.GetRuntimeInfo("one")
		return found && state.AppliedVersion == 1 && state.Running
	}, time.Second, time.Millisecond)
	service.block.Store(true)
	tasks.tick()
	select {
	case <-service.entered:
	case <-time.After(time.Second):
		t.Fatal("configuration request did not start")
	}
	// 在途读取期间保留一个后续触发；退出后不能继续消费它。
	tasks.tick()
	calls := service.calls.Load()
	require.NoError(t, lifecycle.hook.OnStop(context.Background()))
	require.True(t, tasks.stopped)
	select {
	case <-service.canceled:
	case <-time.After(time.Second):
		t.Fatal("exit did not cancel configuration request")
	}
	require.Empty(t, ctrl.List(), "退出 hook 返回前必须等运行实例结束并清空记录")
	tasks.tick()
	require.Equal(t, calls, service.calls.Load())
}

func TestAgentLifecyclePeriodicReportAndExitCancelsReport(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	server := grpc.NewServer()
	service := &agentSyncLifecycleServer{agentLifecycleServer: agentLifecycleServer{registered: make(chan struct{}), disconnected: make(chan struct{})}}
	entered := make(chan *pb.ReportFRPClientRuntimeRequest, 8)
	canceled := make(chan struct{}, 8)
	service.report = func(ctx context.Context, req *pb.ReportFRPClientRuntimeRequest) (*pb.ReportFRPClientRuntimeResponse, error) {
		entered <- req
		<-ctx.Done()
		canceled <- struct{}{}
		return nil, ctx.Err()
	}
	pb.RegisterMasterServer(server, service)
	var workers conc.WaitGroup
	workers.Go(func() { _ = server.Serve(listener) })
	defer func() { server.Stop(); workers.Wait() }()
	instance := app.NewApp()
	instance.SetStreamLogHookMgr(bizcommon.NewHookMgr(logrus.New()))
	cfg := conf.Config{}
	cfg.Agent.ID, cfg.Agent.Secret = "a1", "secret"
	cfg.Agent.RPCURL = "grpc://" + listener.Addr().String()
	instance.SetConfig(cfg)
	setAgentWorkerTestManager(instance)
	lifecycle, tasks := &agentTestLifecycle{}, &agentTestTasks{}
	runAgent(runAgentParam{Lc: lifecycle, AppInstance: instance, Cfg: cfg, TaskManager: tasks, WorkersManager: instance.GetWorkersManager(), WireGuardManager: wg.NewWireGuardManager(instance)})
	require.NoError(t, lifecycle.hook.OnStart(context.Background()))
	defer lifecycle.hook.OnStop(context.Background())
	require.Eventually(t, func() bool { return instance.GetAgentRPCHandler().GetSessionID() != "" }, time.Second, time.Millisecond)
	require.NoError(t, bizagent.ApplyFRPClient(context.Background(), instance.GetFRPClientManager(), &pb.FRPClientInfo{FrpClientId: "one", Version: 1, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED}))
	require.Equal(t, defs.FRPClientRuntimeReportInterval, tasks.reportDuration)
	require.NotNil(t, tasks.reportTick)
	tasks.reportTick()
	select {
	case req := <-entered:
		require.Equal(t, "lifecycle", req.SessionId)
		require.Equal(t, "one", req.Runtime.FrpClientId)
	case <-time.After(time.Second):
		t.Fatal("periodic report did not reach master")
	}
	stopCtx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	require.NoError(t, lifecycle.hook.OnStop(stopCtx))
	require.NoError(t, stopCtx.Err(), "退出应取消报告而不是等待五秒 RPC 超时")
	select {
	case <-canceled:
	case <-time.After(time.Second):
		t.Fatal("shutdown did not cancel runtime report")
	}
	require.Empty(t, instance.GetFRPClientManager().List())
}

func (s *agentSyncLifecycleServer) ListAgentWireGuards(context.Context, *pb.ListAgentWireGuardsRequest) (*pb.ListAgentWireGuardsResponse, error) {
	return &pb.ListAgentWireGuardsResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS}}, nil
}

// WireGuard 复用 Agent 同步周期；退出必须取消尚未完成的完整拉取。
type wireGuardLifecycleServer struct {
	agentSyncLifecycleServer
	version    atomic.Int64
	paused     atomic.Bool
	wgBlock    atomic.Bool
	cfg        *pb.WireGuardConfig
	wgEntered  chan struct{}
	wgCanceled chan struct{}
	reports    atomic.Int32
}

func (s *wireGuardLifecycleServer) ListFRPClientVersions(context.Context, *pb.ListFRPClientVersionsRequest) (*pb.ListFRPClientVersionsResponse, error) {
	desired := pb.AgentDesiredState_AGENT_DESIRED_STATE_RUNNING
	if s.paused.Load() {
		desired = pb.AgentDesiredState_AGENT_DESIRED_STATE_STOPPED
	}
	return &pb.ListFRPClientVersionsResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS}, Agent: &pb.AgentInfo{AgentId: "a1", Version: s.version.Load(), DesiredState: desired}}, nil
}

func (s *wireGuardLifecycleServer) ListAgentWireGuards(ctx context.Context, _ *pb.ListAgentWireGuardsRequest) (*pb.ListAgentWireGuardsResponse, error) {
	if s.wgBlock.Load() {
		select {
		case s.wgEntered <- struct{}{}:
		default:
		}
		<-ctx.Done()
		select {
		case s.wgCanceled <- struct{}{}:
		default:
		}
		return nil, ctx.Err()
	}
	return &pb.ListAgentWireGuardsResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS}, WireguardConfigs: []*pb.WireGuardConfig{proto.Clone(s.cfg).(*pb.WireGuardConfig)}}, nil
}

func (s *wireGuardLifecycleServer) ReportWireGuardRuntimeInfo(_ context.Context, req *pb.ReportWireGuardRuntimeInfoReq) (*pb.ReportWireGuardRuntimeInfoResp, error) {
	if req.GetBase().GetAgentId() != "a1" || req.GetRuntimeInfo().GetAgentId() != "a1" || req.GetRuntimeInfo().GetInterfaceName() != "wg0" {
		return nil, errors.New("wrong report identity")
	}
	s.reports.Add(1)
	return &pb.ReportWireGuardRuntimeInfoResp{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS}}, nil
}

func TestAgentLifecycleWireGuard(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	udp, err := net.ListenPacket("udp", "127.0.0.1:0")
	require.NoError(t, err)
	port := uint32(udp.LocalAddr().(*net.UDPAddr).Port)
	udp.Close()
	service := &wireGuardLifecycleServer{
		agentSyncLifecycleServer: agentSyncLifecycleServer{agentLifecycleServer: agentLifecycleServer{registered: make(chan struct{}), disconnected: make(chan struct{})}},
		cfg:                      &pb.WireGuardConfig{Id: 1, NetworkId: 1, AgentId: "a1", InterfaceName: "wg0", ListenPort: port, LocalAddress: "10.244.0.1/24", PrivateKey: wg.GenerateKeys().PrivateKeyBase64, UseGvisorNet: true},
		wgEntered:                make(chan struct{}, 1), wgCanceled: make(chan struct{}, 1),
	}
	service.version.Store(1)
	server := grpc.NewServer()
	pb.RegisterMasterServer(server, service)
	go server.Serve(listener)
	t.Cleanup(server.Stop)
	instance := app.NewApp()
	instance.SetStreamLogHookMgr(bizcommon.NewHookMgr(logrus.New()))
	cfg := conf.Config{}
	cfg.Agent.ID, cfg.Agent.Secret = "a1", "secret"
	cfg.Agent.RPCURL = "grpc://" + listener.Addr().String()
	instance.SetConfig(cfg)
	setAgentWorkerTestManager(instance)
	lifecycle, tasks := &agentTestLifecycle{}, &agentTestTasks{}
	runAgent(runAgentParam{Lc: lifecycle, AppInstance: instance, Cfg: cfg, TaskManager: tasks, WorkersManager: instance.GetWorkersManager(), WireGuardManager: wg.NewWireGuardManager(instance)})
	require.NoError(t, lifecycle.hook.OnStart(context.Background()))
	stopped := false
	t.Cleanup(func() {
		if !stopped {
			require.NoError(t, lifecycle.hook.OnStop(context.Background()))
		}
	})
	manager := instance.GetWireGuardManager()
	waitRunning := func() {
		require.Eventually(t, func() bool {
			svc, ok := manager.GetService("wg0")
			if !ok {
				return false
			}
			_, err := svc.GetWGRuntimeInfo()
			return err == nil
		}, 3*time.Second, 10*time.Millisecond)
	}
	waitRunning()
	require.NoError(t, tasks.wgReportTick())
	require.EqualValues(t, 1, service.reports.Load())
	service.paused.Store(true)
	service.version.Store(2)
	notify := func() {
		data, err := proto.Marshal(&pb.CommonRequest{})
		require.NoError(t, err)
		response := bizagent.HandleMasterMessage(app.NewContext(context.Background(), instance), &pb.MasterMessage{Event: pb.Event_EVENT_PULL_WIREGUARD_CONFIG, Kind: pb.MessageKind_MESSAGE_KIND_REQUEST, Data: data})
		require.Equal(t, pb.Event_EVENT_PULL_WIREGUARD_CONFIG, response.GetEvent())
	}
	notify()
	require.Eventually(t, func() bool { return len(manager.GetAllServices()) == 0 }, time.Second, 10*time.Millisecond)
	// 迟到的直接创建由下一次完整同步收敛，不新增业务状态或版本。
	_, err = bizagent.CreateWireGuard(app.NewContext(context.Background(), instance), &pb.CreateWireGuardRequest{WireguardConfig: proto.Clone(service.cfg).(*pb.WireGuardConfig)})
	require.NoError(t, err)
	notify()
	require.Eventually(t, func() bool { return len(manager.GetAllServices()) == 0 }, time.Second, 10*time.Millisecond)
	service.paused.Store(false)
	service.version.Store(3)
	notify()
	waitRunning()
	service.wgBlock.Store(true)
	notify()
	select {
	case <-service.wgEntered:
	case <-time.After(time.Second):
		t.Fatal("wireguard pull did not start")
	}
	require.NoError(t, lifecycle.hook.OnStop(context.Background()))
	stopped = true
	select {
	case <-service.wgCanceled:
	case <-time.After(time.Second):
		t.Fatal("exit did not cancel wireguard pull")
	}
	require.Empty(t, manager.GetAllServices())
	udp, err = net.ListenPacket("udp", net.JoinHostPort("0.0.0.0", strconv.Itoa(int(port))))
	require.NoError(t, err, "wireguard port must be released after exit")
	udp.Close()
}

func TestMasterApplicationSharesControlConnections(t *testing.T) {
	var instance app.Application
	var connections app.ControlConnections
	container := fx.New(fx.NopLogger,
		fx.Supply(fx.Annotate(conf.Config{}, fx.ResultTags(`name:"originConfig"`))),
		fx.Provide(NewBaseApp, rpc.NewControlConnections, NewLogHookManager, shell.NewPTYMgr, tunnel.NewTunnelMgr),
		fx.Populate(&instance, &connections),
	)
	require.NoError(t, container.Err())
	require.Same(t, connections, instance.GetControlConnections())
	connections.Publish(defs.NewConnector("a1", "session", nil))
	require.True(t, instance.GetControlConnections().AgentConnection("a1").GetOnline())
}

func TestMasterCompositionWithAgentControl(t *testing.T) {
	require.NoError(t, fx.ValidateApp(fx.NopLogger, applicationMod, masterMod,
		fx.Supply(conf.Config{}, fx.Annotate(conf.Config{}, fx.ResultTags(`name:"originConfig"`)), embed.FS{}),
		fx.Invoke(NewConfigPrinter), fx.Invoke(runMaster),
	))
}
