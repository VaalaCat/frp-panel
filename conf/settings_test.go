package conf

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/ilyakaznacheev/cleanenv"
	"github.com/stretchr/testify/require"
)

func TestAgentConnectionEnvironment(t *testing.T) {
	t.Setenv("AGENT_RPC_URL", "wss://agent-master")
	t.Setenv("AGENT_API_URL", "https://agent-master")
	t.Setenv("CLIENT_RPC_URL", "grpc://legacy-master:9001")
	t.Setenv("CLIENT_API_URL", "http://legacy-master:9000")
	t.Setenv("CLIENT_TLS_RPC", "false")
	t.Setenv("CLIENT_TLS_INSECURE_SKIP_VERIFY", "false")
	for _, key := range []string{"AGENT_TLS_RPC", "AGENT_TLS_INSECURE_SKIP_VERIFY"} {
		t.Setenv(key, "")
		require.NoError(t, os.Unsetenv(key))
	}
	var cfg Config
	require.NoError(t, cleanenv.ReadEnv(&cfg))
	require.Equal(t, "wss://agent-master", cfg.Agent.RPCURL)
	require.Equal(t, "https://agent-master", cfg.Agent.APIURL)
	require.True(t, cfg.Agent.TLSRPC)
	require.False(t, cfg.Agent.TLSInsecureSkipVerify)
	t.Setenv("AGENT_TLS_RPC", "false")
	t.Setenv("AGENT_TLS_INSECURE_SKIP_VERIFY", "false")
	require.NoError(t, cleanenv.ReadEnv(&cfg))
	require.False(t, cfg.Agent.TLSRPC)
	require.False(t, cfg.Agent.TLSInsecureSkipVerify)
}

func TestAgentRemoteDialFeatureEnvironment(t *testing.T) {
	const envName = "AGENT_FEATURES_ENABLE_REMOTE_DIAL"
	original, existed := os.LookupEnv(envName)
	t.Cleanup(func() {
		if existed {
			_ = os.Setenv(envName, original)
			return
		}
		_ = os.Unsetenv(envName)
	})

	tests := []struct {
		name  string
		value *string
		want  bool
	}{
		{name: "enabled by default", want: true},
		{name: "explicitly disabled", value: stringPointer("false"), want: false},
		{name: "explicitly enabled", value: stringPointer("true"), want: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.value == nil {
				if err := os.Unsetenv(envName); err != nil {
					t.Fatalf("unset %s: %v", envName, err)
				}
			} else if err := os.Setenv(envName, *tt.value); err != nil {
				t.Fatalf("set %s: %v", envName, err)
			}

			var cfg Config
			if err := cleanenv.ReadEnv(&cfg); err != nil {
				t.Fatalf("read config environment: %v", err)
			}
			if cfg.Agent.Features.EnableRemoteDial != tt.want {
				t.Fatalf("EnableRemoteDial = %t, want %t", cfg.Agent.Features.EnableRemoteDial, tt.want)
			}
		})
	}
}

func TestAgentWorkerEnvironment(t *testing.T) {
	t.Setenv("AGENT_WORKER_WORKERD_BINARY_PATH", "/opt/workerd")
	t.Setenv("AGENT_WORKER_WORKERD_WORK_DIR", "/tmp/agent-workerd")

	var cfg Config
	if err := cleanenv.ReadEnv(&cfg); err != nil {
		t.Fatalf("read config environment: %v", err)
	}
	if cfg.Agent.Worker.WorkerdBinaryPath != "/opt/workerd" {
		t.Fatalf("WorkerdBinaryPath = %q", cfg.Agent.Worker.WorkerdBinaryPath)
	}
	if cfg.Agent.Worker.WorkerdWorkDir != "/tmp/agent-workerd" {
		t.Fatalf("WorkerdWorkDir = %q", cfg.Agent.Worker.WorkerdWorkDir)
	}
}

