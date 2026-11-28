//go:build !windows

package shared

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/VaalaCat/frp-panel/conf"
	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
)

type workerAgentProcess struct {
	workDir string
}

func TestWorkerAgentTwoAgentLifecycle(t *testing.T) {
	dsn := filepath.Join(t.TempDir(), "data.db") + "?_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)"
	master := newFreshInstallMaster(t, dsn)
	registered := &pb.RegisterResponse{}
	require.Equal(t, 200, freshRequest(t, master.router, "", "/api/v2/auth/register", &pb.RegisterRequest{
		Username: proto.String("admin"), Password: proto.String("password"), Email: proto.String("admin@example.com"),
	}, registered))
	token := freshLogin(t, master, "admin", "password")
	agentA := createWorkerAgent(t, master, token, "agent-a")
	agentB := createWorkerAgent(t, master, token, "agent-b")

	address, stopMaster := startStructuredConfigMaster(t, master)
	runningA := startWorkerAgentProcess(t, address, agentA)
	runningB := startWorkerAgentProcess(t, address, agentB)

	created := &pb.CreateWorkerResponse{}
	require.Equal(t, 200, freshRequest(t, master.router, token, "/api/v2/worker/create", &pb.CreateWorkerRequest{
		AgentIds: []string{agentA.GetAgent().GetAgentId(), agentB.GetAgent().GetAgentId()},
		Worker: &pb.Worker{
			Name: proto.String("worker"), CodeEntry: proto.String("entry.js"), Code: proto.String("version-1"),
		},
	}, created))
	workerID := created.GetWorkerId()
	require.NotEmpty(t, workerID)
	workerDirA := requireWorkerAgentOutput(t, runningA, workerID, agentA.GetAgent().GetAgentId()+":version-1")
	workerDirB := requireWorkerAgentOutput(t, runningB, workerID, agentB.GetAgent().GetAgentId()+":version-1")
	aPID := requireWorkerAgentPID(t, workerDirA, 0)
	bPID := requireWorkerAgentPID(t, workerDirB, 0)
	requireWorkerAgentApplied(t, master, token, workerID, agentA.GetAgent().GetAgentId(), 1)
	requireWorkerAgentApplied(t, master, token, workerID, agentB.GetAgent().GetAgentId(), 1)

	updated := &pb.UpdateWorkerResponse{}
	require.Equal(t, 200, freshRequest(t, master.router, token, "/api/v2/worker/update", &pb.UpdateWorkerRequest{
		ExpectedVersion: 1,
		AgentIds:        []string{agentA.GetAgent().GetAgentId(), agentB.GetAgent().GetAgentId()},
		Worker:          &pb.Worker{WorkerId: proto.String(workerID), Code: proto.String("version-2")},
	}, updated))
	require.EqualValues(t, 2, updated.GetWorker().GetVersion())
	requireWorkerAgentOutput(t, runningA, workerID, agentA.GetAgent().GetAgentId()+":version-2")
	requireWorkerAgentOutput(t, runningB, workerID, agentB.GetAgent().GetAgentId()+":version-2")
	aPID = requireWorkerAgentPID(t, workerDirA, aPID)
	bPID = requireWorkerAgentPID(t, workerDirB, bPID)
	requireWorkerAgentApplied(t, master, token, workerID, agentA.GetAgent().GetAgentId(), 2)
	requireWorkerAgentApplied(t, master, token, workerID, agentB.GetAgent().GetAgentId(), 2)

	reassigned := &pb.UpdateWorkerResponse{}
	require.Equal(t, 200, freshRequest(t, master.router, token, "/api/v2/worker/update", &pb.UpdateWorkerRequest{
		ExpectedVersion: 2,
		AgentIds:        []string{agentB.GetAgent().GetAgentId()},
		Worker:          &pb.Worker{WorkerId: proto.String(workerID)},
	}, reassigned))
	require.EqualValues(t, 3, reassigned.GetWorker().GetVersion())
	requireWorkerAgentRemoved(t, workerDirA)
	require.Eventually(t, func() bool { return syscall.Kill(aPID, 0) != nil }, 5*time.Second, 20*time.Millisecond)
	bPID = requireWorkerAgentPID(t, workerDirB, bPID)
	requireWorkerAgentApplied(t, master, token, workerID, agentB.GetAgent().GetAgentId(), 3)
	requireWorkerAgentOutput(t, runningB, workerID, agentB.GetAgent().GetAgentId()+":version-2")

	stopMaster()
	time.Sleep(defs.FRPClientRuntimeReportInterval + time.Second)
	require.NoError(t, syscall.Kill(bPID, 0))
	require.Equal(t, agentB.GetAgent().GetAgentId()+":version-2", string(requireReadFile(t, filepath.Join(workerDirB, "observed-code"))))
	require.NoError(t, master.Close())

	master = newFreshInstallMaster(t, dsn)
	token = freshLogin(t, master, "admin", "password")
	listener, err := net.Listen("tcp", address)
	require.NoError(t, err)
	stopMaster = serveStructuredConfigMaster(t, master, listener)
	requireWorkerAgentApplied(t, master, token, workerID, agentB.GetAgent().GetAgentId(), 3)
	code, err := sendFreshRequest(master.router, token, "/api/v2/worker/runtime/get", &pb.GetWorkerRuntimeRequest{
		WorkerId: workerID, AgentId: agentA.GetAgent().GetAgentId(),
	}, &pb.GetWorkerRuntimeResponse{})
	require.NoError(t, err)
	require.NotEqual(t, 200, code)

	deleted := &pb.RemoveWorkerResponse{}
	require.Equal(t, 200, freshRequest(t, master.router, token, "/api/v2/worker/delete", &pb.RemoveWorkerRequest{
		WorkerId: proto.String(workerID), ExpectedVersion: 3,
	}, deleted))
	requireWorkerAgentRemoved(t, workerDirB)
	require.Eventually(t, func() bool { return syscall.Kill(bPID, 0) != nil }, 5*time.Second, 20*time.Millisecond)
	stopMaster()
}

