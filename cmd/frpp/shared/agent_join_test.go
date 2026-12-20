package shared

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"github.com/VaalaCat/frp-panel/conf"
	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/ilyakaznacheev/cleanenv"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
)

func agentJoinTestConfig(t *testing.T) conf.Config {
	t.Helper()
	for _, key := range []string{"AGENT_ID", "AGENT_NAME", "AGENT_SECRET", "AGENT_API_URL", "AGENT_RPC_URL", "AGENT_TLS_RPC", "AGENT_TLS_INSECURE_SKIP_VERIFY", "FRPP_TOKEN", "AGENT_STATE_FILE"} {
		t.Setenv(key, "")
		require.NoError(t, os.Unsetenv(key))
	}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	t.Setenv("AppData", t.TempDir())
	var cfg conf.Config
	require.NoError(t, cleanenv.ReadEnv(&cfg))
	cfg.Master.APIHost = cfg.Master.RPCHost
	return cfg
}

func TestAgentJoinCreatesAndReusesSavedIdentity(t *testing.T) {
	cfg := agentJoinTestConfig(t)
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		require.Equal(t, "/api/v2/agent/create", r.URL.Path)
		require.Equal(t, "join-token", r.Header.Get(defs.AuthorizationKey))
		payload, _ := proto.Marshal(&pb.CreateAgentResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS}, Agent: &pb.AgentInfo{AgentId: "joined-id"}, Secret: "agent-secret"})
		_, _ = w.Write(payload)
	}))
	defer server.Close()
	cfg.Agent.APIURL, cfg.Agent.RPCURL = server.URL, "ws://master:9000"
	statePath := filepath.Join(t.TempDir(), "private", "agent.json")
	token := "join-token"
	first, err := prepareAgentConfig(context.Background(), cfg, CommonArgs{JoinToken: &token, StateFile: &statePath})
	require.NoError(t, err)
	saved, err := os.ReadFile(statePath)
	require.NoError(t, err)
	require.NotContains(t, string(saved), token)
	require.Equal(t, "joined-id", first.Agent.ID)
	require.Equal(t, "agent-secret", first.Agent.Secret)
	cfg.Agent.ID, cfg.Agent.Secret, cfg.Agent.RPCURL, cfg.Agent.APIURL = "", "", "", ""
	token = "expired-token"
	restarted, err := prepareAgentConfig(context.Background(), cfg, CommonArgs{JoinToken: &token, StateFile: &statePath})
	require.NoError(t, err)
	require.Equal(t, first.Agent, restarted.Agent)
	require.EqualValues(t, 1, requests.Load())
	if runtime.GOOS != "windows" {
		fileInfo, err := os.Stat(statePath)
		require.NoError(t, err)
		dirInfo, err := os.Stat(filepath.Dir(statePath))
		require.NoError(t, err)
		require.Equal(t, os.FileMode(0600), fileInfo.Mode().Perm())
		require.Equal(t, os.FileMode(0700), dirInfo.Mode().Perm())
	}
}

func TestAgentJoinRequestsNameReuseOnlyForExplicitName(t *testing.T) {
	// 1. 捕获实际发送的创建请求。
	requests := make(chan *pb.CreateAgentRequest, 3)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		require.NoError(t, err)
		request := &pb.CreateAgentRequest{}
		require.NoError(t, proto.Unmarshal(raw, request))
		requests <- request
		payload, err := proto.Marshal(&pb.CreateAgentResponse{
			Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS},
			Agent:  &pb.AgentInfo{AgentId: "joined-id"},
			Secret: "agent-secret",
		})
		require.NoError(t, err)
		_, _ = w.Write(payload)
	}))
	defer server.Close()
	hostname, err := os.Hostname()
	require.NoError(t, err)
	// 2. 核对主机名、环境变量、参数覆盖三种创建请求。
	for _, tc := range []struct {
		name, env, flag, want string
		reuse                 bool
	}{
		{"hostname", "", "", hostname, false},
		{"environment", "env-sidecar", "", "env-sidecar", true},
		{"flag", "env-sidecar", "flag-sidecar", "flag-sidecar", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := agentJoinTestConfig(t)
			t.Setenv("AGENT_NAME", tc.env)
			require.NoError(t, cleanenv.ReadEnv(&cfg))
			cfg.Agent.APIURL = server.URL
			cmd := &cobra.Command{}
			AddCommonFlags(cmd)
			if tc.flag != "" {
				require.NoError(t, cmd.ParseFlags([]string{"--name", tc.flag}))
			}
			args, err := GetCommonArgs(cmd)
			require.NoError(t, err)
			token := "join-token"
			path := filepath.Join(t.TempDir(), "agent.json")
			args.JoinToken, args.StateFile = &token, &path
			_, err = prepareAgentConfig(context.Background(), cfg, args)
			require.NoError(t, err)
			request := <-requests
			require.Equal(t, tc.want, request.GetName())
			require.Equal(t, tc.reuse, request.GetReuseByName())
		})
	}
}

