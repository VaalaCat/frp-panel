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
	"github.com/joho/godotenv"
	"github.com/kardianos/service"
	"github.com/spf13/cobra"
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
	envFile := filepath.Join(t.TempDir(), "agent.env")
	require.NoError(t, os.WriteFile(envFile, []byte("AGENT_ID=agent\nAGENT_SECRET=secret\n"), 0600))
	for _, action := range []string{"install", "uninstall", "start", "stop", "restart"} {
		root := NewRootCmd(NewServiceCommands("")...)
		args := []string{action, "agent"}
		if action == "install" {
			args = append(args, "--env-file", envFile)
		}
		root.SetArgs(args)
		require.ErrorIs(t, root.Execute(), want)
	}
}

func TestAgentInstallWritesOnlyValidatedConfiguration(t *testing.T) {
	for _, key := range []string{"AGENT_ID", "AGENT_SECRET", "AGENT_API_URL", "AGENT_RPC_URL", "AGENT_TLS_RPC", "AGENT_TLS_INSECURE_SKIP_VERIFY", "AGENT_FEATURES_ENABLE_REMOTE_SHELL", "LOGGER_HISTORY_DIR"} {
		t.Setenv(key, "")
		require.NoError(t, os.Unsetenv(key))
	}
	dir := t.TempDir()
	t.Chdir(dir)
	path := filepath.Join(dir, "private", "agent.env")
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0700))
	old := []byte("AGENT_ID=old-agent\nAGENT_SECRET=old-secret\nAGENT_FEATURES_ENABLE_REMOTE_SHELL=false\nLOGGER_HISTORY_DIR=/var/log/custom\n")
	require.NoError(t, os.WriteFile(path, old, 0644))
	args := []string{"agent", "--env-file", "private/agent.env", "--id", "001", "--secret", "005", "--api-url"}
	_, err := prepareInstallArgs(t, append(args, "https://invalid.example?token=x"))
	require.Error(t, err)
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, old, data)

	serviceArgs, err := prepareInstallArgs(t, append(args, "https://panel.example/team///",
		"--tls-rpc=false", "--tls-insecure-skip-verify"))
	require.NoError(t, err)
	require.Equal(t, []string{"agent", "--env-file", path}, serviceArgs)
	data, err = os.ReadFile(path)
	require.NoError(t, err)
	values, err := godotenv.Unmarshal(string(data))
	require.NoError(t, err)
	require.Equal(t, map[string]string{
		"AGENT_ID": "001", "AGENT_SECRET": "005",
		"AGENT_API_URL": "https://panel.example/team///",
		"AGENT_RPC_URL": "wss://panel.example/team/api/v2/wsgrpc",
		"AGENT_TLS_RPC": "false", "AGENT_TLS_INSECURE_SKIP_VERIFY": "true",
		"AGENT_FEATURES_ENABLE_REMOTE_SHELL": "false", "LOGGER_HISTORY_DIR": "/var/log/custom",
	}, values)
	info, err := os.Stat(path)
	require.NoError(t, err)
	if os.PathSeparator == '/' {
		require.Equal(t, os.FileMode(0600), info.Mode().Perm())
	}
	files, err := os.ReadDir(filepath.Dir(path))
	require.NoError(t, err)
	require.Len(t, files, 1)
}

func TestServiceInstallReusesExplicitSource(t *testing.T) {
	path := filepath.Join(t.TempDir(), "service.env")
	data := []byte("# preserved comment\nAGENT_ID=agent\nAGENT_SECRET=secret\nAGENT_API_URL=https://panel.example\n")
	for _, key := range []string{"AGENT_ID", "AGENT_SECRET", "AGENT_API_URL"} {
		t.Setenv(key, "")
		require.NoError(t, os.Unsetenv(key))
	}
	require.NoError(t, os.WriteFile(path, data, 0644))
	for _, role := range []string{"agent", "master"} {
		got, err := prepareInstallArgs(t, []string{role, "--env-file", path})
		require.NoError(t, err)
		require.Equal(t, []string{role, "--env-file", path}, got)
		gotData, err := os.ReadFile(path)
		require.NoError(t, err)
		require.Equal(t, data, gotData)
		if role == "agent" && os.PathSeparator == '/' {
			info, err := os.Stat(path)
			require.NoError(t, err)
			require.Equal(t, os.FileMode(0600), info.Mode().Perm())
		}
	}
	_, err := prepareInstallArgs(t, []string{"agent", "--env-file", path + ".missing"})
	require.ErrorContains(t, err, "env file")
}

