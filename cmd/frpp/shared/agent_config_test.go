package shared

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/VaalaCat/frp-panel/conf"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/require"
	"go.uber.org/fx"
)

func TestAgentConfigOverridesOnlyExplicitFlags(t *testing.T) {
	cfg := conf.Config{}
	cfg.Agent.ID, cfg.Agent.Secret = "env-agent", "env-secret"
	cfg.Agent.RPCURL, cfg.Agent.APIURL = "grpc://agent-master:9001", "http://agent-master:9000"
	cmd := NewAgentCmd(cfg)
	require.NoError(t, cmd.ParseFlags([]string{"--id", "flag-agent"}))
	args, err := GetCommonArgs(cmd)
	require.NoError(t, err)
	got, err := prepareAgentConfig(context.Background(), cfg, args)
	require.NoError(t, err)
	require.Equal(t, "flag-agent", got.Agent.ID)
	require.Equal(t, "env-secret", got.Agent.Secret)
	require.Equal(t, "grpc://agent-master:9001", got.Agent.RPCURL)
	require.Equal(t, "http://agent-master:9000", got.Agent.APIURL)

	require.NoError(t, cmd.ParseFlags([]string{"--rpc-url", "wss://flag-master", "--api-url", "https://flag-master"}))
	args, err = GetCommonArgs(cmd)
	require.NoError(t, err)
	got, err = prepareAgentConfig(context.Background(), cfg, args)
	require.NoError(t, err)
	require.Equal(t, "wss://flag-master", got.Agent.RPCURL)
	require.Equal(t, "https://flag-master", got.Agent.APIURL)
}

func TestCommonArgsExplicitFlags(t *testing.T) {
	cmd := NewAgentCmd(conf.Config{})
	require.NoError(t, cmd.ParseFlags([]string{"--id="}))
	args, err := GetCommonArgs(cmd)
	require.NoError(t, err)
	require.NotNil(t, args.ID)
	require.Empty(t, *args.ID)
	require.Nil(t, args.Secret)

	invalid := &cobra.Command{}
	invalid.Flags().Int("id", 0, "")
	require.NoError(t, invalid.ParseFlags([]string{"--id=1"}))
	_, err = GetCommonArgs(invalid)
	require.Error(t, err)
}

func TestAgentConfigUsesMasterDefaultsWithoutClientFallback(t *testing.T) {
	cfg := conf.Config{}
	cfg.Agent.ID, cfg.Agent.Secret = "agent", "secret"
	cfg.Master.RPCHost, cfg.Master.RPCPort = "::1", 9001
	cfg.Master.APIScheme, cfg.Master.APIHost, cfg.Master.APIPort = "http", "::1", 9000
	got, err := prepareAgentConfig(context.Background(), cfg, CommonArgs{})
	require.NoError(t, err)
	require.Equal(t, "grpc://[::1]:9001", got.Agent.RPCURL)
	require.Equal(t, "http://[::1]:9000", got.Agent.APIURL)
}

func TestAgentWorkerProvidersRemainAvailableWhenFunctionsDisabled(t *testing.T) {
	instance := app.NewApp()
	cfg := conf.Config{}
	cfg.Agent.Features.EnableFunctions = false
	cfg.Agent.Worker.WorkerdBinaryPath = filepath.Join(t.TempDir(), "workerd")
	cfg.Agent.Worker.WorkerdWorkDir = t.TempDir()
	instance.SetConfig(cfg)
	lifecycle := &agentTestLifecycle{}

	execManager, err := NewWorkerExecManager(cfg, instance)
	require.NoError(t, err)
	require.NotNil(t, execManager)
	require.Same(t, execManager, instance.GetWorkerExecManager())
	workersManager := NewWorkersManager(lifecycle, execManager, instance)
	require.NotNil(t, workersManager)
	require.Same(t, workersManager, instance.GetWorkersManager())

}

func TestAgentConfigRejectsMissingCredentialsAndInvalidURLs(t *testing.T) {
	t.Setenv("AGENT_STATE_FILE", filepath.Join(t.TempDir(), "agent.json"))
	t.Setenv("FRPP_TOKEN", "")
	for _, args := range [][]string{
		{}, {"--id", "agent"},
		{"--id", "agent", "--secret", "secret", "--rpc-url", "bad://host", "--api-url", "http://host"},
		{"--id", "agent", "--secret", "secret", "--rpc-url", "grpc://host", "--api-url", "file:///tmp/cert"},
		{"--id", "agent", "--secret", "secret", "--rpc-url", "grpc://host", "--api-url", "https://user:secret@host"},
		{"--id", "agent", "--secret", "secret", "--rpc-url", "grpc://host", "--api-url", "https://host:65536"},
		{"--id=", "--secret", "secret"}, {"--id", "agent", "--secret="},
	} {
		cfg := conf.Config{}
		cfg.Agent.RPCURL, cfg.Agent.APIURL = "grpc://master:9001", "http://master:9000"
		if len(args) > 0 && (args[0] == "--id=" || args[len(args)-1] == "--secret=") {
			cfg.Agent.ID, cfg.Agent.Secret = "configured-agent", "configured-secret"
		}
		cmd := NewAgentCmd(cfg)
		require.NoError(t, cmd.ParseFlags(args))
		commonArgs, err := GetCommonArgs(cmd)
		require.NoError(t, err)
		_, err = prepareAgentConfig(context.Background(), cfg, commonArgs)
		require.Error(t, err)
	}
}

func TestAgentInfersWebSocketRPCAndHonorsTLSFlags(t *testing.T) {
	for api, rpc := range map[string]string{
		"https://panel.example/prefix///": "wss://panel.example/prefix/api/v2/wsgrpc",
		"http://panel.example:8080/":      "ws://panel.example:8080/api/v2/wsgrpc",
	} {
		cfg := conf.Config{}
		cfg.Agent.TLSRPC = true
		cfg.Agent.APIURL = api
		cmd := NewAgentCmd(cfg)
		require.NoError(t, cmd.ParseFlags([]string{"--id", "node", "--secret", "secret", "--tls-rpc=false", "--tls-insecure-skip-verify"}))
		args, err := GetCommonArgs(cmd)
		require.NoError(t, err)
		got, err := prepareAgentConfig(context.Background(), cfg, args)
		require.NoError(t, err)
		require.Equal(t, rpc, got.Agent.RPCURL)
		require.False(t, got.Agent.TLSRPC)
		require.True(t, got.Agent.TLSInsecureSkipVerify)
	}
}

func TestNodeLogHookDefersOpeningUnusableDirectory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "not-a-directory")
	require.NoError(t, os.WriteFile(path, nil, 0600))
	cfg := conf.Config{}
	cfg.Agent.ID = "node"
	cfg.Logger.HistoryDir = path
	hook, err := NewLogHookManager(struct {
		fx.In
		Cfg conf.Config `name:"originConfig"`
	}{Cfg: cfg})
	require.NoError(t, err)
	require.Error(t, hook.OpenHistory())
}