func TestAgentJoinRejectsInvalidOrConflictingIdentity(t *testing.T) {
	cfg := agentJoinTestConfig(t)
	statePath := filepath.Join(t.TempDir(), "agent.json")
	token := "unused-token"
	for _, contents := range []string{"invalid", `{"agent_id":"half"}`, `{"agent_id":"id","secret":"secret","api_url":"file:///bad","rpc_url":"ws://master","tls_rpc":true,"tls_insecure_skip_verify":false}`} {
		require.NoError(t, os.WriteFile(statePath, []byte(contents), 0600))
		_, err := prepareAgentConfig(context.Background(), cfg, CommonArgs{JoinToken: &token, StateFile: &statePath})
		require.Error(t, err)
	}
	cfg.Agent.ID = "partial"
	_, err := prepareAgentConfig(context.Background(), cfg, CommonArgs{StateFile: &statePath})
	require.Error(t, err)
	cfg.Agent.Secret = "secret"
	_, err = prepareAgentConfig(context.Background(), cfg, CommonArgs{StateFile: &statePath})
	require.NoError(t, err, "complete configured identity bypasses damaged state")
	empty := ""
	_, err = prepareAgentConfig(context.Background(), cfg, CommonArgs{ID: &empty, StateFile: &statePath})
	require.Error(t, err)
	cfg.Agent.ID, cfg.Agent.Secret = "", ""
	cfg.Agent.APIURL = "https://other-master"
	require.NoError(t, os.WriteFile(statePath, []byte(`{"agent_id":"id","secret":"secret","api_url":"https://master","rpc_url":"wss://master","tls_rpc":true,"tls_insecure_skip_verify":false}`), 0600))
	_, err = prepareAgentConfig(context.Background(), cfg, CommonArgs{StateFile: &statePath})
	require.ErrorContains(t, err, "Master")
	invalidPath := filepath.Join(statePath, "child")
	_, err = prepareAgentConfig(context.Background(), cfg, CommonArgs{StateFile: &invalidPath, JoinToken: &token})
	require.Error(t, err)
}

func TestAgentJoinPreservesTLSOverrides(t *testing.T) {
	cfg := agentJoinTestConfig(t)
	statePath := filepath.Join(t.TempDir(), "agent.json")
	require.NoError(t, os.WriteFile(statePath, []byte(`{"agent_id":"id","secret":"secret","api_url":"https://master/","rpc_url":"wss://master","tls_rpc":false,"tls_insecure_skip_verify":false}`), 0600))
	cfg.Agent.APIURL = "https://master"
	got, err := prepareAgentConfig(context.Background(), cfg, CommonArgs{StateFile: &statePath})
	require.NoError(t, err)
	require.False(t, got.Agent.TLSRPC)
	require.False(t, got.Agent.TLSInsecureSkipVerify)
	t.Setenv("AGENT_TLS_RPC", "true")
	newRPC := "grpc://master:9001"
	got, err = prepareAgentConfig(context.Background(), cfg, CommonArgs{StateFile: &statePath, RPCURL: &newRPC})
	require.NoError(t, err)
	require.True(t, got.Agent.TLSRPC)
	require.Equal(t, newRPC, got.Agent.RPCURL)
	require.False(t, got.Agent.TLSInsecureSkipVerify)
}

func TestAgentJoinCommandUsesPreparedIdentity(t *testing.T) {
	cfg := agentJoinTestConfig(t)
	cfg.Agent.ID, cfg.Agent.Secret = "configured", "configured-secret"
	path := filepath.Join(t.TempDir(), "absent.json")
	cmd := NewJoinCmd(cfg)
	var output bytes.Buffer
	cmd.SetOut(&output)
	cmd.SetArgs([]string{"--state-file", path})
	require.NoError(t, cmd.Execute())
	require.Contains(t, output.String(), "configured")
	require.NotContains(t, output.String(), cfg.Agent.Secret)
	_, err := os.Stat(path)
	require.ErrorIs(t, err, os.ErrNotExist)
}

func TestAgentJoinPublicationConflictPreservesOtherIdentity(t *testing.T) {
	cfg := agentJoinTestConfig(t)
	statePath := filepath.Join(t.TempDir(), "agent.json")
	original := []byte(`{"agent_id":"another"}`)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.NoError(t, os.WriteFile(statePath, original, 0600))
		payload, _ := proto.Marshal(&pb.CreateAgentResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS}, Agent: &pb.AgentInfo{AgentId: "created-id"}, Secret: "never-print"})
		_, _ = w.Write(payload)
	}))
	defer server.Close()
	cfg.Agent.APIURL = server.URL
	token := "token"
	_, err := prepareAgentConfig(context.Background(), cfg, CommonArgs{StateFile: &statePath, JoinToken: &token})
	require.ErrorContains(t, err, "created-id")
	require.NotContains(t, err.Error(), "never-print")
	saved, err := os.ReadFile(statePath)
	require.NoError(t, err)
	require.Equal(t, original, saved)
	entries, err := os.ReadDir(filepath.Dir(statePath))
	require.NoError(t, err)
	require.Len(t, entries, 1)
	var decoded map[string]any
	require.NoError(t, json.Unmarshal(saved, &decoded))
}

