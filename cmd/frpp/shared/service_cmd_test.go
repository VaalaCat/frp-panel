package shared

import (
	"embed"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/VaalaCat/frp-panel/conf"
	"github.com/VaalaCat/frp-panel/defs"
	"github.com/kardianos/service"
	"github.com/stretchr/testify/require"
)

func TestServiceCommandTarget(t *testing.T) {
	for _, tt := range []struct {
		args              []string
		defaultRole, name string
		wantArgs          []string
	}{
		{[]string{"master"}, "", "frpp-master-v02", []string{"master"}},
		{[]string{"agent", "--id", "test"}, "", "frpp-agent-v02", []string{"agent", "--id", "test"}},
		{nil, "agent", "frpp-agent-v02", []string{"agent"}},
		{[]string{"--id", "test"}, "agent", "frpp-agent-v02", []string{"agent", "--id", "test"}},
	} {
		name, args, err := serviceCommandTarget(tt.args, tt.defaultRole)
		require.NoError(t, err)
		require.Equal(t, tt.name, name)
		require.Equal(t, tt.wantArgs, args)
	}
	for _, args := range [][]string{nil, {"--id", "test"}, {"client"}, {"frpp"}} {
		_, _, err := serviceCommandTarget(args, "")
		require.Error(t, err)
	}
	_, _, err := serviceCommandTarget([]string{"master"}, "agent")
	require.Error(t, err, "Agent-only binary cannot install a Master service")
}

func TestServiceCommandsRejectMissingRole(t *testing.T) {
	root := NewRootCmd(NewServiceCommands("")...)
	root.SetArgs([]string{"start"})
	require.ErrorContains(t, root.Execute(), "master or agent")
}

func TestUpgradeRequiresExplicitServiceBeforeDownload(t *testing.T) {
	for _, tt := range []struct {
		name        string
		defaultName string
		flags       []string
		wantRequest bool
	}{
		{name: "combined binary requires a service"},
		{name: "explicit Agent service", flags: []string{"--service-name", "frpp-agent-v02"}, wantRequest: true},
		{name: "binary replacement without restart", flags: []string{"--restart-service=false"}, wantRequest: true},
		{name: "Agent-only default", defaultName: defs.AgentServiceName, wantRequest: true},
		{name: "empty Agent service rejected", defaultName: defs.AgentServiceName, flags: []string{"--service-name", " "}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var requests atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				requests.Add(1)
				w.WriteHeader(http.StatusServiceUnavailable)
			}))
			defer server.Close()
			dir := t.TempDir()
			target := filepath.Join(dir, "frp-panel")
			require.NoError(t, os.WriteFile(target, []byte("installed binary"), 0o755))
			root := BuildCommand(embed.FS{})
			if tt.defaultName != "" {
				root = NewRootCmd(NewUpgradeCmd(conf.Config{}, tt.defaultName))
			}
			args := []string{"upgrade", "--download-url", server.URL, "--http-proxy", server.URL, "--bin", target, "--workdir", dir}
			root.SetArgs(append(args, tt.flags...))
			err := root.Execute()
			if tt.wantRequest {
				require.ErrorContains(t, err, "download failed")
				require.Positive(t, requests.Load())
			} else {
				require.ErrorContains(t, err, "--service-name")
				require.Zero(t, requests.Load())
			}
			installed, err := os.ReadFile(target)
			require.NoError(t, err)
			require.Equal(t, "installed binary", string(installed))
		})
	}
}

type unavailableServiceSystem struct{ err error }

func (s unavailableServiceSystem) String() string    { return "unavailable service manager" }
func (s unavailableServiceSystem) Detect() bool      { return true }
func (s unavailableServiceSystem) Interactive() bool { return true }
func (s unavailableServiceSystem) New(service.Interface, *service.Config) (service.Service, error) {
	return nil, s.err
}

func TestServiceCommandReturnsServiceManagerFailure(t *testing.T) {
	original := service.ChosenSystem()
	t.Cleanup(func() { service.ChooseSystem(original) })
	want := errors.New("service manager unavailable")
	service.ChooseSystem(unavailableServiceSystem{want})
	for _, action := range []string{"install", "uninstall", "start", "stop", "restart"} {
		root := NewRootCmd(NewServiceCommands("")...)
		root.SetArgs([]string{action, "agent"})
		require.ErrorIs(t, root.Execute(), want)
	}
}
