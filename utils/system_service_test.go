package utils

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"text/template"
	"time"

	"github.com/kardianos/service"
	"github.com/stretchr/testify/require"
)

type managedServiceFixture struct {
	service.Service
	platform  string
	status    service.Status
	statusErr error
	stopErr   error
	startErr  error
	calls     []string
}

func (s *managedServiceFixture) Platform() string                { return s.platform }
func (s *managedServiceFixture) String() string                  { return "test service" }
func (s *managedServiceFixture) Status() (service.Status, error) { return s.status, s.statusErr }
func (s *managedServiceFixture) Install() error {
	s.calls = append(s.calls, "install")
	s.status, s.statusErr = service.StatusStopped, nil
	return nil
}
func (s *managedServiceFixture) Uninstall() error {
	s.calls = append(s.calls, "uninstall")
	s.status, s.statusErr = service.StatusUnknown, service.ErrNotInstalled
	return nil
}
func (s *managedServiceFixture) Stop() error {
	s.calls = append(s.calls, "stop")
	return s.stopErr
}
func (s *managedServiceFixture) Start() error {
	s.calls = append(s.calls, "start")
	return s.startErr
}

func TestManagedServiceInstallAndUninstall(t *testing.T) {
	s := &managedServiceFixture{status: service.StatusUnknown, statusErr: service.ErrNotInstalled}
	wait := func(time.Duration) { t.Fatal("install and uninstall should never wait for startup") }
	require.NoError(t, manageSystemService(s, "frpp-test", "install", wait))
	s.stopErr = errors.New("not running")
	require.NoError(t, manageSystemService(s, "frpp-test", "install", wait))
	require.NoError(t, manageSystemService(s, "frpp-test", "uninstall", wait))
	require.NoError(t, manageSystemService(s, "frpp-test", "uninstall", wait))
	require.Equal(t, []string{"install", "stop", "uninstall", "install", "stop", "uninstall"}, s.calls)
}

func TestManagedServiceStartChecksRunning(t *testing.T) {
	s := &managedServiceFixture{status: service.StatusRunning, startErr: errors.New("already running")}
	waited := 0
	wait := func(duration time.Duration) {
		require.Equal(t, time.Second, duration)
		waited++
	}
	require.NoError(t, manageSystemService(s, "frpp-test", "start", wait))
	s.startErr, s.status = nil, service.StatusStopped
	require.ErrorContains(t, manageSystemService(s, "frpp-test", "start", wait), "frpp-test is not running")
	require.Equal(t, 2, waited)
}

func TestManagedSystemdReportsOnlyRunningSubstate(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("systemd")
	}
	dir := t.TempDir()
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	script := "#!/bin/sh\ncase \"$1\" in\nshow) printf '%s\\n' \"$FRPP_TEST_SYSTEMD_STATE\";;\ndaemon-reload) printf 'reload\\n' >> \"$FRPP_TEST_SYSTEMD_ACTIONS\";;\n*) exit 1;;\nesac\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "systemctl"), []byte(script), 0700))
	s := &managedServiceFixture{platform: "linux-systemd", status: service.StatusRunning}
	wait := func(time.Duration) {}
	t.Setenv("FRPP_TEST_SYSTEMD_STATE", "ActiveState=activating\nSubState=auto-restart")
	require.ErrorContains(t, manageSystemService(s, "frpp-test", "start", wait), "sudo journalctl -u frpp-test -n 50 --no-pager")
	t.Setenv("FRPP_TEST_SYSTEMD_STATE", "ActiveState=active\nSubState=exited")
	require.Error(t, manageSystemService(s, "frpp-test", "start", wait))
	t.Setenv("FRPP_TEST_SYSTEMD_STATE", "ActiveState=active\nSubState=running")
	require.NoError(t, manageSystemService(s, "frpp-test", "start", wait))

	actions := filepath.Join(dir, "actions")
	t.Setenv("FRPP_TEST_SYSTEMD_ACTIONS", actions)
	s.status, s.statusErr = service.StatusUnknown, errors.New("service in failed state")
	t.Setenv("FRPP_TEST_SYSTEMD_STATE", "LoadState=loaded")
	require.NoError(t, manageSystemService(s, "frpp-test", "install", wait))
	require.NoError(t, manageSystemService(s, "frpp-test", "uninstall", wait))
	data, err := os.ReadFile(actions)
	require.NoError(t, err)
	require.Equal(t, "reload\nreload\n", string(data))
	require.Equal(t, []string{"start", "start", "start", "stop", "uninstall", "install", "stop", "uninstall"}, s.calls)

	s.statusErr = errors.New("systemctl is-active failed")
	t.Setenv("FRPP_TEST_SYSTEMD_STATE", "LoadState=not-found")
	require.NoError(t, manageSystemService(s, "frpp-test", "install", wait))
	require.Equal(t, "install", s.calls[len(s.calls)-1])
}

func TestManagedSystemdTemplateRendersService(t *testing.T) {
	identity := func(s string) string { return s }
	tmpl, err := template.New("service").Funcs(template.FuncMap{"cmd": identity, "cmdEscape": identity}).Parse(managedSystemdScript)
	require.NoError(t, err)
	var out bytes.Buffer
	require.NoError(t, tmpl.Execute(&out, map[string]interface{}{
		"Description": "Test", "Path": "/bin/frp-panel", "Arguments": []string{"agent", "--env-file", "/etc/frpp-v02/agent.env"},
		"WorkingDirectory": "/bin", "LimitNOFILE": -1, "Restart": "always",
	}))
	for _, line := range []string{"RestartSec=5", "Restart=always", "ConditionFileIsExecutable=/bin/frp-panel",
		"ExecStart=/bin/frp-panel agent --env-file /etc/frpp-v02/agent.env", "WorkingDirectory=/bin", "WantedBy=multi-user.target"} {
		require.Contains(t, out.String(), line)
	}
}

func TestManagedSysVFirstInstallDoesNotQueryServiceStatus(t *testing.T) {
	s := &managedServiceFixture{
		platform: "unix-systemv", status: service.StatusUnknown, statusErr: errors.New("exit status 1"),
	}
	name := "frpp-test-" + filepath.Base(t.TempDir())
	require.NoError(t, manageSystemService(s, name, "install", func(time.Duration) {}))
	require.Equal(t, []string{"install"}, s.calls)
}