func TestExplicitEnvFileIsParsedBeforeAgentConfiguration(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("AGENT_TLS_RPC", "")
	require.NoError(t, os.Unsetenv("AGENT_TLS_RPC"))
	require.NoError(t, os.WriteFile(".env", []byte("AGENT_TLS_RPC=invalid\n"), 0600))
	path := filepath.Join(dir, "explicit.env")
	require.NoError(t, os.WriteFile(path, nil, 0600))
	for _, build := range []func() *cobra.Command{
		func() *cobra.Command { return BuildCommand(embed.FS{}) },
		BuildAgentCommand,
	} {
		root := build()
		root.SetArgs([]string{"version", "--env-file", path})
		require.NoError(t, root.Execute())
		root = build()
		root.SetArgs([]string{"version", "--env-file", path + ".missing"})
		require.ErrorContains(t, root.Execute(), "env file")
	}
}

func prepareInstallArgs(t *testing.T, args []string) ([]string, error) {
	t.Helper()
	cmd := newInstallCommand("")
	require.NoError(t, cmd.ParseFlags(args))
	return prepareServiceInstall(cmd, cmd.Flags().Arg(0))
}

func TestInstallAcceptsEnvFileBeforeItsCommand(t *testing.T) {
	original := service.ChosenSystem()
	t.Cleanup(func() { service.ChooseSystem(original) })
	want := errors.New("service manager unavailable")
	service.ChooseSystem(unavailableServiceSystem{want})
	path := filepath.Join(t.TempDir(), "agent.env")
	require.NoError(t, os.WriteFile(path, []byte("AGENT_ID=agent\nAGENT_SECRET=secret\n"), 0600))
	root := BuildCommand(embed.FS{})
	root.SetArgs([]string{"--env-file", path, "install", "agent"})
	require.ErrorIs(t, root.Execute(), want)
}

func TestAgentInstallRejectsInvalidExistingConfigBeforeServiceControl(t *testing.T) {
	original := service.ChosenSystem()
	t.Cleanup(func() { service.ChooseSystem(original) })
	managerErr := errors.New("service manager invoked")
	service.ChooseSystem(unavailableServiceSystem{managerErr})

	for _, test := range []struct {
		name, contents, want string
	}{
		{"empty", "", "agent id and secret are required"},
		{"partial credentials", "AGENT_ID=agent\n", "agent id and secret are required"},
		{"invalid API URL", "AGENT_ID=agent\nAGENT_SECRET=secret\nAGENT_API_URL=ftp://panel.example\n", "invalid agent API URL"},
		{"invalid RPC URL", "AGENT_ID=agent\nAGENT_SECRET=secret\nAGENT_RPC_URL=panel.example:443\n", "invalid agent RPC URL"},
	} {
		t.Run(test.name, func(t *testing.T) {
			unsetAgentInstallEnv(t)
			t.Setenv("FRPP_TOKEN", "must-not-be-used-during-install")
			path := filepath.Join(t.TempDir(), "agent.env")
			require.NoError(t, os.WriteFile(path, []byte(test.contents), 0600))
			root := BuildCommand(embed.FS{})
			root.SetArgs([]string{"install", "agent", "--env-file", path})
			err := root.Execute()
			require.ErrorContains(t, err, test.want)
			require.NotErrorIs(t, err, managerErr)
			data, err := os.ReadFile(path)
			require.NoError(t, err)
			require.Equal(t, test.contents, string(data))
		})
	}
}

func TestAgentInstallReusesConfigWithSavedIdentity(t *testing.T) {
	unsetAgentInstallEnv(t)
	dir := t.TempDir()
	state := filepath.Join(dir, "agent.json")
	require.NoError(t, os.WriteFile(state, []byte(`{"agent_id":"agent","secret":"secret","api_url":"https://panel.example","rpc_url":"wss://panel.example/api/v2/wsgrpc","tls_rpc":true,"tls_insecure_skip_verify":false}`), 0600))
	path := filepath.Join(dir, "agent.env")
	data, err := godotenv.Marshal(map[string]string{"AGENT_STATE_FILE": state})
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, []byte(data), 0600))
	args := []string{"agent", "--env-file", path}
	got, err := prepareInstallArgs(t, args)
	require.NoError(t, err)
	require.Equal(t, args, got)
	require.NoError(t, os.Remove(state))
	_, err = prepareInstallArgs(t, args)
	require.ErrorContains(t, err, "agent id and secret are required")
}

func unsetAgentInstallEnv(t *testing.T) {
	t.Helper()
	for _, key := range []string{"AGENT_ID", "AGENT_SECRET", "AGENT_API_URL", "AGENT_RPC_URL", "AGENT_STATE_FILE"} {
		t.Setenv(key, "")
		require.NoError(t, os.Unsetenv(key))
	}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
}

