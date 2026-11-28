//go:build linux

package shared

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/VaalaCat/frp-panel/pb"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
)

// TestAgentJoinEndToEnd 使用真实 CLI 完成加入、持久复用和 FRP 数据转发。
func TestAgentJoinEndToEnd(t *testing.T) {
	if testing.Short() {
		t.Skip("independent CLI join test")
	}
	artifacts := t.TempDir()
	binary := buildAgentTestCLI(t, artifacts)
	clientBinary := filepath.Join(artifacts, "frppc")
	build := exec.Command("go", "build", "-o", clientBinary, "./cmd/frppc")
	build.Dir = "../../.."
	output, err := build.CombinedOutput()
	require.NoError(t, err, "%s", output)
	apiPort, rpcPort := wireGuardTestPort(t), wireGuardTestPort(t)
	apiURL, rpcURL := fmt.Sprintf("http://127.0.0.1:%d", apiPort), fmt.Sprintf("grpc://127.0.0.1:%d", rpcPort)
	dbPath := filepath.Join(artifacts, "master.db")
	stopMaster := launchAgentTestCLI(t, binary, artifacts, filepath.Join(artifacts, "master"), "master", "master", []string{
		"HOME=" + filepath.Join(artifacts, "master-home"), "XDG_CONFIG_HOME=" + filepath.Join(artifacts, "master-config"),
		"MASTER_API_HOST=127.0.0.1", "MASTER_RPC_HOST=127.0.0.1", fmt.Sprintf("MASTER_API_PORT=%d", apiPort), fmt.Sprintf("MASTER_RPC_PORT=%d", rpcPort),
		"APP_GLOBAL_SECRET=join-e2e", "APP_ENABLE_REGISTER=true",
		"DB_DSN=" + dbPath + "?_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)",
	}, false)
	require.Eventually(t, func() bool {
		client := http.Client{Timeout: time.Second}
		response, err := client.Get(apiURL + "/health")
		if err != nil {
			return false
		}
		response.Body.Close()
		return true
	}, 15*time.Second, 50*time.Millisecond)
	endpoint, err := url.Parse(apiURL)
	require.NoError(t, err)
	router := httputil.NewSingleHostReverseProxy(endpoint)
	router.Transport = &http.Transport{ResponseHeaderTimeout: 5 * time.Second}
	api := func(token, path string, request, response proto.Message) {
		t.Helper()
		require.Equal(t, 200, freshRequest(t, router, token, path, request, response), path)
	}
	for _, name := range []string{"admin", "other-user", "other-tenant"} {
		api("", "/api/v2/auth/register", &pb.RegisterRequest{Username: proto.String(name), Password: proto.String("password"), Email: proto.String(name + "@example.com")}, &pb.RegisterResponse{})
	}
	db, err := sql.Open("sqlite", dbPath)
	require.NoError(t, err)
	_, err = db.Exec("UPDATE users SET tenant_id=2 WHERE user_name=?", "other-tenant")
	require.NoError(t, err)
	require.NoError(t, db.Close())
	login := func(name string) string {
		response := &pb.LoginResponse{}
		api("", "/api/v2/auth/login", &pb.LoginRequest{Username: proto.String(name), Password: proto.String("password")}, response)
		return response.GetToken()
	}
	admin := login("admin")
	var secrets []string
	sign := func(owner string, expires int64, allowed bool) string {
		request := &pb.SignTokenRequest{ExpiresIn: proto.Int64(expires)}
		if allowed {
			request.Permissions = []*pb.APIPermission{{Method: proto.String("POST"), Path: proto.String("/api/v2/agent/create")}}
		}
		response := &pb.SignTokenResponse{}
		api(owner, "/api/v2/user/sign-token", request, response)
		require.NotEmpty(t, response.GetToken())
		secrets = append(secrets, response.GetToken())
		return response.GetToken()
	}
	joinToken := sign(admin, 3600, true)
	expiredToken := sign(admin, -60, true)
	noPermission := sign(admin, 3600, false)
	configDir := filepath.Join(artifacts, "config")
	baseEnv := []string{"HOME=" + filepath.Join(artifacts, "home"), "XDG_CONFIG_HOME=" + configDir, "AGENT_TLS_INSECURE_SKIP_VERIFY=false", "AGENT_WORKER_WORKERD_WORK_DIR=" + filepath.Join(artifacts, "worker")}
	statePath := filepath.Join(configDir, "frpp", "agent.json")
	loadState := func(path string) agentState {
		t.Helper()
		raw, err := os.ReadFile(path)
		require.NoError(t, err)
		var saved agentState
		require.NoError(t, json.Unmarshal(raw, &saved))
		secrets = append(secrets, saved.Secret)
		return saved
	}
	waitOnline := func(owner, id string) {
		t.Helper()
		require.Eventually(t, func() bool {
			response := &pb.GetAgentResponse{}
			code, err := sendFreshRequest(router, owner, "/api/v2/agent/get", &pb.GetAgentRequest{AgentId: id}, response)
			return err == nil && code == 200 && response.GetAgent().GetConnection().GetOnline()
		}, 20*time.Second, 50*time.Millisecond, "joined Agent online")
	}
	count := func(owner string) int64 {
		response := &pb.ListAgentsResponse{}
		api(owner, "/api/v2/agent/list", &pb.ListAgentsRequest{}, response)
		return response.GetTotal()
	}
	initialCount := count(admin)
	stopAgent := launchAgentTestCLI(t, binary, artifacts, filepath.Join(artifacts, "first-cwd"), "agent-first", "agent", baseEnv, false, "--join-token", joinToken, "--api-url", apiURL+"/", "--rpc-url", rpcURL)
	require.Eventually(t, func() bool { _, err := os.Stat(statePath); return err == nil }, 10*time.Second, 20*time.Millisecond)
	first := loadState(statePath)
	waitOnline(admin, first.ID)
	require.Equal(t, initialCount+1, count(admin))
	source, _ := startStructuredConfigUpstream(t, "joined")
	bindPort, remotePort := wireGuardTestPort(t), wireGuardTestPort(t)
	frps := &pb.CreateFRPServerResponse{}
	api(admin, "/api/v2/frp/server/create", &pb.CreateFRPServerRequest{ConnectUrls: []string{"tcp://entry.test:7000"}, Name: "join-server", AgentId: proto.String(first.ID), ConfigMode: pb.FRPConfigMode_FRP_CONFIG_MODE_RAW, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING,
		RawConfig: []byte(fmt.Sprintf(`{"bindAddr":"127.0.0.1","bindPort":%d}`, bindPort))}, frps)
	frpc := &pb.CreateFRPClientResponse{}
	api(admin, "/api/v2/frp/client/create", &pb.CreateFRPClientRequest{Name: "join-client", AgentId: proto.String(first.ID), ConfigMode: pb.FRPConfigMode_FRP_CONFIG_MODE_RAW, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING,
		RawConfig: []byte(fmt.Sprintf(`{"serverAddr":"127.0.0.1","serverPort":%d,"loginFailExit":false,"proxies":[{"name":"join-echo","type":"tcp","localIP":"127.0.0.1","localPort":%d,"remotePort":%d}]}`, bindPort, source.Addr().(*net.TCPAddr).Port, remotePort))}, frpc)
	requireStructuredConfigForward(t, remotePort, []byte("agent-join-first"))
	stopAgent()
	stopRestarted := launchAgentTestCLI(t, binary, artifacts, filepath.Join(artifacts, "different-cwd"), "agent-restarted", "agent", baseEnv, false)
	waitOnline(admin, first.ID)
	requireStructuredConfigForward(t, remotePort, []byte("agent-join-restarted"))
	require.Equal(t, first, loadState(statePath))
	require.Equal(t, initialCount+1, count(admin))
	persistedClient := &pb.GetFRPClientResponse{}
	api(admin, "/api/v2/frp/client/get", &pb.GetFRPClientRequest{FrpClientId: frpc.GetClient().GetFrpClientId()}, persistedClient)
	persistedServer := &pb.GetFRPServerResponse{}
	api(admin, "/api/v2/frp/server/get", &pb.GetFRPServerRequest{FrpServerId: frps.GetServer().GetFrpServerId()}, persistedServer)
	require.Equal(t, first.ID, persistedClient.GetClient().GetAgentId())
	require.Equal(t, first.ID, persistedServer.GetServer().GetAgentId())
	t.Log("token-only start, saved identity, changed cwd restart, unchanged count/bindings and real TCP payload passed")
	var commandOutput bytes.Buffer
	runCLI := func(bin string, env, args []string, success bool) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, bin, args...)
		cmd.Dir = artifacts
		cmd.Env = append([]string{"PATH=" + os.Getenv("PATH"), "GIN_MODE=release", "LOGGER_DEFAULT_LOGGER_LEVEL=warn"}, baseEnv...)
		cmd.Env = append(cmd.Env, env...)
		out, err := cmd.CombinedOutput()
		commandOutput.Write(out)
		if success {
			require.NoError(t, err, "CLI %v: %s", args[0], out)
		} else {
			var exitErr *exec.ExitError
			require.ErrorAs(t, err, &exitErr, "%s", out)
			require.NotZero(t, exitErr.ExitCode())
			require.NoError(t, ctx.Err(), "command must fail rather than start runtime")
		}
	}
	preparedPath := filepath.Join(artifacts, "prepared.json")
	runCLI(binary, []string{"FRPP_TOKEN=" + joinToken}, []string{"join", "--state-file", preparedPath, "--api-url", apiURL, "--rpc-url", rpcURL}, true)
	second := loadState(preparedPath)
	require.NotEqual(t, first.ID, second.ID)
	stopPrepared := launchAgentTestCLI(t, binary, artifacts, filepath.Join(artifacts, "prepared-cwd"), "agent-prepared", "agent", baseEnv, false, "--state-file", preparedPath, "--join-token", expiredToken)
	waitOnline(admin, second.ID)
	require.Equal(t, initialCount+2, count(admin))
	stopPrepared()
	// 完整身份绕过损坏 state，也不会创建额外身份。
	broken := filepath.Join(artifacts, "broken.json")
	require.NoError(t, os.WriteFile(broken, []byte("broken"), 0600))
	stopExplicit := launchAgentTestCLI(t, clientBinary, artifacts, filepath.Join(artifacts, "explicit-cwd"), "agent-explicit", "agent", baseEnv, false,
		"--id", second.ID, "--secret", second.Secret, "--state-file", broken, "--api-url", apiURL, "--rpc-url", rpcURL)
	waitOnline(admin, second.ID)
	stopExplicit()
	require.Equal(t, []byte("broken"), requireReadFile(t, broken))
	require.Equal(t, initialCount+2, count(admin))
	t.Log("join then agent, FRPP_TOKEN fallback, expired token with saved identity and frppc explicit identity passed")
	beforeFailures := count(admin)
	for _, bin := range []string{binary, clientBinary} {
		for i, token := range []string{"invalid-join-token", expiredToken, noPermission} {
			path := filepath.Join(artifacts, fmt.Sprintf("rejected-%s-%d.json", filepath.Base(bin), i))
			runCLI(bin, nil, []string{"agent", "--join-token", token, "--state-file", path, "--api-url", apiURL, "--rpc-url", rpcURL}, false)
			_, err := os.Stat(path)
			require.ErrorIs(t, err, os.ErrNotExist)
		}
		runCLI(bin, nil, []string{"agent", "--state-file", broken, "--join-token", joinToken}, false)
		runCLI(bin, nil, []string{"agent", "--state-file", statePath, "--api-url", "http://other-master"}, false)
		runCLI(bin, nil, []string{"agent", "--state-file", filepath.Join(broken, "child"), "--join-token", joinToken, "--api-url", apiURL}, false)
		runCLI(bin, nil, []string{"agent", "--id=", "--secret=secret"}, false)
		runCLI(bin, nil, []string{"agent", "--help"}, true)
		runCLI(bin, nil, []string{"version"}, true)
	}
	require.Equal(t, beforeFailures, count(admin))
	for _, name := range []string{"other-user", "other-tenant"} {
		owner := login(name)
		ownerToken := sign(owner, 3600, true)
		path := filepath.Join(artifacts, name+".json")
		runCLI(binary, nil, []string{"join", "-j", ownerToken, "--state-file", path, "--api-url", apiURL, "--rpc-url", rpcURL}, true)
		saved := loadState(path)
		own := &pb.GetAgentResponse{}
		api(owner, "/api/v2/agent/get", &pb.GetAgentRequest{AgentId: saved.ID}, own)
		require.NotEqualValues(t, 1, own.GetAgent().GetOwnerUserId())
		if name == "other-tenant" {
			require.EqualValues(t, 2, own.GetAgent().GetTenantId())
		}
		denied := &pb.GetAgentResponse{}
		code, err := sendFreshRequest(router, owner, "/api/v2/agent/get", &pb.GetAgentRequest{AgentId: first.ID}, denied)
		require.NoError(t, err)
		require.True(t, code != 200 || denied.GetStatus().GetCode() != pb.RespCode_RESP_CODE_SUCCESS)
		require.Equal(t, beforeFailures, count(admin))
	}
	stopRestarted()
	stopMaster()
	for _, name := range []string{"master", "agent-first", "agent-restarted", "agent-prepared", "agent-explicit"} {
		commandOutput.Write(requireReadFile(t, filepath.Join(artifacts, name+".log")))
	}
	for _, secret := range append(secrets, "invalid-join-token") {
		require.NotEmpty(t, secret)
		require.False(t, bytes.Contains(commandOutput.Bytes(), []byte(secret)), "credential appeared in CLI output")
	}
	t.Log("invalid/expired/restricted tokens, owner/tenant isolation, state errors, both exit codes and credential redaction passed; processes stopped")
}