func createWorkerAgent(t *testing.T, master *freshInstallMaster, token, name string) *pb.CreateAgentResponse {
	t.Helper()
	response := &pb.CreateAgentResponse{}
	require.Equal(t, 200, freshRequest(t, master.router, token, "/api/v2/agent/create", &pb.CreateAgentRequest{Name: name}, response))
	return response
}

func startWorkerAgentProcess(t *testing.T, masterAddress string, agent *pb.CreateAgentResponse) workerAgentProcess {
	t.Helper()
	agentID := agent.GetAgent().GetAgentId()
	workDir := t.TempDir()
	binaryPath := filepath.Join(t.TempDir(), "test-workerd")
	script := fmt.Sprintf(`#!/bin/sh
config=""
for arg in "$@"; do config="$arg"; done
worker_dir=$(dirname "$config")
printf '%%s:' %q > "$worker_dir/observed-code"
cat "$worker_dir/src/entry.js" >> "$worker_dir/observed-code"
echo $$ > "$worker_dir/fixture.pid"
trap 'exit 0' TERM INT
while :; do sleep 1; done
`, agentID)
	require.NoError(t, os.WriteFile(binaryPath, []byte(script), 0o755))

	return startWorkerAgentProcessWithBinary(t, masterAddress, agent, binaryPath, workDir)
}

func startWorkerAgentProcessWithBinary(t *testing.T, masterAddress string, agent *pb.CreateAgentResponse, binaryPath, workDir string) workerAgentProcess {
	t.Helper()
	agentID := agent.GetAgent().GetAgentId()

	cfg := conf.Config{}
	cfg.Agent.ID = agentID
	cfg.Agent.Secret = agent.GetSecret()
	cfg.Agent.Features.EnableFunctions = true
	cfg.Agent.Worker.WorkerdBinaryPath = binaryPath
	cfg.Agent.Worker.WorkerdWorkDir = workDir
	cfg.Agent.RPCURL = "grpc://" + masterAddress
	container := newAgentApp(cfg)
	startCtx, cancelStart := context.WithTimeout(context.Background(), 10*time.Second)
	require.NoError(t, container.Start(startCtx))
	cancelStart()
	stop := sync.OnceFunc(func() {
		stopCtx, cancelStop := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancelStop()
		require.NoError(t, container.Stop(stopCtx))
	})
	t.Cleanup(stop)
	return workerAgentProcess{workDir: workDir}
}

func requireWorkerAgentApplied(t *testing.T, master *freshInstallMaster, token, workerID, agentID string, version int64) {
	t.Helper()
	require.Eventually(t, func() bool {
		response := &pb.GetWorkerRuntimeResponse{}
		code, err := sendFreshRequest(master.router, token, "/api/v2/worker/runtime/get", &pb.GetWorkerRuntimeRequest{
			WorkerId: workerID, AgentId: agentID,
		}, response)
		return err == nil && code == 200 &&
			response.GetFreshness() == pb.WorkerRuntimeFreshness_WORKER_RUNTIME_FRESHNESS_FRESH &&
			response.GetRuntime().GetAppliedVersion() == version && response.GetRuntime().GetRunning()
	}, 2*defs.PullConfigDuration+15*time.Second, 20*time.Millisecond)
}

func requireWorkerAgentOutput(t *testing.T, agent workerAgentProcess, workerID, expected string) string {
	t.Helper()
	workerDir := filepath.Join(agent.workDir, defs.WorkerInfoPath, workerID)
	require.Eventually(t, func() bool {
		content, err := os.ReadFile(filepath.Join(workerDir, "observed-code"))
		return err == nil && string(content) == expected
	}, defs.PullConfigDuration+15*time.Second, 20*time.Millisecond)
	return workerDir
}

func requireWorkerAgentPID(t *testing.T, workerDir string, previousPID int) int {
	t.Helper()
	var pid int
	require.Eventually(t, func() bool {
		raw, err := os.ReadFile(filepath.Join(workerDir, "fixture.pid"))
		if err != nil {
			return false
		}
		pid, err = strconv.Atoi(strings.TrimSpace(string(raw)))
		return err == nil && pid != previousPID && syscall.Kill(pid, 0) == nil
	}, defs.PullConfigDuration+15*time.Second, 20*time.Millisecond)
	return pid
}

func requireWorkerAgentRemoved(t *testing.T, workerDir string) {
	t.Helper()
	require.Eventually(t, func() bool {
		_, err := os.Stat(workerDir)
		return os.IsNotExist(err)
	}, defs.PullConfigDuration+15*time.Second, 20*time.Millisecond)
}