func TestAgentInstallUpdatesExistingIdentityAndKeepsSettings(t *testing.T) {
	unsetAgentInstallEnv(t)
	dir := t.TempDir()
	envPath := filepath.Join(dir, "agent.env")
	statePath := filepath.Join(dir, "agent.json")
	require.NoError(t, os.WriteFile(statePath, []byte(`{"agent_id":"saved","secret":"saved-secret","api_url":"https://panel.example","rpc_url":"wss://panel.example/api/v2/wsgrpc","tls_rpc":true,"tls_insecure_skip_verify":false}`), 0600))
	old := "AGENT_ID=agent\nAGENT_SECRET=previous\nAGENT_API_URL=https://panel.example\nAGENT_FEATURES_ENABLE_REMOTE_SHELL=false\n"
	for _, flag := range [][]string{{"--secret", "rotated"}, {"--state-file", statePath}} {
		require.NoError(t, os.WriteFile(envPath, []byte(old), 0600))
		_, err := prepareInstallArgs(t, append([]string{"agent", "--env-file", envPath}, flag...))
		require.NoError(t, err)
		got, err := godotenv.Read(envPath)
		require.NoError(t, err)
		require.Equal(t, "false", got["AGENT_FEATURES_ENABLE_REMOTE_SHELL"])
		if flag[0] == "--secret" {
			require.Equal(t, "rotated", got["AGENT_SECRET"])
			require.Equal(t, "agent", got["AGENT_ID"])
		} else {
			require.Equal(t, statePath, got["AGENT_STATE_FILE"])
			require.NotContains(t, got, "AGENT_ID")
			require.NotContains(t, got, "AGENT_SECRET")
			require.NotContains(t, got, "AGENT_API_URL")
		}
	}
}

func TestAgentInstallRejectsInvalidPreservedSettingBeforeServiceControl(t *testing.T) {
	unsetAgentInstallEnv(t)
	t.Setenv("AGENT_FEATURES_ENABLE_REMOTE_SHELL", "")
	require.NoError(t, os.Unsetenv("AGENT_FEATURES_ENABLE_REMOTE_SHELL"))
	path := filepath.Join(t.TempDir(), "agent.env")
	old := "AGENT_FEATURES_ENABLE_REMOTE_SHELL=invalid\n"
	require.NoError(t, os.WriteFile(path, []byte(old), 0600))
	original := service.ChosenSystem()
	t.Cleanup(func() { service.ChooseSystem(original) })
	managerErr := errors.New("service manager invoked")
	service.ChooseSystem(unavailableServiceSystem{managerErr})
	root := BuildCommand(embed.FS{})
	root.SetArgs([]string{"install", "agent", "--env-file", path, "--id", "agent", "--secret", "secret"})
	err := root.Execute()
	require.ErrorContains(t, err, "AGENT_FEATURES_ENABLE_REMOTE_SHELL")
	require.NotErrorIs(t, err, managerErr)
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, old, string(data))
}

func TestAgentInstallResetsTLSWhenSwitchingFromHTTPToHTTPS(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agent.env")
	base := []string{"agent", "--env-file", path, "--id", "agent", "--secret", "secret"}
	_, err := prepareInstallArgs(t, append(base, "--api-url", "http://panel.example:9881",
		"--rpc-url", "grpc://panel.example:9882", "--tls-rpc", "--tls-insecure-skip-verify"))
	require.NoError(t, err)
	_, err = prepareInstallArgs(t, []string{"agent", "--env-file", path, "--secret", "rotated"})
	require.NoError(t, err)
	values, err := godotenv.Read(path)
	require.NoError(t, err)
	require.Equal(t, "true", values["AGENT_TLS_INSECURE_SKIP_VERIFY"])

	_, err = prepareInstallArgs(t, append(base, "--api-url", "https://panel.example"))
	require.NoError(t, err)
	values, err = godotenv.Read(path)
	require.NoError(t, err)
	require.Equal(t, "wss://panel.example/api/v2/wsgrpc", values["AGENT_RPC_URL"])
	require.Equal(t, "false", values["AGENT_TLS_INSECURE_SKIP_VERIFY"])
	require.Equal(t, "true", values["AGENT_TLS_RPC"])
	cfg, err := conf.DecodeConfig(func(key string) (string, bool) {
		value, ok := values[key]
		return value, ok
	})
	require.NoError(t, err)
	require.False(t, cfg.Agent.TLSInsecureSkipVerify)
}

func TestAgentInstallValidatesMergedFileWithoutProcessEnvironment(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agent.env")
	args := []string{"agent", "--env-file", path}
	t.Setenv("AGENT_SECRET", "process-secret")
	old := "AGENT_ID=agent\nAGENT_API_URL=https://panel.example\n"
	require.NoError(t, os.WriteFile(path, []byte(old), 0600))
	_, err := prepareInstallArgs(t, args)
	require.ErrorContains(t, err, "agent id and secret are required")
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, old, string(data))

	t.Setenv("AGENT_TLS_RPC", "invalid-process-value")
	require.NoError(t, os.WriteFile(path, []byte(old+"AGENT_SECRET=file-secret\nAGENT_TLS_RPC=invalid\n"), 0600))
	_, err = prepareInstallArgs(t, append(args, "--tls-rpc=true"))
	require.NoError(t, err)
	values, err := godotenv.Read(path)
	require.NoError(t, err)
	require.Equal(t, "file-secret", values["AGENT_SECRET"])
	require.Equal(t, "true", values["AGENT_TLS_RPC"])
}