func TestAgentJoinStateFilePrecedence(t *testing.T) {
	cfg := agentJoinTestConfig(t)
	configDir, err := os.UserConfigDir()
	require.NoError(t, err)
	defaultPath := filepath.Join(configDir, "frpp", "agent.json")
	envPath, flagPath := filepath.Join(t.TempDir(), "env.json"), filepath.Join(t.TempDir(), "flag.json")
	for id, path := range map[string]string{"default": defaultPath, "environment": envPath, "flag": flagPath} {
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0700))
		require.NoError(t, os.WriteFile(path, []byte(fmt.Sprintf(`{"agent_id":%q,"secret":"secret","api_url":"http://master","rpc_url":"ws://master","tls_rpc":true,"tls_insecure_skip_verify":false}`, id)), 0600))
	}
	got, err := prepareAgentConfig(context.Background(), cfg, CommonArgs{})
	require.NoError(t, err)
	require.Equal(t, "default", got.Agent.ID)
	t.Setenv("AGENT_STATE_FILE", envPath)
	got, err = prepareAgentConfig(context.Background(), cfg, CommonArgs{})
	require.NoError(t, err)
	require.Equal(t, "environment", got.Agent.ID)
	got, err = prepareAgentConfig(context.Background(), cfg, CommonArgs{StateFile: &flagPath})
	require.NoError(t, err)
	require.Equal(t, "flag", got.Agent.ID)
	missing := filepath.Join(t.TempDir(), "absent.json")
	t.Setenv("FRPP_TOKEN", "must-not-be-used")
	empty := ""
	_, err = prepareAgentConfig(context.Background(), cfg, CommonArgs{StateFile: &missing, JoinToken: &empty})
	require.ErrorContains(t, err, "required")
	require.NotContains(t, NewAgentCmd(cfg).UsageString(), "must-not-be-used")
}

func TestAgentJoinCancellationCleansTemporaryFile(t *testing.T) {
	cfg := agentJoinTestConfig(t)
	entered, release := make(chan struct{}), make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { close(entered); <-release }))
	defer server.Close()
	defer close(release)
	cfg.Agent.APIURL = server.URL
	path := filepath.Join(t.TempDir(), "agent.json")
	token := "cancel-token"
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	result := make(chan error, 1)
	go func() {
		_, err := prepareAgentConfig(ctx, cfg, CommonArgs{StateFile: &path, JoinToken: &token})
		result <- err
	}()
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("creation request not sent")
	}
	cancel()
	select {
	case err := <-result:
		require.ErrorIs(t, err, context.Canceled)
	case <-time.After(3 * time.Second):
		t.Fatal("join did not cancel")
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	require.NoError(t, err)
	require.Empty(t, entries)
}

func TestAgentJoinEphemeralFlagOnlyAffectsNewIdentity(t *testing.T) {
	for _, ephemeral := range []bool{false, true} {
		t.Run(fmt.Sprint(ephemeral), func(t *testing.T) {
			cfg := agentJoinTestConfig(t)
			var requests atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				raw, err := io.ReadAll(r.Body)
				require.NoError(t, err)
				request := &pb.CreateAgentRequest{}
				require.NoError(t, proto.Unmarshal(raw, request))
				require.Equal(t, ephemeral, request.GetEphemeral())
				payload, _ := proto.Marshal(&pb.CreateAgentResponse{Status: &pb.Status{Code: pb.RespCode_RESP_CODE_SUCCESS}, Agent: &pb.AgentInfo{AgentId: "joined-id", Ephemeral: ephemeral}, Secret: "agent-secret"})
				_, _ = w.Write(payload)
			}))
			defer server.Close()
			statePath := filepath.Join(t.TempDir(), "agent.json")
			args := []string{"--join-token", "token", "--state-file", statePath, "--api-url", server.URL, "--rpc-url", "ws://master"}
			if ephemeral {
				args = append(args, "--ephemeral")
			}
			command := NewJoinCmd(cfg)
			command.SetArgs(args)
			require.NoError(t, command.Execute())
			command = NewJoinCmd(cfg)
			command.SetArgs([]string{"--state-file", statePath, "--ephemeral=false"})
			require.NoError(t, command.Execute())
			require.EqualValues(t, 1, requests.Load(), "reusing an identity does not change its lifecycle")
			require.NotNil(t, NewAgentCmd(cfg).Flags().Lookup("ephemeral"))
		})
	}
}