func TestLoggerHistoryEnvironment(t *testing.T) {
	for _, key := range []string{"LOGGER_HISTORY_DIR", "LOGGER_HISTORY_MAX_MB"} {
		t.Setenv(key, "")
		require.NoError(t, os.Unsetenv(key))
	}
	var cfg Config
	require.NoError(t, cleanenv.ReadEnv(&cfg))
	require.Empty(t, cfg.Logger.HistoryDir)
	require.Equal(t, int64(64), cfg.Logger.HistoryMaxMB)

	t.Setenv("LOGGER_HISTORY_DIR", t.TempDir())
	t.Setenv("LOGGER_HISTORY_MAX_MB", "128")
	require.NoError(t, cleanenv.ReadEnv(&cfg))
	require.Equal(t, os.Getenv("LOGGER_HISTORY_DIR"), cfg.Logger.HistoryDir)
	require.Equal(t, int64(128), cfg.Logger.HistoryMaxMB)
}

func stringPointer(value string) *string {
	return &value
}

func TestCompleteMasterAPIHost(t *testing.T) {
	var cfg Config
	cfg.Master.RPCHost = "master.example"
	cfg.Agent.Worker.WorkerdBinaryPath = "/opt/workerd"
	cfg.Complete()
	require.Equal(t, "master.example", cfg.Master.APIHost)
	cfg.Master.APIHost = "api.example"
	cfg.Complete()
	require.Equal(t, "api.example", cfg.Master.APIHost)
}

func TestV02DefaultsAndOverrides(t *testing.T) {
	for _, key := range []string{"MASTER_API_PORT", "MASTER_RPC_PORT", "APP_COOKIE_NAME", "DB_DSN", "DB_LOGDB_TYPE", "DB_LOGDB_DSN", "AGENT_WORKER_WORKERD_WORK_DIR"} {
		t.Setenv(key, "")
		require.NoError(t, os.Unsetenv(key))
	}
	var cfg Config
	require.NoError(t, cleanenv.ReadEnv(&cfg))
	require.Equal(t, ":9881", MasterAPIListenAddr(cfg))
	require.Equal(t, ":9882", RPCListenAddr(cfg))
	require.Equal(t, "frpp-v02-cookie", cfg.App.CookieName)
	require.Equal(t, "/data/frpp-v02/master.db?_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)", cfg.DB.DSN)
	require.Equal(t, "/tmp/frpp-v02/agent/workerd", cfg.Agent.Worker.WorkerdWorkDir)
	t.Setenv("MASTER_API_PORT", "19000")
	t.Setenv("MASTER_RPC_PORT", "19001")
	t.Setenv("APP_COOKIE_NAME", "custom-cookie")
	require.Empty(t, cfg.DB.LogDBType)
	require.Empty(t, cfg.DB.LogDBDSN)
	t.Setenv("DB_DSN", "custom.db")
	t.Setenv("DB_LOGDB_TYPE", "sqlite3")
	t.Setenv("DB_LOGDB_DSN", "custom-log.db")
	t.Setenv("AGENT_WORKER_WORKERD_WORK_DIR", "/custom/worker")
	require.NoError(t, cleanenv.ReadEnv(&cfg))
	require.Equal(t, ":19000", MasterAPIListenAddr(cfg))
	require.Equal(t, ":19001", RPCListenAddr(cfg))
	require.Equal(t, "custom-cookie", cfg.App.CookieName)
	require.Equal(t, "custom.db", cfg.DB.DSN)
	require.Equal(t, "sqlite3", cfg.DB.LogDBType)
	require.Equal(t, "custom-log.db", cfg.DB.LogDBDSN)
	require.Equal(t, "/custom/worker", cfg.Agent.Worker.WorkerdWorkDir)
}

func TestLoadExplicitEnvFile(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	for _, key := range []string{"AGENT_ID", "AGENT_SECRET"} {
		t.Setenv(key, "")
		require.NoError(t, os.Unsetenv(key))
	}
	require.NoError(t, os.WriteFile(".env", []byte("AGENT_SECRET=other\n"), 0600))
	path := filepath.Join(dir, "agent.env")
	require.NoError(t, os.WriteFile(path, []byte("AGENT_ID=explicit\n"), 0600))
	cfg, err := LoadConfig(path)
	require.NoError(t, err)
	require.Equal(t, "explicit", cfg.Agent.ID)
	require.Empty(t, cfg.Agent.Secret)
	_, err = LoadConfig(filepath.Join(dir, "missing.env"))
	require.Error(t, err)
	require.NoError(t, os.WriteFile(path, []byte("AGENT_SECRET=\"unterminated\n"), 0600))
	_, err = LoadConfig(path)
	require.Error(t, err)
}
