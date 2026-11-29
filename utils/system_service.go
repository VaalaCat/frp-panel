package utils

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"time"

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
		WorkingDirectory: filepath.Dir(currentPath),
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

	logger.Logger(ctx).Infof("try to %s service %s", action, svcName)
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

// ManageSystemService 管理长期运行的 Master 和 Agent 服务。
func ManageSystemService(name string, args []string, action string) error {
	// 1. 系统服务使用项目的 systemd 模板，其他平台使用依赖库默认配置。
	options := service.KeyValue{"SystemdScript": managedSystemdScript}
	s, err := CreateSystemServiceWithOptions(name, args, func() {}, options)
	if err != nil {
		return err
	}

	// 2. 更新或删除注册前先停止，启动后确认进程仍在运行。
	if err := manageSystemService(s, name, action, time.Sleep); err != nil {
		return err
	}
	logger.Logger(context.Background()).Infof("controller %s service success", action)
	return nil
}

func manageSystemService(s service.Service, name, action string, wait func(time.Duration)) error {
	switch action {
	case "install", "uninstall":
		installed, err := systemServiceInstalled(s, name)
		if err != nil {
			return err
		}
		if installed {
			if err := s.Stop(); err != nil {
				running, statusErr := systemServiceRunning(s, name)
				if statusErr != nil || running {
					return fmt.Errorf("stop service %s: %w", name, err)
				}
			}
			if err := service.Control(s, "uninstall"); err != nil {
				return err
			}
			if s.Platform() == "linux-systemd" {
				if out, err := exec.Command("systemctl", "daemon-reload").CombinedOutput(); err != nil {
					return fmt.Errorf("reload systemd: %w: %s", err, strings.TrimSpace(string(out)))
				}
			}
		}
		if action == "install" {
			// kardianos 的 systemd Install 会启用 unit 并执行 daemon-reload。
			return service.Control(s, "install")
		}
		return nil
	case "start":
		if err := s.Start(); err != nil {
			running, statusErr := systemServiceRunning(s, name)
			if statusErr != nil || !running {
				return systemServiceStartError(s, name, err)
			}
		}
		wait(time.Second)
		running, err := systemServiceRunning(s, name)
		if err != nil || !running {
			return systemServiceStartError(s, name, err)
		}
		return nil
	default:
		return service.Control(s, action)
	}
}

func systemServiceInstalled(s service.Service, name string) (bool, error) {
	switch s.Platform() {
	case "unix-systemv":
		_, err := os.Stat(filepath.Join("/etc/init.d", name))
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return err == nil, err
	case "linux-systemd":
		_, err := os.Stat(filepath.Join("/etc/systemd/system", name+".service"))
		if err == nil {
			return true, nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return false, err
		}
	}
	status, err := s.Status()
	if errors.Is(err, service.ErrNotInstalled) {
		return false, nil
	}
	if err != nil && s.Platform() == "linux-systemd" {
		out, showErr := exec.Command("systemctl", "show", name+".service", "-p", "LoadState").Output()
		if showErr == nil {
			switch strings.TrimSpace(string(out)) {
			case "LoadState=loaded":
				return true, nil
			case "LoadState=not-found":
				return false, nil
			}
		}
	}
	return status == service.StatusRunning || status == service.StatusStopped, err
}

func systemServiceRunning(s service.Service, name string) (bool, error) {
	if s.Platform() != "linux-systemd" {
		status, err := s.Status()
		if errors.Is(err, service.ErrNotInstalled) {
			return false, nil
		}
		return status == service.StatusRunning, err
	}
	out, err := exec.Command("systemctl", "show", name+".service", "-p", "ActiveState,SubState").Output()
	if err != nil {
		return false, err
	}
	active, running := false, false
	for _, line := range strings.Split(string(out), "\n") {
		active = active || line == "ActiveState=active"
		running = running || line == "SubState=running"
	}
	return active && running, nil
}

func systemServiceStartError(s service.Service, name string, cause error) error {
	err := fmt.Errorf("service %s is not running", name)
	if cause != nil {
		err = fmt.Errorf("%w: %w", err, cause)
	}
	if s.Platform() == "linux-systemd" {
		return fmt.Errorf("%w; inspect: sudo journalctl -u %s -n 50 --no-pager", err, name)
	}
	return err
}

// managedSystemdScript 沿用 kardianos v1.2.2 的默认模板，只缩短重启间隔。
const managedSystemdScript = `[Unit]
Description={{.Description}}
ConditionFileIsExecutable={{.Path|cmdEscape}}
{{range $i, $dep := .Dependencies}}
{{$dep}} {{end}}

[Service]
StartLimitInterval=5
StartLimitBurst=10
ExecStart={{.Path|cmdEscape}}{{range .Arguments}} {{.|cmd}}{{end}}
{{if .ChRoot}}RootDirectory={{.ChRoot|cmd}}{{end}}
{{if .WorkingDirectory}}WorkingDirectory={{.WorkingDirectory|cmdEscape}}{{end}}
{{if .UserName}}User={{.UserName}}{{end}}
{{if .ReloadSignal}}ExecReload=/bin/kill -{{.ReloadSignal}} "$MAINPID"{{end}}
{{if .PIDFile}}PIDFile={{.PIDFile|cmd}}{{end}}
{{if and .LogOutput .HasOutputFileSupport -}}
StandardOutput=file:{{.LogDirectory}}/{{.Name}}.out
StandardError=file:{{.LogDirectory}}/{{.Name}}.err
{{- end}}
{{if gt .LimitNOFILE -1 }}LimitNOFILE={{.LimitNOFILE}}{{end}}
{{if .Restart}}Restart={{.Restart}}{{end}}
{{if .SuccessExitStatus}}SuccessExitStatus={{.SuccessExitStatus}}{{end}}
RestartSec=5
EnvironmentFile=-/etc/sysconfig/{{.Name}}

{{range $k, $v := .EnvVars -}}
Environment={{$k}}={{$v}}
{{end -}}

[Install]
WantedBy=multi-user.target
`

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
