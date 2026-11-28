package workerd

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/VaalaCat/frp-panel/conf"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/samber/lo"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
)

type redeployTestExecutor struct {
	starts, stops map[string]int
}

func (e *redeployTestExecutor) RunCmd(id, _ string, _ []string) { e.starts[id]++ }
func (e *redeployTestExecutor) ExitCmd(id string)               { e.stops[id]++ }
func (*redeployTestExecutor) ExitAllCmd()                       {}
func (*redeployTestExecutor) UpdateBinaryPath(string)           {}

func TestWorkersManagerRedeployPreservesVersionAndSibling(t *testing.T) {
	manager := NewWorkersManager()
	instance := app.NewApp()
	cfg := conf.Config{}
	cfg.Agent.Features.EnableFunctions = true
	cfg.Agent.Worker.WorkerdWorkDir = t.TempDir()
	instance.SetConfig(cfg)
	executor := &redeployTestExecutor{starts: map[string]int{}, stops: map[string]int{}}
	instance.SetWorkerExecManager(executor)
	ctx := app.NewContext(t.Context(), instance)
	first, sibling := newTestWorker("first", 2, "latest"), newTestWorker("sibling", 1, "untouched")
	require.NoError(t, manager.ApplyWorker(ctx, first))
	require.NoError(t, manager.ApplyWorker(ctx, sibling))
	require.NoError(t, manager.RedeployWorker(ctx, first))
	require.Equal(t, map[string]int{"first": 2, "sibling": 1}, executor.starts)
	require.Equal(t, map[string]int{"first": 1}, executor.stops)
	require.EqualValues(t, 2, requireWorkerRuntime(t, manager, ctx, "first").GetAppliedVersion())
	require.Error(t, manager.RedeployWorker(ctx, newTestWorker("first", 1, "stale")))
	require.Equal(t, 2, executor.starts["first"])
	require.Equal(t, "latest", readFile(t, CodeFilePath(ctx, first, cfg.Agent.Worker.WorkerdWorkDir)))

	broken := newTestWorker("first", 3, "invalid-newer-version")
	broken.ConfigTemplate = proto.String("{{")
	require.Error(t, manager.ApplyWorker(ctx, broken))
	require.Error(t, manager.RedeployWorker(ctx, first), "a failed newer attempt still rejects old commands")
	require.Equal(t, 2, executor.starts["first"])
	require.EqualValues(t, 3, requireWorkerRuntime(t, manager, ctx, "first").GetAttemptedVersion())
	require.EqualValues(t, 2, requireWorkerRuntime(t, manager, ctx, "first").GetAppliedVersion())
}

