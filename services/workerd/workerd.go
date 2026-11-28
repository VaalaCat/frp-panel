package workerd

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/utils/logger"
)

var _ app.WorkerController = (*workerdController)(nil)

type workerdController struct {
	worker     *pb.Worker
	workerdCwd string
	status     *defs.WorkerStatus
}

func NewWorkerdController(worker *pb.Worker, workerdCwd string) *workerdController {
	return &workerdController{
		worker:     worker,
		workerdCwd: workerdCwd,
	}
}

func (w *workerdController) RunWorker(c *app.Context) {
	execMgr := c.GetApp().GetWorkerExecManager()
	execMgr.RunCmd(
		w.worker.GetWorkerId(), WorkerCWDPath(c, w.worker, w.workerdCwd),
		[]string{ConfigFilePath(c, w.worker, w.workerdCwd)},
	)
}

func (w *workerdController) StopWorker(c *app.Context) {
	execMgr := c.GetApp().GetWorkerExecManager()
	execMgr.ExitCmd(w.worker.GetWorkerId())
}

func (w *workerdController) GetWorkerStatus(c *app.Context) defs.WorkerStatus {
	if w.status == nil {
		return defs.WorkerStatus_Unknown
	}
	return *w.status
}

func (w *workerdController) Init(c *app.Context) error {
	workerCodePath := WorkerCodeRootPath(c, w.worker, w.workerdCwd)

	// 1. 创建工作目录
	if err := os.MkdirAll(workerCodePath, os.ModePerm); err != nil {
		logger.Logger(c).WithError(err).Errorf("create work dir failed, path: [%s]", workerCodePath)
		return err
	}

	// 2. 先生成配置，配置无效时不覆盖已有代码。
	if err := GenCapnpConfig(c, w.workerdCwd, &pb.WorkerList{Workers: []*pb.Worker{w.worker}}); err != nil {
		logger.Logger(c).WithError(err).Errorf("gen worker capnp config failed, workerId: [%s]", w.worker.GetWorkerId())
		return err
	}

	if err := WriteWorkerCodeToFile(c, w.worker, w.workerdCwd); err != nil {
		logger.Logger(c).WithError(err).Errorf("write worker code failed, workerId: [%s]", w.worker.GetWorkerId())
		return err
	}

	logger.Logger(c).Infof("init worker success, workerId: [%s], code path: [%s]", w.worker.GetWorkerId(), workerCodePath)

	return nil
}

func (w *workerdController) GarbageCollect() {
	ctx := context.Background()

	pathToRemove := WorkerCWDPath(ctx, w.worker, w.workerdCwd)
	workerRoot := filepath.Join(w.workerdCwd, defs.WorkerInfoPath)
	relativePath, err := filepath.Rel(workerRoot, pathToRemove)
	// 只允许删除当前 workerd 工作目录下的单个 Worker 目录。
	if err != nil || relativePath == "." || relativePath == ".." || filepath.IsAbs(relativePath) || strings.HasPrefix(relativePath, ".."+string(os.PathSeparator)) {
		logger.Logger(ctx).Errorf("path outside workerd directory, do not remove path: [%s]", pathToRemove)
		return
	}

	if err := os.RemoveAll(pathToRemove); err != nil {
		logger.Logger(ctx).WithError(err).Errorf("remove path failed, path: [%s]", pathToRemove)
	}
}
