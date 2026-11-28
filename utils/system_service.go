package utils

import (
	"context"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"

	"github.com/VaalaCat/frp-panel/utils/logger"
	"github.com/kardianos/service"
)

type SystemService struct {
	run func()
	service.Service
}

func (ss *SystemService) Start(s service.Service) error {
	go ss.iRun()
	return nil
}

func (ss *SystemService) Stop(s service.Service) error { return nil }

func (ss *SystemService) iRun() {
	defer func() {
		if service.Interactive() {
			ss.Stop(ss.Service)
		} else {
			ss.Service.Stop()
		}
	}()
	ss.run()
}

func CreateSystemService(svcName string, args []string, run func()) (service.Service, error) {
	return CreateSystemServiceWithOptions(svcName, args, run, nil)
}

func CreateSystemServiceWithOptions(svcName string, args []string, run func(), options service.KeyValue) (service.Service, error) {
	return createSystemService(svcName, args, &SystemService{run: run}, options)
}

// CreateSystemServiceWithLifecycle 将启动和停止交给调用方，由原生服务管理器传播错误。
func CreateSystemServiceWithLifecycle(name string, args []string, program service.Interface) (service.Service, error) {
	return createSystemService(name, args, program, nil)
}

func createSystemService(svcName string, args []string, program service.Interface, options service.KeyValue) (service.Service, error) {
	currentPath, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("get current path failed, err: %w", err)
	}

	svcConfig := &service.Config{
		Name:             svcName,
		DisplayName:      svcName,
		Description:      "this is frp-panel service, developed by [VaalaCat] - https://github.com/VaalaCat/frp-panel",
		Arguments:        args,
		WorkingDirectory: path.Dir(currentPath),
		Option:           options,
	}

	s, err := service.New(program, svcConfig)
	if err != nil {
		return nil, fmt.Errorf("service New failed, err: %w", err)
	}
	return s, nil
}

func ControlSystemService(svcName string, args []string, action string, run func()) error {
	return ControlSystemServiceWithOptions(svcName, args, action, run, nil)
}

func ControlSystemServiceWithOptions(svcName string, args []string, action string, run func(), options service.KeyValue) error {
	ctx := context.Background()

	logger.Logger(ctx).Info("try to ", action, " service, args:", args)
	s, err := CreateSystemServiceWithOptions(svcName, args, run, options)
	if err != nil {
		logger.Logger(ctx).WithError(err).Error("create service controller failed")
		return err
	}

	if err := service.Control(s, action); err != nil {
		logger.Logger(ctx).WithError(err).Errorf("controller %v service failed", action)
		return err
	}
	logger.Logger(ctx).Infof("controller %v service success", action)
	return nil
}

func InstallToSystemPath(installPath string) error {
	currentPath, err := os.Executable()
	if err != nil {
		return err
	}

	targetPath := path.Join(installPath, filepath.Base(currentPath))

	src, err := os.Open(currentPath)
	if err != nil {
		return err
	}
	defer src.Close()

	dst, err := os.Create(targetPath)
	if err != nil {
		return err
	}
	defer dst.Close()

	_, err = io.Copy(dst, src)
	if err != nil {
		return err
	}

	err = os.Chmod(targetPath, 0755)
	if err != nil {
		return err
	}

	return nil
}
