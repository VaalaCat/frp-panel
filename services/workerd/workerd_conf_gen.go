package workerd

import (
	"bytes"
	"errors"
	"html/template"
	"path/filepath"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/utils"
	"github.com/samber/lo"
)

func BuildCapfile(workers []*pb.Worker) map[string]string {
	if len(workers) == 0 {
		return map[string]string{}
	}

	results := map[string]string{}
	for _, worker := range workers {
		content, err := buildWorkerCapfile(worker)
		if err != nil {
			panic(err)
		}
		results[worker.GetWorkerId()] = content
	}
	return results
}

func buildWorkerCapfile(worker *pb.Worker) (string, error) {
	tmpWorker := &pb.Worker{
		WorkerId:  lo.ToPtr(SafeWorkerID(worker.GetWorkerId())),
		UserId:    lo.ToPtr(worker.GetUserId()),
		CodeEntry: lo.ToPtr(worker.GetCodeEntry()),
		Socket: &pb.Socket{
			Name:    lo.ToPtr(worker.GetWorkerId()),
			Address: lo.ToPtr(worker.GetSocket().GetAddress()),
		},
		ConfigTemplate: lo.ToPtr(worker.GetConfigTemplate()),
	}

	workerTemplate := tmpWorker.GetConfigTemplate()
	if workerTemplate == "" {
		workerTemplate = defs.DefaultConfigTemplate
	}
	capTemplate, err := template.New("capfile").Parse(workerTemplate)
	if err != nil {
		return "", err
	}
	writer := new(bytes.Buffer)
	if err := capTemplate.Execute(writer, tmpWorker); err != nil {
		return "", err
	}
	return writer.String(), nil
}

func GenWorkerConfig(worker *pb.Worker, dir string) error {
	if worker == nil || worker.GetWorkerId() == "" {
		return errors.New("error worker")
	}
	fileMap := BuildCapfile([]*pb.Worker{worker})

	fileContent, ok := fileMap[worker.GetWorkerId()]
	if !ok {
		return errors.New("BuildCapfile error")
	}

	return utils.WriteFile(
		filepath.Join(
			dir, defs.WorkerInfoPath,
			worker.GetWorkerId(), defs.CapFileName,
		), fileContent)
}
