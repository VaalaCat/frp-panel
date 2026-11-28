//go:build linux

package shared

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/VaalaCat/frp-panel/pb"
	frpc "github.com/VaalaCat/frp-panel/services/frpc"
	frps "github.com/VaalaCat/frp-panel/services/frps"
	v1 "github.com/fatedier/frp/pkg/config/v1"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
)

// 真实 Master 与两个 Agent 进程，验证服务创建、独立更新、换绑与回收的实际通信。
func TestServicePublishingAgentEndToEnd(t *testing.T) {
	if testing.Short() {
		t.Skip("independent CLI ingress test")
	}
	artifacts := t.TempDir()
	t.Cleanup(func() {
		if t.Failed() {
			for _, name := range []string{"master", "agent-0", "agent-1"} {
				if content, err := os.ReadFile(filepath.Join(artifacts, name+".log")); err == nil {
					t.Logf("%s log: %s", name, content)
				}
			}
		}
	})
	binary := buildAgentTestCLI(t, artifacts)
	launch := func(name, role string, env []string) func() {
		env = append(env, "LOGGER_DEFAULT_LOGGER_LEVEL=info")
		return launchAgentTestCLI(t, binary, artifacts, filepath.Join(artifacts, name), name, role, env, false)
	}
	apiPort, rpcPort := wireGuardTestPort(t), wireGuardTestPort(t)
	apiURL := fmt.Sprintf("http://127.0.0.1:%d", apiPort)
	masterEnv := []string{"MASTER_API_HOST=127.0.0.1", "MASTER_RPC_HOST=127.0.0.1", fmt.Sprintf("MASTER_API_PORT=%d", apiPort), fmt.Sprintf("MASTER_RPC_PORT=%d", rpcPort), "APP_ENABLE_REGISTER=true", "APP_GLOBAL_SECRET=public-ingress-test", "DB_DSN=" + filepath.Join(artifacts, "master.db") + "?_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)"}
	stopMaster := launch("master", "master", masterEnv)
	require.Eventually(t, func() bool {
		client := http.Client{Timeout: time.Second}
		response, err := client.Get(apiURL + "/health")
		if err != nil {
			return false
		}
		response.Body.Close()
		return true
	}, 20*time.Second, 100*time.Millisecond)
	endpoint, err := url.Parse(apiURL)
	require.NoError(t, err)
	router := httputil.NewSingleHostReverseProxy(endpoint)
	router.Transport = &http.Transport{ResponseHeaderTimeout: 10 * time.Second}
	token := ""
	api := func(path string, request, response proto.Message) {
		t.Helper()
		require.Equal(t, 200, freshRequest(t, router, token, path, request, response), path)
	}
	api("/api/v2/auth/register", &pb.RegisterRequest{Username: proto.String("admin"), Password: proto.String("password"), Email: proto.String("ingress@example.com")}, &pb.RegisterResponse{})
	login := &pb.LoginResponse{}
	api("/api/v2/auth/login", &pb.LoginRequest{Username: proto.String("admin"), Password: proto.String("password")}, login)
	token = login.GetToken()
	agents := [2]*pb.CreateAgentResponse{{}, {}}
	for i := range agents {
		api("/api/v2/agent/create", &pb.CreateAgentRequest{Name: fmt.Sprintf("ingress-node-%d", i)}, agents[i])
	}
	serverPort, remotePort := wireGuardTestPort(t), wireGuardTestPort(t)
	httpListenerPort, httpsListenerPort := wireGuardTestPort(t), wireGuardTestPort(t)
	kcpPort, quicPort := wireGuardTestPort(t), wireGuardTestPort(t)
	connectURLs := []string{fmt.Sprintf("tcp://localhost:%d", serverPort), fmt.Sprintf("tcp://127.0.0.1:%d", serverPort), fmt.Sprintf("kcp://127.0.0.1:%d", kcpPort), fmt.Sprintf("quic://127.0.0.1:%d", quicPort)}
	config := []byte(fmt.Sprintf("bindAddr='127.0.0.1'\nbindPort=%d\nproxyBindAddr='127.0.0.1'\nkcpBindPort=%d\nquicBindPort=%d\nvhostHTTPPort=%d\nvhostHTTPSPort=%d\nsubDomainHost='apps.test'\n[auth]\nmethod='token'\ntoken='ingress-secret'\n[transport]\nmaxPoolCount=17\n", serverPort, kcpPort, quicPort, httpListenerPort, httpsListenerPort))
	created := &pb.CreateFRPServerResponse{}
	api("/api/v2/frp/server/create", &pb.CreateFRPServerRequest{Name: "ingress", PlatformAuth: true, AgentId: proto.String(agents[0].GetAgent().GetAgentId()), ConnectUrls: connectURLs, ConfigMode: pb.FRPConfigMode_FRP_CONFIG_MODE_RAW, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_TOML, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING, RawConfig: config}, created)
	server := created.GetServer()
	// 离线创建没有伪造运行结果。
	offline := &pb.GetFRPServerRuntimeResponse{}
	api("/api/v2/frp/server/runtime", &pb.GetFRPServerRuntimeRequest{FrpServerId: server.GetFrpServerId()}, offline)
	require.Nil(t, offline.Runtime)
	stops := [2]func(){}
	for i := range agents {
		rpcURL := fmt.Sprintf("grpc://127.0.0.1:%d", rpcPort)
		if i == 1 {
			rpcURL = fmt.Sprintf("ws://127.0.0.1:%d/api/v2/wsgrpc", apiPort)
		}
		stops[i] = launch(fmt.Sprintf("agent-%d", i), "agent", []string{"AGENT_ID=" + agents[i].GetAgent().GetAgentId(), "AGENT_SECRET=" + agents[i].GetSecret(), "AGENT_API_URL=" + apiURL, "AGENT_RPC_URL=" + rpcURL, "AGENT_TLS_RPC=true", "AGENT_TLS_INSECURE_SKIP_VERIFY=false", "DB_DSN=" + filepath.Join(artifacts, fmt.Sprintf("agent-%d.db", i)), "AGENT_WORKER_WORKERD_WORK_DIR=" + filepath.Join(artifacts, fmt.Sprintf("agent-%d-worker", i))})
	}
	get := func(id string) *pb.GetFRPClientProxyResponse {
		t.Helper()
		got := &pb.GetFRPClientProxyResponse{}
		api("/api/v2/frp/client/proxy/get", &pb.GetFRPClientProxyRequest{FrpClientProxyId: id}, got)
		return got
	}
	create := func(name, protocol string, agent int, serverID string, localPort, publicPort int, connection ...string) *pb.GetFRPClientProxyResponse {
		t.Helper()
		raw := fmt.Sprintf("[[proxies]]\nname=%q\ntype=%q\nlocalIP='127.0.0.1'\nlocalPort=%d\n", name, protocol, localPort)
		if protocol == "https" {
			if name == "secure-subdomain" {
				raw += "subdomain='secure'\n"
			} else {
				raw += "customDomains=['secure.test']\n"
			}
		} else if protocol == "http" {
			if name == "subdomain" {
				raw += "subdomain='demo'\nlocations=['/app']\n"
			} else {
				raw += "customDomains=['service.test']\nlocations=['/app']\n[proxies.transport]\nuseCompression=true\n"
			}
		} else {
			raw += fmt.Sprintf("remotePort=%d\n", publicPort)
		}
		var selected *string
		if len(connection) > 0 {
			selected = &connection[0]
		}
		created := &pb.CreateFRPClientProxyResponse{}
		api("/api/v2/frp/client/proxy/create", &pb.CreateFRPClientProxyRequest{AgentId: agents[agent].GetAgent().GetAgentId(), FrpServerId: serverID, ServerConnectUrl: selected, RawConfig: []byte(raw), ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_TOML}, created)
		require.NotEmpty(t, created.GetProxy().GetFrpClientProxyId())
		return get(created.GetProxy().GetFrpClientProxyId())
	}
	update := func(read *pb.GetFRPClientProxyResponse, request *pb.UpdateFRPClientProxyRequest) *pb.GetFRPClientProxyResponse {
		t.Helper()
		request.FrpClientId, request.FrpClientProxyId, request.ExpectedVersion = read.GetClient().GetFrpClientId(), read.GetProxy().GetFrpClientProxyId(), read.GetVersion()
		api("/api/v2/frp/client/proxy/update", request, &pb.UpdateFRPClientProxyResponse{})
		return get(request.FrpClientProxyId)
	}
	deleteService := func(read *pb.GetFRPClientProxyResponse) int64 {
		t.Helper()
		deleted := &pb.DeleteFRPClientProxyResponse{}
		api("/api/v2/frp/client/proxy/delete", &pb.DeleteFRPClientProxyRequest{FrpClientId: read.GetClient().GetFrpClientId(), FrpClientProxyId: read.GetProxy().GetFrpClientProxyId(), ExpectedVersion: read.GetVersion()}, deleted)
		code, err := sendFreshRequest(router, token, "/api/v2/frp/client/get", &pb.GetFRPClientRequest{FrpClientId: read.GetClient().GetFrpClientId()}, &pb.GetFRPClientResponse{})
		require.NoError(t, err)
		require.Equal(t, code != 200, deleted.GetClientReclaimed(), "reclaim receipt matches persisted parent existence")

		return deleted.GetVersion()
	}
	clientRuntime := func(id string) *pb.GetFRPClientRuntimeResponse {
		response := &pb.GetFRPClientRuntimeResponse{}
		_, _ = sendFreshRequest(router, token, "/api/v2/frp/client/runtime", &pb.GetFRPClientRuntimeRequest{FrpClientId: id}, response)
		return response
	}
	waitApplied := func(read *pb.GetFRPClientProxyResponse) {
		t.Helper()
		require.Eventually(t, func() bool {
			r := clientRuntime(read.GetClient().GetFrpClientId())
			return r.GetFreshness() == pb.FRPRuntimeFreshness_FRP_RUNTIME_FRESHNESS_FRESH && r.GetRuntime().GetAppliedVersion() == read.GetVersion()
		}, 30*time.Second, 100*time.Millisecond)
	}
	tcpUpstream, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { tcpUpstream.Close() })
	go func() {
		for {
			c, err := tcpUpstream.Accept()
			if err != nil {
				return
			}
			go func() { defer c.Close(); _, _ = io.Copy(c, c) }()
		}
	}()
	udpUpstream, err := net.ListenPacket("udp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { udpUpstream.Close() })
	go func() {
		buffer := make([]byte, 4096)
		for {
			n, a, err := udpUpstream.ReadFrom(buffer)
			if err != nil {
				return
			}
			_, _ = udpUpstream.WriteTo(buffer[:n], a)
		}
	}()
	httpUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "service-http"+r.URL.Path) }))
	httpUpstream.Config.SetKeepAlivesEnabled(false)
	t.Cleanup(httpUpstream.Close)
	httpURL, err := url.Parse(httpUpstream.URL)
	require.NoError(t, err)
	httpPort, _ := net.LookupPort("tcp", httpURL.Port())
	tcpService := create("service-tcp", "tcp", 1, server.GetFrpServerId(), tcpUpstream.Addr().(*net.TCPAddr).Port, remotePort)
	udpService := create("service-udp", "udp", 1, server.GetFrpServerId(), udpUpstream.LocalAddr().(*net.UDPAddr).Port, remotePort)
	httpService := create("service-http", "http", 1, server.GetFrpServerId(), httpPort, 0, connectURLs[1])
	require.Equal(t, tcpService.GetClient().GetFrpClientId(), udpService.GetClient().GetFrpClientId())
	require.NotEqual(t, tcpService.GetClient().GetFrpClientId(), httpService.GetClient().GetFrpClientId())
	var common map[string]any
	require.NoError(t, json.Unmarshal(tcpService.GetClient().GetCommonConfigJson(), &common))
	require.Equal(t, "localhost", common["serverAddr"])
	require.NoError(t, json.Unmarshal(httpService.GetClient().GetCommonConfigJson(), &common))
	require.Equal(t, "127.0.0.1", common["serverAddr"])
	probe := func(network string, port int) bool {
		connection, err := net.DialTimeout(network, fmt.Sprintf("127.0.0.1:%d", port), time.Second)
		if err != nil {
			return false
		}
		defer connection.Close()
		connection.SetDeadline(time.Now().Add(2 * time.Second))
		payload := []byte("service-" + network)
		_, err = connection.Write(payload)
		if err != nil {
			return false
		}
		buffer := make([]byte, len(payload))
		_, err = io.ReadFull(connection, buffer)
		return err == nil && bytes.Equal(payload, buffer)
	}
	httpExpected := "service-http/app"
	httpTraffic := func() bool {
		req, _ := http.NewRequest("GET", fmt.Sprintf("http://127.0.0.1:%d/app", httpListenerPort), nil)
		req.Host = "service.test"
		c := http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
		r, err := c.Do(req)
		if err != nil {
			return false
		}
		defer r.Body.Close()
		body, _ := io.ReadAll(r.Body)
		return string(body) == httpExpected
	}
	traffic := func() {
		t.Helper()
		require.Eventually(t, func() bool { return probe("tcp", remotePort) && probe("udp", remotePort) && httpTraffic() }, 30*time.Second, 100*time.Millisecond)
	}
	traffic()
	// 外部端口转发与 FRPS 监听保持独立，真实流量走外部端口。
	mapped, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { mapped.Close() })
	go func() {
		for {
			incoming, err := mapped.Accept()
			if err != nil {
				return
			}
			go func() {
				defer incoming.Close()
				target, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", remotePort))
				if err != nil {
					return
				}
				defer target.Close()
				go func() {
					_, _ = io.Copy(target, incoming)
					if tcp, ok := target.(*net.TCPConn); ok {
						tcp.CloseWrite()
					}
				}()
				_, _ = io.Copy(incoming, target)
			}()
		}
	}()
	mappedPort := mapped.Addr().(*net.TCPAddr).Port
	tcpService = get(tcpService.GetProxy().GetFrpClientProxyId())
	publicTCP := fmt.Sprintf("tcp://127.0.0.1:%d", mappedPort)
	tcpVersion, tcpSource := tcpService.GetVersion(), append([]byte(nil), tcpService.GetProxy().GetRawConfig()...)
	tcpService = update(tcpService, &pb.UpdateFRPClientProxyRequest{PublicUrl: proto.String(publicTCP)})
	require.Equal(t, publicTCP, tcpService.GetProxy().GetPublicUrl())
	require.Equal(t, tcpSource, tcpService.GetProxy().GetRawConfig())
	require.Equal(t, tcpVersion, tcpService.GetVersion())
	require.Eventually(t, func() bool { return probe("tcp", mappedPort) }, 10*time.Second, 100*time.Millisecond)
	require.Contains(t, string(tcpService.GetProxy().GetTypedConfigJson()), fmt.Sprintf(`"remotePort":%d`, remotePort))
	// TLS 反代保留 Host/path；另一个反代明确改写后送达同一 HTTP 路由。
	targetURL, _ := url.Parse(fmt.Sprintf("http://127.0.0.1:%d", httpListenerPort))
	preserving := httputil.NewSingleHostReverseProxy(targetURL)
	tlsProxy := httptest.NewTLSServer(preserving)
	t.Cleanup(tlsProxy.Close)
	rewritten := httputil.NewSingleHostReverseProxy(targetURL)
	director := rewritten.Director
	rewritten.Director = func(r *http.Request) { director(r); r.Host = "service.test"; r.URL.Path = "/app" }
	tlsRewrite := httptest.NewTLSServer(rewritten)
	t.Cleanup(tlsRewrite.Close)
	tlsTraffic := func(proxy *httptest.Server, path, host string) bool {
		req, _ := http.NewRequest("GET", proxy.URL+path, nil)
		req.Host = host
		response, err := proxy.Client().Do(req)
		if err != nil {
			return false
		}
		defer response.Body.Close()
		body, _ := io.ReadAll(response.Body)
		return string(body) == "service-http/app"
	}
	require.Eventually(t, func() bool {
		return tlsTraffic(tlsProxy, "/app", "service.test") && tlsTraffic(tlsRewrite, "/external", "public.test")
	}, 10*time.Second, 100*time.Millisecond)
	readHTTP := get(httpService.GetProxy().GetFrpClientProxyId())
	publicHTTP := strings.Replace(tlsProxy.URL, "127.0.0.1", "service.test", 1) + "/app"
	httpVersion, httpSource := readHTTP.GetVersion(), append([]byte(nil), readHTTP.GetProxy().GetRawConfig()...)
	httpService = update(readHTTP, &pb.UpdateFRPClientProxyRequest{PublicUrl: proto.String(publicHTTP)})
	require.Equal(t, publicHTTP, httpService.GetProxy().GetPublicUrl())
	require.Equal(t, httpSource, httpService.GetProxy().GetRawConfig())
	require.Equal(t, httpVersion, httpService.GetVersion())
	subdomain := create("subdomain", "http", 1, server.GetFrpServerId(), httpPort, 0, connectURLs[1])
	subdomain = update(subdomain, &pb.UpdateFRPClientProxyRequest{RawConfig: []byte(fmt.Sprintf("[[proxies]]\nname='subdomain'\ntype='http'\nlocalIP='127.0.0.1'\nlocalPort=%d\nsubdomain='demo'\ncustomDomains=['alias.test']\nlocations=['/app']\n", httpPort)), ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_TOML})
	waitApplied(subdomain)
	require.Eventually(t, func() bool {
		return tlsTraffic(tlsProxy, "/app", "demo.apps.test") && tlsTraffic(tlsProxy, "/app", "alias.test")
	}, 10*time.Second, 100*time.Millisecond)
	deleteService(get(subdomain.GetProxy().GetFrpClientProxyId()))
	waitApplied(get(tcpService.GetProxy().GetFrpClientProxyId()))
	// 可信测试证书覆盖自定义域名和子域名，验证真实 FRPS HTTPS/SNI 转发。
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	certificate := &x509.Certificate{SerialNumber: big.NewInt(1), DNSNames: []string{"secure.test", "secure.apps.test"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, certificate, certificate, &key.PublicKey, key)
	require.NoError(t, err)
	leaf, err := x509.ParseCertificate(der)
	require.NoError(t, err)
	tlsTarget := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "native-https"+r.URL.Path) }))
	tlsTarget.TLS = &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}}
	tlsTarget.Config.SetKeepAlivesEnabled(false)
	tlsTarget.StartTLS()
	t.Cleanup(tlsTarget.Close)
	tlsPort := tlsTarget.Listener.Addr().(*net.TCPAddr).Port
	secure := create("secure-custom", "https", 1, server.GetFrpServerId(), tlsPort, 0, connectURLs[1])
	secureSub := create("secure-subdomain", "https", 1, server.GetFrpServerId(), tlsPort, 0, connectURLs[1])
	roots := x509.NewCertPool()
	roots.AddCert(leaf)
	tlsClient := &http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{DisableKeepAlives: true, TLSClientConfig: &tls.Config{RootCAs: roots}, DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, fmt.Sprintf("127.0.0.1:%d", httpsListenerPort))
	}}}
	nativeTLS := func(domain string) bool {
		r, err := tlsClient.Get(fmt.Sprintf("https://%s:%d/native", domain, httpsListenerPort))
		if err != nil {
			return false
		}
		defer r.Body.Close()
		body, _ := io.ReadAll(r.Body)
		return string(body) == "native-https/native"
	}
	require.Eventually(t, func() bool { return nativeTLS("secure.test") && nativeTLS("secure.apps.test") }, 30*time.Second, 100*time.Millisecond)
	secure = get(secure.GetProxy().GetFrpClientProxyId())
	beforeConflict := secure.GetVersion()
	code, err := sendFreshRequest(router, token, "/api/v2/frp/client/proxy/create", &pb.CreateFRPClientProxyRequest{AgentId: agents[1].GetAgent().GetAgentId(), FrpServerId: server.GetFrpServerId(), ServerConnectUrl: &connectURLs[1], RawConfig: []byte(fmt.Sprintf("[[proxies]]\nname='sni-conflict'\ntype='https'\nlocalPort=%d\ncustomDomains=['secure.test']\n", tlsPort)), ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_TOML}, &pb.CreateFRPClientProxyResponse{})
	require.NoError(t, err)
	require.NotEqual(t, 200, code)
	require.Equal(t, beforeConflict, get(secure.GetProxy().GetFrpClientProxyId()).GetVersion())
	require.True(t, nativeTLS("secure.test"))
	require.True(t, nativeTLS("secure.apps.test"))
	t.Log("trusted native HTTPS custom/SNI subdomain and atomic conflict rejection passed")
	deleteService(get(secure.GetProxy().GetFrpClientProxyId()))
	deleteService(get(secureSub.GetProxy().GetFrpClientProxyId()))
	// 隧道协议由实际 FRPC 连接候选决定，独立于 Agent TLS/WS 控制连接。
	kcpRemote, quicRemote := wireGuardTestPort(t), wireGuardTestPort(t)
	kcpService := create("kcp-service", "tcp", 1, server.GetFrpServerId(), tcpUpstream.Addr().(*net.TCPAddr).Port, kcpRemote, connectURLs[2])
	quicService := create("quic-service", "tcp", 1, server.GetFrpServerId(), tcpUpstream.Addr().(*net.TCPAddr).Port, quicRemote, connectURLs[3])
	require.NotEqual(t, kcpService.GetClient().GetFrpClientId(), quicService.GetClient().GetFrpClientId())
	for i, read := range []*pb.GetFRPClientProxyResponse{kcpService, quicService} {
		var common struct {
			ServerPort int `json:"serverPort"`
			Transport  struct {
				Protocol string `json:"protocol"`
			} `json:"transport"`
		}
		require.NoError(t, json.Unmarshal(read.GetClient().GetCommonConfigJson(), &common))
		require.Equal(t, []string{"kcp", "quic"}[i], common.Transport.Protocol)
		require.Equal(t, []int{kcpPort, quicPort}[i], common.ServerPort)
	}
	require.Eventually(t, func() bool { return probe("tcp", kcpRemote) && probe("tcp", quicRemote) }, 30*time.Second, 100*time.Millisecond)
	quicPersistent, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", quicRemote), time.Second)
	require.NoError(t, err)
	t.Cleanup(func() { quicPersistent.Close() })
	assertQuicTraffic := func() {
		t.Helper()
		quicPersistent.SetDeadline(time.Now().Add(3 * time.Second))
		_, err := quicPersistent.Write([]byte("quic-keep"))
		require.NoError(t, err)
		buffer := make([]byte, len("quic-keep"))
		_, err = io.ReadFull(quicPersistent, buffer)
		require.NoError(t, err)
		require.Equal(t, "quic-keep", string(buffer))
	}
	assertQuicTraffic()
	quicBefore := get(quicService.GetProxy().GetFrpClientProxyId())
	kcpService = update(get(kcpService.GetProxy().GetFrpClientProxyId()), &pb.UpdateFRPClientProxyRequest{AgentId: proto.String(agents[0].GetAgent().GetAgentId()), FrpServerId: proto.String(server.GetFrpServerId()), ServerConnectUrl: &connectURLs[3]})
	waitApplied(kcpService)
	// KCP 断开依赖入口多路复用的保活检测，新代理还需等待 FRP 启动重试。
	migrationStarted := time.Now()
	if !assert.Eventually(t, func() bool { assertQuicTraffic(); return probe("tcp", kcpRemote) }, 90*time.Second, 100*time.Millisecond) {
		for _, read := range []*pb.GetFRPClientProxyResponse{kcpService, quicBefore} {
			r := clientRuntime(read.GetClient().GetFrpClientId()).GetRuntime()
			t.Logf("migrated client runtime: %v", r)
		}
		t.FailNow()
	}
	t.Logf("KCP to QUIC handover traffic recovered after %s", time.Since(migrationStarted))
	if content, err := os.ReadFile(filepath.Join(artifacts, "agent-0.log")); err == nil {
		for _, line := range strings.Split(string(content), "\n") {
			if strings.Contains(line, "kcp-service") && (strings.Contains(line, "already exists") || strings.Contains(line, "proxy closing") || strings.Contains(line, "new proxy") || strings.Contains(line, "start proxy success")) {
				t.Log(line)
			}
		}
	}
	quicAfter := get(quicService.GetProxy().GetFrpClientProxyId())
	require.Equal(t, quicBefore.GetClient().GetFrpClientId(), quicAfter.GetClient().GetFrpClientId())
	require.Equal(t, quicBefore.GetVersion(), quicAfter.GetVersion())
	require.Equal(t, quicBefore.GetProxy().GetRawConfig(), quicAfter.GetProxy().GetRawConfig())
	t.Log("actual FRPC KCP/QUIC ports, traffic and isolated migration passed")
	deleteService(get(kcpService.GetProxy().GetFrpClientProxyId()))
	deleteService(get(quicService.GetProxy().GetFrpClientProxyId()))
	waitApplied(get(tcpService.GetProxy().GetFrpClientProxyId()))
	// 另一服务保持长连接，所有单服务操作不得切断它。
	persistent, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", remotePort), time.Second)
	require.NoError(t, err)
	t.Cleanup(func() { persistent.Close() })
	unchanged := func() {
		t.Helper()
		persistent.SetDeadline(time.Now().Add(3 * time.Second))
		_, err := persistent.Write([]byte("keep"))
		require.NoError(t, err)
		buffer := make([]byte, 4)
		_, err = io.ReadFull(persistent, buffer)
		require.NoError(t, err)
		require.Equal(t, "keep", string(buffer))
		require.True(t, httpTraffic())
	}
	otherPort := wireGuardTestPort(t)
	other := create("other", "tcp", 1, server.GetFrpServerId(), tcpUpstream.Addr().(*net.TCPAddr).Port, otherPort)
	waitApplied(other)
	unchanged()
	other = update(get(other.GetProxy().GetFrpClientProxyId()), &pb.UpdateFRPClientProxyRequest{RawConfig: []byte(fmt.Sprintf("[[proxies]]\nname='renamed'\ntype='tcp'\nlocalIP='127.0.0.1'\nlocalPort=%d\nremotePort=%d\n", tcpUpstream.Addr().(*net.TCPAddr).Port, otherPort)), ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_TOML})
	waitApplied(other)
	unchanged()
	originalOther := other
	other = update(other, &pb.UpdateFRPClientProxyRequest{AgentId: proto.String(agents[1].GetAgent().GetAgentId()), FrpServerId: proto.String(server.GetFrpServerId()), ServerConnectUrl: &connectURLs[1]})
	require.Equal(t, originalOther.GetProxy().GetFrpClientProxyId(), other.GetProxy().GetFrpClientProxyId())
	require.NotEqual(t, originalOther.GetClient().GetFrpClientId(), other.GetClient().GetFrpClientId())
	waitApplied(other)
	unchanged()
	require.Equal(t, "localhost", func() string {
		var common map[string]any
		require.NoError(t, json.Unmarshal(get(tcpService.GetProxy().GetFrpClientProxyId()).GetClient().GetCommonConfigJson(), &common))
		return common["serverAddr"].(string)
	}())
	other = update(other, &pb.UpdateFRPClientProxyRequest{Stopped: proto.Bool(true)})
	waitApplied(other)
	unchanged()
	require.Eventually(t, func() bool { return !probe("tcp", otherPort) }, 10*time.Second, 100*time.Millisecond)
	other = update(other, &pb.UpdateFRPClientProxyRequest{Stopped: proto.Bool(false)})
	waitApplied(other)
	unchanged()
	deleteService(other)
	unchanged()
	changedUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "service-next"+r.URL.Path) }))
	changedUpstream.Config.SetKeepAlivesEnabled(false)
	t.Cleanup(changedUpstream.Close)
	changedURL, err := url.Parse(changedUpstream.URL)
	require.NoError(t, err)
	changedPort, _ := net.LookupPort("tcp", changedURL.Port())
	originalHTTP := get(httpService.GetProxy().GetFrpClientProxyId())
	// 原文由源生成，空格可能不同；用预览补丁精确修改目标端口。
	previewTarget := &pb.PreviewFRPClientProxyConfigResponse{}
	api("/api/v2/frp/client/proxy/config_conversion/preview", &pb.PreviewFRPClientProxyConfigRequest{RawConfig: originalHTTP.GetProxy().GetRawConfig(), ConfigFormat: originalHTTP.GetProxy().GetConfigFormat(), TargetFormat: originalHTTP.GetProxy().GetConfigFormat(), FormPatchJson: []byte(fmt.Sprintf(`{"localPort":%d}`, changedPort))}, previewTarget)
	changedRaw := previewTarget.GetRawConfig()
	require.Contains(t, string(changedRaw), fmt.Sprint(changedPort))
	httpService = update(originalHTTP, &pb.UpdateFRPClientProxyRequest{RawConfig: changedRaw, ConfigFormat: originalHTTP.GetProxy().GetConfigFormat()})
	waitApplied(httpService)
	httpExpected = "service-next/app"
	require.Eventually(t, httpTraffic, 10*time.Second, 100*time.Millisecond)
	unchanged()
	httpService = update(httpService, &pb.UpdateFRPClientProxyRequest{RawConfig: originalHTTP.GetProxy().GetRawConfig(), ConfigFormat: originalHTTP.GetProxy().GetConfigFormat()})
	waitApplied(httpService)
	httpExpected = "service-http/app"
	traffic()
	// 三格式和未知参数逐字持久化；官方未知参数不推进AppliedVersion，旧服务继续工作。
	for _, format := range []pb.FRPConfigFormat{pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, pb.FRPConfigFormat_FRP_CONFIG_FORMAT_YAML, pb.FRPConfigFormat_FRP_CONFIG_FORMAT_TOML} {
		read := get(httpService.GetProxy().GetFrpClientProxyId())
		preview := &pb.PreviewFRPClientProxyConfigResponse{}
		api("/api/v2/frp/client/proxy/config_conversion/preview", &pb.PreviewFRPClientProxyConfigRequest{RawConfig: read.GetProxy().GetRawConfig(), ConfigFormat: read.GetProxy().GetConfigFormat(), TargetFormat: format}, preview)
		httpService = update(read, &pb.UpdateFRPClientProxyRequest{RawConfig: preview.GetRawConfig(), ConfigFormat: format})
		require.Equal(t, preview.GetRawConfig(), httpService.GetProxy().GetRawConfig())
		waitApplied(httpService)
		unchanged()
	}
	httpService = update(get(httpService.GetProxy().GetFrpClientProxyId()), &pb.UpdateFRPClientProxyRequest{RawConfig: []byte(fmt.Sprintf("[[proxies]]\nname='service-http'\ntype='http'\nlocalPort=%d\ncustomDomains=['service.test']\nlocations=['/app']\nfutureOption=true\n", httpPort)), ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_TOML})
	failedVersion := httpService.GetVersion()
	require.Eventually(t, func() bool {
		r := clientRuntime(httpService.GetClient().GetFrpClientId()).GetRuntime()
		return r.GetAttemptedVersion() == failedVersion && r.GetAppliedVersion() < failedVersion && r.GetApplyError() != "" && r.GetRunning()
	}, 30*time.Second, 100*time.Millisecond)
	unchanged()
	httpService = update(httpService, &pb.UpdateFRPClientProxyRequest{Stopped: proto.Bool(true)})
	waitApplied(httpService)
	require.True(t, probe("tcp", remotePort))
	// 恢复完整有效源，再迁移当前服务。旧父ID即使版本数字相同也不能被接受。
	httpService = update(httpService, &pb.UpdateFRPClientProxyRequest{RawConfig: []byte(fmt.Sprintf("[[proxies]]\nname='service-http'\ntype='http'\nlocalPort=%d\ncustomDomains=['service.test']\nlocations=['/app']\n", httpPort)), ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_TOML, Stopped: proto.Bool(false)})
	waitApplied(httpService)
	oldHTTP := httpService
	httpService = update(httpService, &pb.UpdateFRPClientProxyRequest{AgentId: proto.String(agents[0].GetAgent().GetAgentId()), FrpServerId: proto.String(server.GetFrpServerId())})
	require.Equal(t, oldHTTP.GetProxy().GetFrpClientProxyId(), httpService.GetProxy().GetFrpClientProxyId())
	require.NotEqual(t, oldHTTP.GetClient().GetFrpClientId(), httpService.GetClient().GetFrpClientId())
	waitApplied(httpService)
	require.Eventually(t, httpTraffic, 30*time.Second, 100*time.Millisecond)
	code, err = sendFreshRequest(router, token, "/api/v2/frp/client/proxy/update", &pb.UpdateFRPClientProxyRequest{FrpClientId: oldHTTP.GetClient().GetFrpClientId(), FrpClientProxyId: oldHTTP.GetProxy().GetFrpClientProxyId(), ExpectedVersion: httpService.GetVersion(), Stopped: proto.Bool(true)}, &pb.UpdateFRPClientProxyResponse{})
	require.NoError(t, err)
	require.NotEqual(t, 200, code)
	require.Equal(t, httpService.GetClient().GetFrpClientId(), get(httpService.GetProxy().GetFrpClientProxyId()).GetClient().GetFrpClientId())
	// 外部FRPS独立于节点身份，Token不携带平台凭据。
	externalPort := wireGuardTestPort(t)
	externalConfig := &v1.ServerConfig{BindAddr: "127.0.0.1", BindPort: externalPort, ProxyBindAddr: "127.0.0.1", Auth: v1.AuthServerConfig{Method: v1.AuthMethodToken, Token: "external-service"}}
	externalConfig.Complete()
	externalService, err := frps.NewFRPServerService(externalConfig, nil)
	require.NoError(t, err)
	externalCtx, cancelExternal := context.WithCancel(context.Background())
	externalDone := make(chan struct{})
	go func() { defer close(externalDone); _ = externalService.Run(externalCtx) }()
	t.Cleanup(func() { cancelExternal(); externalService.Stop(); <-externalDone })
	external := &pb.CreateFRPServerResponse{}
	api("/api/v2/frp/server/create", &pb.CreateFRPServerRequest{Name: "external", ConnectUrls: []string{fmt.Sprintf("tcp://127.0.0.1:%d", externalPort)}, ConfigMode: pb.FRPConfigMode_FRP_CONFIG_MODE_STRUCTURED, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, ServerConfigJson: []byte(`{"auth":{"method":"token","token":"external-service"}}`), DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED}, external)
	tcpService = update(get(tcpService.GetProxy().GetFrpClientProxyId()), &pb.UpdateFRPClientProxyRequest{AgentId: proto.String(agents[0].GetAgent().GetAgentId()), FrpServerId: proto.String(external.GetServer().GetFrpServerId())})
	waitApplied(tcpService)
	require.Eventually(t, func() bool { return probe("tcp", remotePort) }, 30*time.Second, 100*time.Millisecond)
	require.True(t, probe("udp", remotePort))
	require.True(t, httpTraffic())
	// 仅换入口、同时换节点和入口均保留服务身份与其他服务的流量。
	tcpID := tcpService.GetProxy().GetFrpClientProxyId()
	tcpService = update(tcpService, &pb.UpdateFRPClientProxyRequest{AgentId: proto.String(agents[0].GetAgent().GetAgentId()), FrpServerId: proto.String(server.GetFrpServerId())})
	waitApplied(tcpService)
	require.Equal(t, tcpID, tcpService.GetProxy().GetFrpClientProxyId())
	traffic()
	tcpService = update(tcpService, &pb.UpdateFRPClientProxyRequest{AgentId: proto.String(agents[1].GetAgent().GetAgentId()), FrpServerId: proto.String(external.GetServer().GetFrpServerId())})
	waitApplied(tcpService)
	require.Equal(t, tcpID, tcpService.GetProxy().GetFrpClientProxyId())
	traffic()
	// 客户端整体停止后单服务启用不得恢复其运行。
	stoppedClient := &pb.UpdateFRPClientResponse{}
	api("/api/v2/frp/client/update", &pb.UpdateFRPClientRequest{FrpClientId: tcpService.GetClient().GetFrpClientId(), ExpectedVersion: tcpService.GetVersion(), DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED.Enum()}, stoppedClient)
	tcpService = update(get(tcpID), &pb.UpdateFRPClientProxyRequest{Stopped: proto.Bool(false)})
	require.Equal(t, pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED, tcpService.GetClient().GetDesiredState())
	waitApplied(tcpService)
	require.False(t, clientRuntime(tcpService.GetClient().GetFrpClientId()).GetRuntime().GetRunning())
	api("/api/v2/frp/client/update", &pb.UpdateFRPClientRequest{FrpClientId: tcpService.GetClient().GetFrpClientId(), ExpectedVersion: tcpService.GetVersion(), DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING.Enum()}, stoppedClient)
	tcpService = get(tcpID)
	waitApplied(tcpService)
	traffic()
	// HTTP 入口随节点整体停止并恢复；恢复必须复用原端口并重新接受真实流量。
	entryNode := &pb.GetAgentResponse{}
	api("/api/v2/agent/get", &pb.GetAgentRequest{AgentId: agents[0].GetAgent().GetAgentId()}, entryNode)
	api("/api/v2/agent/stop", &pb.StopAgentRequest{AgentId: entryNode.GetAgent().GetAgentId(), ExpectedVersion: entryNode.GetAgent().GetVersion()}, &pb.StopAgentResponse{})
	require.Eventually(t, func() bool {
		runtime := &pb.GetFRPServerRuntimeResponse{}
		api("/api/v2/frp/server/runtime", &pb.GetFRPServerRuntimeRequest{FrpServerId: server.GetFrpServerId()}, runtime)
		return runtime.GetRuntime() != nil && !runtime.GetRuntime().GetRunning()
	}, 10*time.Second, 100*time.Millisecond)
	api("/api/v2/agent/get", &pb.GetAgentRequest{AgentId: agents[0].GetAgent().GetAgentId()}, entryNode)
	api("/api/v2/agent/start", &pb.StartAgentRequest{AgentId: entryNode.GetAgent().GetAgentId(), ExpectedVersion: entryNode.GetAgent().GetVersion()}, &pb.StartAgentResponse{})
	traffic()
	t.Log("HTTP entry: overall node stop/start reused its listeners and restored TCP/UDP/HTTP traffic")
	// Master 不在线时，由节点本地身份和原生 Token 接受一次新的 FRPC 登录。
	offlineCommon := &v1.ClientCommonConfig{}
	require.NoError(t, json.Unmarshal(get(httpService.GetProxy().GetFrpClientProxyId()).GetClient().GetCommonConfigJson(), offlineCommon))
	offlineCommon.Complete()
	offlineRemote := wireGuardTestPort(t)
	offlineProxy := &v1.TCPProxyConfig{ProxyBaseConfig: v1.ProxyBaseConfig{Name: "offline-auth", Type: "tcp", ProxyBackend: v1.ProxyBackend{LocalIP: "127.0.0.1", LocalPort: tcpUpstream.Addr().(*net.TCPAddr).Port}}, RemotePort: offlineRemote}
	offlineProxy.Complete(offlineCommon.User)
	stopMaster()
	offlineClient, err := frpc.NewFRPClientService(offlineCommon, []v1.ProxyConfigurer{offlineProxy}, nil)
	require.NoError(t, err)
	offlineCtx, cancelOffline := context.WithCancel(context.Background())
	offlineDone := make(chan error, 1)
	go func() { offlineDone <- offlineClient.Run(offlineCtx) }()
	stopOffline := sync.OnceFunc(func() {
		cancelOffline()
		select {
		case <-offlineDone:
		case <-time.After(5 * time.Second):
			t.Error("offline client did not close")
		}
	})
	t.Cleanup(stopOffline)
	require.Eventually(t, func() bool { return probe("tcp", offlineRemote) }, 20*time.Second, 100*time.Millisecond, "new local-auth login must work without Master")
	stopOffline()
	t.Log("Master offline: fresh FRPC login with platform identity + native Token and real traffic passed")
	stopMaster = launch("master", "master", masterEnv)
	require.Eventually(t, func() bool {
		response, err := http.Get(apiURL + "/health")
		if err != nil {
			return false
		}
		response.Body.Close()
		return response.StatusCode == 200
	}, 20*time.Second, 100*time.Millisecond)
	traffic()
	// 离线删除后在重连的全量清单中收敛，平台记录删除不能证明旧映射已停止。
	stops[1]()
	udpService = get(udpService.GetProxy().GetFrpClientProxyId())
	deleteService(udpService)
	tcpService = update(get(tcpID), &pb.UpdateFRPClientProxyRequest{AgentId: proto.String(agents[0].GetAgent().GetAgentId()), FrpServerId: proto.String(external.GetServer().GetFrpServerId())})
	waitApplied(tcpService)
	require.Eventually(t, func() bool { return probe("tcp", remotePort) }, 30*time.Second, 100*time.Millisecond)
	stops[1] = launch("agent-1", "agent", []string{"AGENT_ID=" + agents[1].GetAgent().GetAgentId(), "AGENT_SECRET=" + agents[1].GetSecret(), "AGENT_API_URL=" + apiURL, "AGENT_RPC_URL=" + fmt.Sprintf("ws://127.0.0.1:%d/api/v2/wsgrpc", apiPort), "DB_DSN=" + filepath.Join(artifacts, "agent-1.db"), "AGENT_WORKER_WORKERD_WORK_DIR=" + filepath.Join(artifacts, "agent-1-worker")})
	require.Eventually(t, func() bool {
		r := &pb.GetAgentResponse{}
		_, _ = sendFreshRequest(router, token, "/api/v2/agent/get", &pb.GetAgentRequest{AgentId: agents[1].GetAgent().GetAgentId()}, r)
		return r.GetAgent().GetConnection().GetOnline()
	}, 20*time.Second, 100*time.Millisecond)
	require.Eventually(t, func() bool { return !probe("udp", remotePort) }, 10*time.Second, 100*time.Millisecond)
	// 整体停止后新增/启用服务仍不得启动节点。
	node := &pb.GetAgentResponse{}
	api("/api/v2/agent/get", &pb.GetAgentRequest{AgentId: agents[1].GetAgent().GetAgentId()}, node)
	paused := &pb.StopAgentResponse{}
	api("/api/v2/agent/stop", &pb.StopAgentRequest{AgentId: node.GetAgent().GetAgentId(), ExpectedVersion: node.GetAgent().GetVersion()}, paused)
	pausedService := create("paused", "tcp", 1, server.GetFrpServerId(), tcpUpstream.Addr().(*net.TCPAddr).Port, wireGuardTestPort(t))
	pausedService = update(pausedService, &pb.UpdateFRPClientProxyRequest{Stopped: proto.Bool(false)})
	api("/api/v2/agent/get", &pb.GetAgentRequest{AgentId: agents[1].GetAgent().GetAgentId()}, node)
	require.Equal(t, pb.AgentDesiredState_AGENT_DESIRED_STATE_STOPPED, node.GetAgent().GetDesiredState())
	deleteService(pausedService)
	deleteService(get(tcpService.GetProxy().GetFrpClientProxyId()))
	deleteService(get(httpService.GetProxy().GetFrpClientProxyId()))
	clients := &pb.ListFRPClientsResponse{}
	api("/api/v2/frp/client/list", &pb.ListFRPClientsRequest{Page: 1, PageSize: 100}, clients)
	require.Empty(t, clients.GetClients(), "all empty auto clients reclaimed")
	stops[0]()
	stops[1]()
	stopMaster()
	t.Log("service publishing TCP/UDP/HTTP/HTTPS/KCP/QUIC, TLS/WS, shared hot updates, formats, failures, migration, offline deletion and reclaim passed")
}
