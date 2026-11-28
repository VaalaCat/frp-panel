//go:build linux

package shared

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/frpc"
	"github.com/VaalaCat/frp-panel/services/frpconfig"
	"github.com/VaalaCat/frp-panel/utils"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/structpb"
)

// 从真实 CLI 进入管理链，验证停用代理保留配置、节点退役和临时身份可见性。
func TestBackendV2ParityEndToEnd(t *testing.T) {
	if testing.Short() {
		t.Skip("independent CLI parity test")
	}
	artifacts := os.Getenv("FRPP_PARITY_ARTIFACT_DIR")
	if artifacts == "" {
		artifacts = t.TempDir()
	}
	artifacts, err := filepath.Abs(artifacts)
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(artifacts, 0700))
	binary := buildAgentTestCLI(t, artifacts)
	apiPort, rpcPort := wireGuardTestPort(t), wireGuardTestPort(t)
	apiURL := fmt.Sprintf("http://127.0.0.1:%d", apiPort)
	rpcURL := fmt.Sprintf("grpc://127.0.0.1:%d", rpcPort)
	dbPath := filepath.Join(artifacts, "master.db")
	masterEnv := []string{
		"MASTER_API_HOST=127.0.0.1", "MASTER_RPC_HOST=127.0.0.1",
		fmt.Sprintf("MASTER_API_PORT=%d", apiPort), fmt.Sprintf("MASTER_RPC_PORT=%d", rpcPort),
		"APP_GLOBAL_SECRET=parity-e2e", "APP_ENABLE_REGISTER=true",
		"DB_DSN=" + dbPath + "?_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)",
	}
	startMaster := func() func() {
		return launchAgentTestCLI(t, binary, artifacts, filepath.Join(artifacts, "master"), "master", "master", masterEnv, false)
	}
	stopMaster := startMaster()
	waitMaster := func() {
		require.Eventually(t, func() bool {
			client := http.Client{Timeout: time.Second}
			response, err := client.Get(apiURL + "/health")
			if err != nil {
				return false
			}
			response.Body.Close()
			return true
		}, 15*time.Second, 50*time.Millisecond)
	}
	waitMaster()
	endpoint, err := url.Parse(apiURL)
	require.NoError(t, err)
	router := httputil.NewSingleHostReverseProxy(endpoint)
	router.Transport = &http.Transport{ResponseHeaderTimeout: 15 * time.Second}
	token := ""
	api := func(path string, request, response proto.Message) {
		t.Helper()
		require.Equal(t, 200, freshRequest(t, router, token, "/api/v2/"+path, request, response), path)
	}
	jsonRequest := func(values map[string]any) proto.Message {
		t.Helper()
		request, err := structpb.NewStruct(values)
		require.NoError(t, err)
		return request
	}
	api("auth/register", &pb.RegisterRequest{Username: proto.String("admin"), Password: proto.String("password"), Email: proto.String("admin@example.test")}, &pb.RegisterResponse{})
	login := &pb.LoginResponse{}
	api("auth/login", &pb.LoginRequest{Username: proto.String("admin"), Password: proto.String("password")}, login)
	token = login.GetToken()
	agents := [2]*pb.CreateAgentResponse{{}, {}}
	workerPorts := [2]int{wireGuardTestPort(t), wireGuardTestPort(t)}
	for i := range agents {
		api("agent/create", &pb.CreateAgentRequest{Name: fmt.Sprintf("parity-agent-%d", i)}, agents[i])
		workDir := filepath.Join(artifacts, fmt.Sprintf("agent-%d", i))
		env := []string{
			"AGENT_ID=" + agents[i].GetAgent().GetAgentId(), "AGENT_SECRET=" + agents[i].GetSecret(),
			"AGENT_API_URL=" + apiURL, "AGENT_RPC_URL=" + rpcURL,
			"AGENT_WORKER_WORKERD_WORK_DIR=" + filepath.Join(workDir, "workers"),
		}
		if workerd := os.Getenv("WORKER_INGRESS_WORKERD_BINARY"); workerd != "" {
			require.NoError(t, os.MkdirAll(workDir, 0700))
			wrapper := filepath.Join(workDir, "workerd")
			// 记录真实 workerd 启动次数与 PID，判断是否只重部署了指定 Agent。
			quote := func(value string) string { return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'" }
			script := "#!/bin/sh\nprintf '%s\\n' \"$$\" >> " + quote(filepath.Join(workDir, "worker-starts")) + "\nexec " + quote(workerd) + " \"$@\" --socket-addr=parity=127.0.0.1:" + fmt.Sprint(workerPorts[i]) + "\n"
			require.NoError(t, os.WriteFile(wrapper, []byte(script), 0700))
			env = append(env, "AGENT_FEATURES_ENABLE_FUNCTIONS=true", "AGENT_WORKER_WORKERD_BINARY_PATH="+wrapper)
		}
		launchAgentTestCLI(t, binary, artifacts, workDir, fmt.Sprintf("agent-%d", i), "agent", env, false)
		require.Eventually(t, func() bool {
			response := &pb.GetAgentResponse{}
			code, err := sendFreshRequest(router, token, "/api/v2/agent/get", &pb.GetAgentRequest{AgentId: agents[i].GetAgent().GetAgentId()}, response)
			return err == nil && code == 200 && response.GetAgent().GetConnection().GetOnline()
		}, 15*time.Second, 50*time.Millisecond)
	}

	// 此场景只检查数据转发，不检查连接标签；持续消费通知避免测试上游被缓冲区阻塞。
	drainCtx, cancelDrain := context.WithCancel(context.Background())
	drainDone := make(chan struct{})
	t.Cleanup(func() { cancelDrain(); <-drainDone })
	upstream, connections := startStructuredConfigUpstream(t, "parity")
	go func() {
		defer close(drainDone)
		for {
			select {
			case <-connections:
			case <-drainCtx.Done():
				return
			}
		}
	}()
	frpsPort, proxyPort := structuredConfigUnusedPort(t), structuredConfigUnusedPort(t)
	server := &pb.CreateFRPServerResponse{}
	api("frp/server/create", &pb.CreateFRPServerRequest{
		ConnectUrls: []string{fmt.Sprintf("tcp://127.0.0.1:%d", frpsPort)}, PlatformAuth: true,
		Name: "parity-server", AgentId: proto.String(agents[0].GetAgent().GetAgentId()),
		ConfigMode: pb.FRPConfigMode_FRP_CONFIG_MODE_STRUCTURED, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING,
		ServerConfigJson: []byte(fmt.Sprintf(`{"bindAddr":"127.0.0.1","bindPort":%d,"proxyBindAddr":"127.0.0.1"}`, frpsPort)),
	}, server)
	client := &pb.CreateFRPClientResponse{}
	api("frp/client/create", &pb.CreateFRPClientRequest{
		Name: "parity-client", AgentId: proto.String(agents[0].GetAgent().GetAgentId()),
		ConfigMode: pb.FRPConfigMode_FRP_CONFIG_MODE_STRUCTURED, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING,
		FrpServerId:      proto.String(server.GetServer().GetFrpServerId()),
		CommonConfigJson: []byte(`{"loginFailExit":false}`),
	}, client)
	clientID := client.GetClient().GetFrpClientId()
	require.Equal(t, server.GetServer().GetFrpServerId(), client.GetClient().GetFrpServerId())
	generated := &pb.BuildFRPClientConfigResponse{}
	api("frp/client/build_config", &pb.BuildFRPClientConfigRequest{FrpClientId: clientID}, generated)
	generatedConfig, validation := frpconfig.ParseClientRaw(generated.GetConfig())
	require.True(t, validation.Valid, validation.Errors)
	require.Equal(t, "127.0.0.1", generatedConfig.Common.ServerAddr)
	require.Equal(t, frpsPort, generatedConfig.Common.ServerPort)
	require.Equal(t, "admin", generatedConfig.Common.User)
	require.NotEmpty(t, generatedConfig.Common.Metadatas[defs.FRPAuthTokenKey])
	proxy := &pb.CreateFRPClientProxyResponse{}
	api("frp/client/proxy/create", &pb.CreateFRPClientProxyRequest{FrpClientId: clientID, ExpectedVersion: 1, TypedConfigJson: structuredConfigProxyJSON("parity-proxy", upstream, proxyPort)}, proxy)
	version := proxy.GetVersion()
	payload := []byte{'p', 'a', 'r', 'i', 't', 'y', 0, 255}
	requireStructuredConfigForward(t, proxyPort, payload)
	stopMaster()
	// Master 离线后新建控制连接和代理，证明本地认证可用，而非仅保留已建立的连接。
	offlinePort := structuredConfigUnusedPort(t)
	offlineJSON, err := json.Marshal(map[string]any{"proxies": []json.RawMessage{structuredConfigProxyJSON("offline", upstream, offlinePort)}})
	require.NoError(t, err)
	_, offlineProxies, _, err := utils.LoadClientConfig(offlineJSON, true)
	require.NoError(t, err)
	offlineClient, err := frpc.NewFRPClientService(&generatedConfig.Common, offlineProxies, nil)
	require.NoError(t, err)
	offlineCtx, cancelOffline := context.WithCancel(context.Background())
	offlineDone := make(chan error, 1)
	go func() { offlineDone <- offlineClient.Run(offlineCtx) }()
	t.Cleanup(func() { cancelOffline(); <-offlineDone })
	requireStructuredConfigForward(t, offlinePort, payload)
	badConfig := generatedConfig.Common
	badConfig.Metadatas = map[string]string{defs.FRPAuthTokenKey: "wrong-platform-token"}
	badConfig.LoginFailExit = proto.Bool(true)
	// 直接检查真实 FRPS 的登录结果；周期运行快照可能采到 Agent 自动重试的启动阶段。
	rejected, err := frpc.NewFRPClientService(&badConfig, nil, nil)
	require.NoError(t, err)
	loginCtx, cancelLogin := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancelLogin()
	require.ErrorContains(t, rejected.Run(loginCtx), "invalid meta token", "real FRPS must reject the wrong private-auth token")
	requireStructuredConfigForward(t, proxyPort, payload)
	t.Log("Master stopped: new FRPC login and binary echo passed; wrong token rejected locally")
	startMaster()
	waitMaster()
	for _, stopped := range []bool{true, false} {
		updated := &pb.UpdateFRPClientProxyResponse{}
		api("frp/client/proxy/update", jsonRequest(map[string]any{
			"frp_client_id": clientID, "frp_client_proxy_id": proxy.GetProxy().GetFrpClientProxyId(), "expected_version": version, "stopped": stopped,
		}), updated)
		version = updated.GetVersion()
		if stopped {
			require.Eventually(t, func() bool {
				conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", proxyPort), 200*time.Millisecond)
				if err == nil {
					conn.Close()
				}
				return err != nil
			}, 15*time.Second, 100*time.Millisecond)
		} else {
			requireStructuredConfigForward(t, proxyPort, payload)
		}
		fetched := &pb.GetFRPClientProxyResponse{}
		api("frp/client/proxy/get", &pb.GetFRPClientProxyRequest{FrpClientId: clientID, FrpClientProxyId: proxy.GetProxy().GetFrpClientProxyId()}, fetched)
		require.Equal(t, proxy.GetProxy().GetTypedConfigJson(), fetched.GetProxy().GetTypedConfigJson())
	}
	listed := &pb.ListFRPClientProxiesResponse{}
	api("frp/client/proxy/list", jsonRequest(map[string]any{"frp_server_id": server.GetServer().GetFrpServerId(), "keyword": "parity-proxy", "agent_ids": []any{agents[0].GetAgent().GetAgentId()}, "page": 1, "page_size": 1}), listed)
	require.Len(t, listed.GetProxies(), 1)
	require.Equal(t, proxy.GetProxy().GetFrpClientProxyId(), listed.GetProxies()[0].GetFrpClientProxyId())
	t.Log("real FRP binary echo: running -> stopped with config retained -> running; Server-filtered proxy query and private-auth rejection passed")

	deleteAgent := jsonRequest(map[string]any{"agent_id": agents[0].GetAgent().GetAgentId(), "expected_version": 1})
	code, err := sendFreshRequest(router, token, "/api/v2/agent/delete", deleteAgent, &pb.CommonResponse{})
	require.NoError(t, err)
	require.NotEqual(t, 200, code, "bound agent must not be deleted")
	api("frp/client/delete", &pb.DeleteFRPClientRequest{FrpClientId: clientID, ExpectedVersion: version}, &pb.DeleteFRPClientResponse{})
	api("frp/server/delete", &pb.DeleteFRPServerRequest{FrpServerId: server.GetServer().GetFrpServerId(), ExpectedVersion: 1}, &pb.DeleteFRPServerResponse{})

	t.Run("targeted worker redeploy", func(t *testing.T) {
		if os.Getenv("WORKER_INGRESS_WORKERD_BINARY") == "" {
			t.Skip("set WORKER_INGRESS_WORKERD_BINARY for real workerd acceptance")
		}
		worker := &pb.CreateWorkerResponse{}
		agentIDs := []string{agents[0].GetAgent().GetAgentId(), agents[1].GetAgent().GetAgentId()}
		api("worker/create", &pb.CreateWorkerRequest{AgentIds: agentIDs, Worker: &pb.Worker{
			Name: proto.String("parity-worker"), CodeEntry: proto.String("entry.js"),
			Code:           proto.String(`export default { async fetch() { return new Response("parity"); } };`),
			ConfigTemplate: proto.String(strings.ReplaceAll(defs.DefaultConfigTemplate, "{{.WorkerId}}", "parity")),
		}}, worker)
		t.Cleanup(func() {
			api("worker/delete", &pb.RemoveWorkerRequest{WorkerId: proto.String(worker.GetWorkerId()), ExpectedVersion: worker.GetWorker().GetVersion()}, &pb.RemoveWorkerResponse{})
		})
		starts := func(index int) []string {
			contents, _ := os.ReadFile(filepath.Join(artifacts, fmt.Sprintf("agent-%d", index), "worker-starts"))
			return strings.Fields(string(contents))
		}
		for i := range agents {
			require.Eventually(t, func() bool { return len(starts(i)) == 1 }, 20*time.Second, 100*time.Millisecond)
		}
		workerServes := func(index int) bool {
			transport := &http.Transport{}
			defer transport.CloseIdleConnections()
			response, err := (&http.Client{Transport: transport, Timeout: time.Second}).Get(fmt.Sprintf("http://127.0.0.1:%d/", workerPorts[index]))
			if err != nil {
				return false
			}
			defer response.Body.Close()
			body, err := io.ReadAll(response.Body)
			return err == nil && response.StatusCode == 200 && string(body) == "parity"
		}
		for i := range agents {
			require.Eventually(t, func() bool { return workerServes(i) }, 15*time.Second, 100*time.Millisecond, "initial workerd HTTP on Agent %d", i)
		}
		otherStarts := starts(1)
		api("worker/redeploy", jsonRequest(map[string]any{"worker_id": worker.GetWorkerId(), "expected_version": worker.GetWorker().GetVersion(), "agent_ids": []any{agentIDs[0]}}), &pb.CommonResponse{})
		require.Eventually(t, func() bool { return len(starts(0)) >= 2 }, 40*time.Second, 100*time.Millisecond)
		require.Eventually(t, func() bool { return workerServes(0) }, 15*time.Second, 100*time.Millisecond, "target workerd serves HTTP after redeploy")
		require.True(t, workerServes(1), "other workerd keeps serving")
		require.Equal(t, otherStarts, starts(1), "other Agent's Worker must not restart")
		fetched := &pb.GetWorkerResponse{}
		api("worker/get", &pb.GetWorkerRequest{WorkerId: proto.String(worker.GetWorkerId())}, fetched)
		require.Equal(t, worker.GetWorker().GetVersion(), fetched.GetWorker().GetVersion())
		require.ElementsMatch(t, agentIDs, fetched.GetWorker().GetAgentIds())
		t.Log("real workerd relaunched on target Agent only; Worker version and assignments unchanged")
	})

	api("agent/delete", deleteAgent, &pb.CommonResponse{})
	code, err = sendFreshRequest(router, token, "/api/v2/agent/cert", &pb.GetAgentCertRequest{AgentId: agents[0].GetAgent().GetAgentId(), Secret: agents[0].GetSecret()}, &pb.GetAgentCertResponse{})
	require.NoError(t, err)
	require.NotEqual(t, 200, code, "deleted Agent credentials must be revoked")
	t.Log("bound deletion rejected; unbound online Agent deleted and credentials revoked")

	statePath := filepath.Join(artifacts, "ephemeral.json")
	join := exec.Command(binary, "join", "--ephemeral", "--api-url", apiURL, "--rpc-url", rpcURL, "--state-file", statePath)
	join.Env = append(os.Environ(), "FRPP_TOKEN="+token)
	output, err := join.CombinedOutput()
	require.NoError(t, err, "%s", output)
	stateContents, err := os.ReadFile(statePath)
	require.NoError(t, err)
	var identity struct {
		AgentID string `json:"agent_id"`
	}
	require.NoError(t, json.Unmarshal(stateContents, &identity))
	require.NotEmpty(t, identity.AgentID)
	// 仅推进隔离库中的离线节点时间，避免真实等待五分钟；创建时间和联系时间都在可见窗口内，所以一起推进。查询仍走公开 API。
	db, err := sql.Open("sqlite", dbPath)
	require.NoError(t, err)
	stale := time.Now().Add(-6 * time.Minute)
	_, err = db.Exec("UPDATE agents SET last_seen_at = ?, created_at = ? WHERE agent_id = ?", stale, stale, identity.AgentID)
	require.NoError(t, err)
	require.NoError(t, db.Close())
	for _, includeHidden := range []bool{false, true} {
		response := &pb.ListAgentsResponse{}
		api("agent/list", jsonRequest(map[string]any{"include_hidden": includeHidden}), response)
		found := false
		for _, agent := range response.GetAgents() {
			found = found || agent.GetAgentId() == identity.AgentID
		}
		require.Equal(t, includeHidden, found)
	}
	api("agent/get", &pb.GetAgentRequest{AgentId: identity.AgentID}, &pb.GetAgentResponse{})
	t.Log("CLI ephemeral join persisted; inactive node hidden by default and retrievable explicitly")
}