func TestWorkerdControllerGarbageCollectsConfiguredDirectory(t *testing.T) {
	t.Chdir(t.TempDir())
	worker := newTestWorker("worker-one", 1, "code")
	controller := NewWorkerdController(worker, "workerd-data")
	workerDir := WorkerCWDPath(t.Context(), worker, "workerd-data")
	if err := os.MkdirAll(workerDir, 0o755); err != nil {
		t.Fatal(err)
	}

	controller.GarbageCollect()
	if _, err := os.Stat(workerDir); !os.IsNotExist(err) {
		t.Fatalf("worker directory still exists: %v", err)
	}

	unsafeWorker := newTestWorker("../../outside", 1, "code")
	unsafeDir := WorkerCWDPath(t.Context(), unsafeWorker, "workerd-data")
	if err := os.MkdirAll(unsafeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	NewWorkerdController(unsafeWorker, "workerd-data").GarbageCollect()
	if _, err := os.Stat(unsafeDir); err != nil {
		t.Fatalf("directory outside workerd root was removed: %v", err)
	}
}

func TestWorkersManagerAppliesAndRestartsWorker(t *testing.T) {
	manager, ctx, workerdWorkDir := newWorkersManagerTestEnv(t)
	worker := newTestWorker("worker-one", 2, "version-two")

	if err := manager.ApplyWorker(ctx, worker); err != nil {
		t.Fatalf("ApplyWorker() error = %v", err)
	}
	workerDir := WorkerCWDPath(ctx, worker, workerdWorkDir)
	waitForFileContent(t, filepath.Join(workerDir, "observed-code"), "version-two")
	firstPID := readWorkerPID(t, workerDir)

	if err := manager.ApplyWorker(ctx, worker); err != nil {
		t.Fatalf("ApplyWorker() same version error = %v", err)
	}
	if pid := readWorkerPID(t, workerDir); pid != firstPID {
		t.Fatalf("same running version restarted: pid = %d, want %d", pid, firstPID)
	}

	if err := manager.ApplyWorker(ctx, newTestWorker(worker.GetWorkerId(), 1, "older")); err != nil {
		t.Fatalf("ApplyWorker() older version error = %v", err)
	}
	if got := readFile(t, filepath.Join(workerDir, "observed-code")); got != "version-two" {
		t.Fatalf("older version changed running code to %q", got)
	}

	killWorker(t, firstPID)
	waitForWorkerPID(t, workerDir, func(pid int) bool { return pid != firstPID })
	if err := manager.ApplyWorker(ctx, worker); err != nil {
		t.Fatalf("ApplyWorker() after process exit error = %v", err)
	}
	waitForFileContent(t, filepath.Join(workerDir, "observed-code"), "version-two")
}

func TestWorkersManagerStartsUpdatedCodeImmediately(t *testing.T) {
	// 1. 启动旧版本，等进程读到代码。
	manager, ctx, workerdWorkDir := newWorkersManagerTestEnv(t)
	worker := newTestWorker("worker-update", 1, "version-one")
	require.NoError(t, manager.ApplyWorker(ctx, worker))
	observedCode := filepath.Join(WorkerCWDPath(ctx, worker, workerdWorkDir), "observed-code")
	waitForFileContent(t, observedCode, "version-one")

	// 2. 应用新版本，检查新进程在本次更新后读到的代码。
	require.NoError(t, manager.ApplyWorker(ctx, newTestWorker(worker.GetWorkerId(), 2, "version-two")))
	waitForFileContent(t, observedCode, "version-two")
}

func TestWorkersManagerKeepsCurrentWorkerWhenPreparationFails(t *testing.T) {
	manager, ctx, workerdWorkDir := newWorkersManagerTestEnv(t)
	worker := newTestWorker("worker-one", 1, "version-one")
	if err := manager.ApplyWorker(ctx, worker); err != nil {
		t.Fatalf("ApplyWorker() error = %v", err)
	}
	workerDir := WorkerCWDPath(ctx, worker, workerdWorkDir)
	waitForFileContent(t, filepath.Join(workerDir, "observed-code"), "version-one")
	firstPID := readWorkerPID(t, workerDir)

	brokenWorker := newTestWorker(worker.GetWorkerId(), 2, "broken")
	brokenWorker.ConfigTemplate = lo.ToPtr("{{")
	if err := manager.ApplyWorker(ctx, brokenWorker); err == nil {
		t.Fatal("ApplyWorker() error = nil, want preparation error")
	}

	if pid := readWorkerPID(t, workerDir); pid != firstPID {
		t.Fatalf("preparation failure restarted worker: pid = %d, want %d", pid, firstPID)
	}
	if got := readFile(t, filepath.Join(workerDir, "observed-code")); got != "version-one" {
		t.Fatalf("preparation failure changed running code to %q", got)
	}
	if got := readFile(t, CodeFilePath(ctx, worker, workerdWorkDir)); got != "version-one" {
		t.Fatalf("preparation failure left code file at %q", got)
	}
	runtimeInfo := requireWorkerRuntime(t, manager, ctx, worker.GetWorkerId())
	if runtimeInfo.GetAttemptedVersion() != 2 || runtimeInfo.GetAppliedVersion() != 1 || runtimeInfo.GetApplyError() == "" {
		t.Fatalf("runtime after preparation failure = %+v", runtimeInfo)
	}
}

func TestWorkersManagerStopsWithoutDeletingCurrentConfig(t *testing.T) {
	manager, ctx, workerdWorkDir := newWorkersManagerTestEnv(t)
	worker := newTestWorker("worker-one", 1, "version-one")
	if err := manager.ApplyWorker(ctx, worker); err != nil {
		t.Fatalf("ApplyWorker() error = %v", err)
	}
	workerDir := WorkerCWDPath(ctx, worker, workerdWorkDir)
	waitForFileContent(t, filepath.Join(workerDir, "observed-code"), "version-one")

	manager.StopAllWorkers(ctx)
	if _, err := os.Stat(workerDir); err != nil {
		t.Fatalf("worker directory after StopAllWorkers() error = %v", err)
	}
	if got := manager.ListWorkers(); len(got) != 1 || got[0] != worker.GetWorkerId() {
		t.Fatalf("ListWorkers() after stop = %v", got)
	}

	if err := manager.ApplyWorker(ctx, worker); err != nil {
		t.Fatalf("ApplyWorker() after stop error = %v", err)
	}
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		runtimeInfo := requireWorkerRuntime(t, manager, ctx, worker.GetWorkerId())
		if runtimeInfo.GetRunning() {
			return
		}
		if err := manager.ApplyWorker(ctx, worker); err != nil {
			t.Fatalf("ApplyWorker() retry error = %v", err)
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("worker did not restart after retry")
}

func TestWorkersManagerDeletesOnlyRequestedWorker(t *testing.T) {
	manager, ctx, workerdWorkDir := newWorkersManagerTestEnv(t)
	firstWorker := newTestWorker("worker-one", 1, "one")
	secondWorker := newTestWorker("worker-two", 1, "two")
	for _, worker := range []*pb.Worker{firstWorker, secondWorker} {
		if err := manager.ApplyWorker(ctx, worker); err != nil {
			t.Fatalf("ApplyWorker(%q) error = %v", worker.GetWorkerId(), err)
		}
	}

	if err := manager.DeleteWorker(ctx, firstWorker.GetWorkerId()); err != nil {
		t.Fatalf("DeleteWorker() error = %v", err)
	}
	if _, err := os.Stat(WorkerCWDPath(ctx, firstWorker, workerdWorkDir)); !os.IsNotExist(err) {
		t.Fatalf("deleted worker directory still exists: %v", err)
	}
	if _, found := manager.GetWorkerRuntime(ctx, firstWorker.GetWorkerId()); found {
		t.Fatal("deleted worker runtime still exists")
	}
	waitForFileContent(t, filepath.Join(WorkerCWDPath(ctx, secondWorker, workerdWorkDir), "observed-code"), "two")
	if got := manager.ListWorkers(); len(got) != 1 || got[0] != secondWorker.GetWorkerId() {
		t.Fatalf("ListWorkers() after delete = %v", got)
	}
}

func TestWorkersManagerDeletesFailedPreparation(t *testing.T) {
	manager, ctx, workerdWorkDir := newWorkersManagerTestEnv(t)
	worker := newTestWorker("worker-one", 1, "broken")
	worker.CodeEntry = lo.ToPtr("")
	requireWorkerDir := WorkerCWDPath(ctx, worker, workerdWorkDir)

	if err := manager.ApplyWorker(ctx, worker); err == nil {
		t.Fatal("ApplyWorker() error = nil, want preparation error")
	}
	if _, err := os.Stat(requireWorkerDir); err != nil {
		t.Fatalf("failed preparation did not create test directory: %v", err)
	}
	if err := manager.DeleteWorker(ctx, worker.GetWorkerId()); err != nil {
		t.Fatalf("DeleteWorker() error = %v", err)
	}
	if _, err := os.Stat(requireWorkerDir); !os.IsNotExist(err) {
		t.Fatalf("failed worker directory still exists: %v", err)
	}
}

func newWorkersManagerTestEnv(t *testing.T) (*workersManager, *app.Context, string) {
	t.Helper()
	workerdWorkDir := t.TempDir()
	binaryPath := filepath.Join(t.TempDir(), "test-workerd")
	script := `#!/bin/sh
cp src/entry.js observed-code
echo $$ > worker.pid
while :; do sleep 1; done
`
	if err := os.WriteFile(binaryPath, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	instance := app.NewApp()
	cfg := conf.Config{}
	cfg.Agent.Features.EnableFunctions = true
	cfg.Agent.Worker.WorkerdWorkDir = workerdWorkDir
	instance.SetConfig(cfg)
	realExecManager := NewExecManager(binaryPath, nil)
	instance.SetWorkerExecManager(realExecManager)

	manager := NewWorkersManager()
	ctx := app.NewContext(t.Context(), instance)
	t.Cleanup(func() {
		manager.DeleteAllWorkers(ctx)
		realExecManager.ExitAllCmd()
	})
	return manager, ctx, workerdWorkDir
}

func newTestWorker(workerID string, version int64, code string) *pb.Worker {
	worker := &pb.Worker{
		WorkerId: lo.ToPtr(workerID),
		Version:  version,
		Code:     lo.ToPtr(code),
	}
	FillWorkerValue(worker, 1)
	return worker
}

func requireWorkerRuntime(t *testing.T, manager *workersManager, ctx *app.Context, workerID string) *pb.WorkerRuntimeInfo {
	t.Helper()
	runtimeInfo, found := manager.GetWorkerRuntime(ctx, workerID)
	if !found {
		t.Fatalf("GetWorkerRuntime(%q) not found", workerID)
	}
	return runtimeInfo
}

func readWorkerPID(t *testing.T, workerDir string) int {
	t.Helper()
	rawPID := readFile(t, filepath.Join(workerDir, "worker.pid"))
	pid, err := strconv.Atoi(strings.TrimSpace(rawPID))
	if err != nil {
		t.Fatalf("parse worker pid %q: %v", rawPID, err)
	}
	return pid
}

func waitForWorkerPID(t *testing.T, workerDir string, accept func(int) bool) int {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		rawPID, err := os.ReadFile(filepath.Join(workerDir, "worker.pid"))
		if err == nil {
			pid, parseErr := strconv.Atoi(strings.TrimSpace(string(rawPID)))
			if parseErr == nil && accept(pid) {
				return pid
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("worker pid did not reach expected value")
	return 0
}

func waitForFileContent(t *testing.T, path string, want string) {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		content, err := os.ReadFile(path)
		if err == nil && string(content) == want {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("%s content = %q, want %q", path, readFile(t, path), want)
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(content)
}

func killWorker(t *testing.T, pid int) {
	t.Helper()
	process, err := os.FindProcess(pid)
	if err != nil {
		t.Fatalf("find worker process %d: %v", pid, err)
	}
	if err := process.Kill(); err != nil {
		t.Fatalf("kill worker process %d: %v", pid, err)
	}
}

func TestDisabledWorkerReportsApplyError(t *testing.T) {
	instance := app.NewApp()
	instance.SetConfig(conf.Config{})
	ctx := app.NewContext(t.Context(), instance)
	manager := NewWorkersManager()
	if err := manager.ApplyWorker(ctx, newTestWorker("disabled", 1, "code")); err == nil {
		t.Fatal("disabled worker was accepted")
	}
	runtime, ok := manager.GetWorkerRuntime(ctx, "disabled")
	if !ok || runtime.GetAttemptedVersion() != 1 || runtime.GetApplyError() != "function features are not enabled" || runtime.GetRunning() {
		t.Fatalf("missing disabled runtime: %v", runtime)
	}
}
