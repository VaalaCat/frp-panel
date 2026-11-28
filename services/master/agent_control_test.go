package master

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"sync"
	"testing"
	"time"

	bizagent "github.com/VaalaCat/frp-panel/biz/agent"
	agentbiz "github.com/VaalaCat/frp-panel/biz/master/agent"
	frpclient "github.com/VaalaCat/frp-panel/biz/master/frp/client"
	frpserver "github.com/VaalaCat/frp-panel/biz/master/frp/server"
	"github.com/VaalaCat/frp-panel/conf"
	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/agentrpc"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/VaalaCat/frp-panel/services/frpc"
	"github.com/VaalaCat/frp-panel/services/frps"
	"github.com/VaalaCat/frp-panel/services/rpc"
	"github.com/VaalaCat/frp-panel/services/wg"
	"github.com/VaalaCat/frp-panel/services/workerd"
	"github.com/samber/lo"
	"github.com/sourcegraph/conc"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

func agentSyncUnusedPort(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	port := listener.Addr().(*net.TCPAddr).Port
	require.NoError(t, listener.Close())
	return port
}

type agentSyncMasterClient struct{ client pb.MasterClient }

func (c *agentSyncMasterClient) Call() pb.MasterClient { return c.client }

func TestAgentSyncAssignmentAndDeletionConverge(t *testing.T) {
	master := newFRPRPCTestApp(t)
	client := agentControlClientForServer(t, master)
	owner := &models.UserEntity{UserID: 1, TenantID: 1}
	ctx := app.NewContext(context.WithValue(context.Background(), defs.UserInfoKey, owner), master)
	require.NoError(t, dao.NewMutation(ctx).CreateAgent(owner, &models.Agent{AgentID: "a2", Name: "other", Secret: "other-secret"}))

	type device struct {
		controller    app.AgentController
		manager       app.FRPClientManager
		serverManager app.FRPServerManager
		cancel        context.CancelFunc
	}
	devices := make(map[string]device, 2)
	var workers conc.WaitGroup
	for id, secret := range map[string]string{"a1": "secret", "a2": "other-secret"} {
		instance := app.NewApp()
		cfg := conf.Config{}
		cfg.Agent.ID, cfg.Agent.Secret = id, secret
		instance.SetConfig(cfg)
		instance.SetMasterCli(&agentSyncMasterClient{client: client})
		manager := frpc.NewFRPClientManager()
		instance.SetFRPClientManager(manager)
		serverManager := frps.NewFRPServerManager()
		instance.SetFRPServerManager(serverManager)
		instance.SetWorkersManager(workerd.NewWorkersManager())
		instance.SetWireGuardManager(wg.NewWireGuardManager(instance))
		controller := bizagent.NewAgentController(instance)
		instance.SetAgentController(controller)
		root, cancel := context.WithCancel(context.Background())
		workers.Go(func() { controller.Run(root) })
		devices[id] = device{controller: controller, manager: manager, serverManager: serverManager, cancel: cancel}
	}
	t.Cleanup(func() {
		for _, current := range devices {
			current.cancel()
		}
		workers.Wait()
		for _, current := range devices {
			current.manager.DeleteAll()
			current.serverManager.DeleteAll()
		}
	})

	created, err := frpclient.CreateFRPClient(ctx, &pb.CreateFRPClientRequest{ConfigMode: pb.FRPConfigMode_FRP_CONFIG_MODE_RAW, Name: "one", AgentId: lo.ToPtr("a1"), ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED})
	require.NoError(t, err)
	id := created.Client.FrpClientId
	kept, err := frpclient.CreateFRPClient(ctx, &pb.CreateFRPClientRequest{ConfigMode: pb.FRPConfigMode_FRP_CONFIG_MODE_RAW, Name: "keep", AgentId: lo.ToPtr("a1"), ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED})
	require.NoError(t, err)
	requestSync := func(agentID string) { devices[agentID].controller.RequestSync() }
	requireVersion := func(agentID string, version int64) {
		t.Helper()
		require.Eventually(t, func() bool {
			state, found := devices[agentID].manager.GetRuntimeInfo(id)
			return found && state.AppliedVersion == version
		}, time.Second, time.Millisecond)
	}
	requireMissing := func(agentID string) {
		t.Helper()
		require.Eventually(t, func() bool {
			_, found := devices[agentID].manager.GetRuntimeInfo(id)
			return !found
		}, time.Second, time.Millisecond)
	}

	requestSync("a1")
	requireVersion("a1", 1)
	require.Eventually(t, func() bool {
		state, found := devices["a1"].manager.GetRuntimeInfo(kept.Client.FrpClientId)
		return found && state.AppliedVersion == 1
	}, time.Second, time.Millisecond)
	_, err = frpclient.UpdateFRPClient(ctx, &pb.UpdateFRPClientRequest{FrpClientId: id, ExpectedVersion: 1, AgentId: lo.ToPtr("")})
	require.NoError(t, err)
	requestSync("a1")
	requireMissing("a1")
	_, found := devices["a1"].manager.GetRuntimeInfo(kept.Client.FrpClientId)
	require.True(t, found)
	_, err = frpclient.UpdateFRPClient(ctx, &pb.UpdateFRPClientRequest{FrpClientId: id, ExpectedVersion: 2, AgentId: lo.ToPtr("a1")})
	require.NoError(t, err)
	requestSync("a1")
	requireVersion("a1", 3)
	_, err = frpclient.UpdateFRPClient(ctx, &pb.UpdateFRPClientRequest{FrpClientId: id, ExpectedVersion: 3, AgentId: lo.ToPtr("a2")})
	require.NoError(t, err)
	_, err = frpclient.UpdateFRPClient(ctx, &pb.UpdateFRPClientRequest{FrpClientId: id, ExpectedVersion: 4, AgentId: lo.ToPtr("a1")})
	require.NoError(t, err)
	// A→B→A 连续保存后，迟到和重复触发都只读取 Master 的最新归属。
	requestSync("a2")
	requestSync("a1")
	requestSync("a2")
	requestSync("a1")
	requireMissing("a2")
	requireVersion("a1", 5)
	_, err = frpclient.DeleteFRPClient(ctx, &pb.DeleteFRPClientRequest{FrpClientId: id, ExpectedVersion: 5})
	require.NoError(t, err)
	requestSync("a1")
	requireMissing("a1")
	state, found := devices["a1"].manager.GetRuntimeInfo(kept.Client.FrpClientId)
	require.True(t, found)
	require.EqualValues(t, 1, state.AppliedVersion)

	serverCreated, err := frpserver.CreateFRPServer(ctx, &pb.CreateFRPServerRequest{ConnectUrls: []string{"tcp://entry.test:7000"}, ConfigMode: pb.FRPConfigMode_FRP_CONFIG_MODE_RAW,
		Name: "server", AgentId: lo.ToPtr("a1"), ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON,
		DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED,
	})
	require.NoError(t, err)
	serverID := serverCreated.Server.FrpServerId
	requireServerVersion := func(agentID string, version int64) {
		t.Helper()
		require.Eventually(t, func() bool {
			current, found := devices[agentID].serverManager.GetRuntimeInfo(serverID)
			return found && current.AppliedVersion == version
		}, time.Second, time.Millisecond)
	}
	requireServerMissing := func(agentID string) {
		t.Helper()
		require.Eventually(t, func() bool {
			_, found := devices[agentID].serverManager.GetRuntimeInfo(serverID)
			return !found
		}, time.Second, time.Millisecond)
	}

	requestSync("a1")
	requireServerVersion("a1", 1)
	_, err = frpserver.UpdateFRPServer(ctx, &pb.UpdateFRPServerRequest{FrpServerId: serverID, ExpectedVersion: 1, AgentId: lo.ToPtr("")})
	require.NoError(t, err)
	requestSync("a1")
	requireServerMissing("a1")
	_, err = frpserver.UpdateFRPServer(ctx, &pb.UpdateFRPServerRequest{FrpServerId: serverID, ExpectedVersion: 2, AgentId: lo.ToPtr("a1")})
	require.NoError(t, err)
	requestSync("a1")
	requireServerVersion("a1", 3)
	_, err = frpserver.UpdateFRPServer(ctx, &pb.UpdateFRPServerRequest{FrpServerId: serverID, ExpectedVersion: 3, AgentId: lo.ToPtr("a2")})
	require.NoError(t, err)
	requestSync("a1")
	requestSync("a2")
	requireServerMissing("a1")
	requireServerVersion("a2", 4)
	_, err = frpserver.UpdateFRPServer(ctx, &pb.UpdateFRPServerRequest{FrpServerId: serverID, ExpectedVersion: 4, AgentId: lo.ToPtr("a1")})
	require.NoError(t, err)
	requestSync("a1")
	requestSync("a2")
	requireServerMissing("a2")
	requireServerVersion("a1", 5)
	_, err = frpserver.DeleteFRPServer(ctx, &pb.DeleteFRPServerRequest{FrpServerId: serverID, ExpectedVersion: 5})
	require.NoError(t, err)
	requestSync("a1")
	requireServerMissing("a1")
}

func TestAgentSyncRealInstancesAndControlSurvivesPause(t *testing.T) {
	frpsPort := agentSyncUnusedPort(t)
	upstream, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	var acceptor, echoes conc.WaitGroup
	var activeMu sync.Mutex
	active := make(map[net.Conn]struct{})
	acceptor.Go(func() {
		for {
			conn, err := upstream.Accept()
			if err != nil {
				return
			}
			activeMu.Lock()
			active[conn] = struct{}{}
			activeMu.Unlock()
			echoes.Go(func() {
				defer func() {
					_ = conn.Close()
					activeMu.Lock()
					delete(active, conn)
					activeMu.Unlock()
				}()
				_, _ = io.Copy(conn, conn)
			})
		}
	})
	t.Cleanup(func() {
		_ = upstream.Close()
		acceptor.Wait()
		activeMu.Lock()
		for conn := range active {
			_ = conn.Close()
		}
		activeMu.Unlock()
		echoes.Wait()
	})
	localPort := upstream.Addr().(*net.TCPAddr).Port
	firstPort, secondPort := agentSyncUnusedPort(t), agentSyncUnusedPort(t)
	master := newFRPRPCTestApp(t)
	master.SetFRPClientRuntimeCache(frpc.NewFRPClientRuntimeCache(master.GetControlConnections()))
	master.SetFRPServerRuntimeCache(frps.NewFRPServerRuntimeCache(master.GetControlConnections()))
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	address := listener.Addr().String()
	var servers conc.WaitGroup
	grpcServer := newRpcServer(master, insecure.NewCredentials())
	startServer := func(listener net.Listener) {
		current := grpcServer
		servers.Go(func() { _ = current.Serve(listener) })
	}
	startServer(listener)
	t.Cleanup(func() { grpcServer.Stop(); servers.Wait() })
	conn, err := grpc.NewClient(address, grpc.WithTransportCredentials(insecure.NewCredentials()))
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	client := pb.NewMasterClient(conn)
	owner := &models.UserEntity{UserID: 1, TenantID: 1}
	ctx := app.NewContext(context.WithValue(context.Background(), defs.UserInfoKey, owner), master)
	require.NoError(t, dao.NewMutation(ctx).CreateAgent(owner, &models.Agent{AgentID: "a2", Name: "other", Secret: "other-secret"}))
	serverRaw := []byte(fmt.Sprintf(`{"bindAddr":"127.0.0.1","bindPort":%d,"proxyBindAddr":"127.0.0.1"}`, frpsPort))
	serverResponse, err := frpserver.CreateFRPServer(ctx, &pb.CreateFRPServerRequest{ConnectUrls: []string{"tcp://entry.test:7000"}, ConfigMode: pb.FRPConfigMode_FRP_CONFIG_MODE_RAW,
		Name: "managed", AgentId: lo.ToPtr("a1"), RawConfig: serverRaw,
		ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING,
	})
	require.NoError(t, err)
	managedServer := serverResponse.Server
	create := func(agentID, name string, port int) *pb.FRPClientInfo {
		raw := fmt.Sprintf(`{"serverAddr":"127.0.0.1","serverPort":%d,"loginFailExit":false,"proxies":[{"name":%q,"type":"tcp","localIP":"127.0.0.1","localPort":%d,"remotePort":%d}]}`, frpsPort, name, localPort, port)
		response, err := frpclient.CreateFRPClient(ctx, &pb.CreateFRPClientRequest{ConfigMode: pb.FRPConfigMode_FRP_CONFIG_MODE_RAW, Name: name, AgentId: lo.ToPtr(agentID), RawConfig: []byte(raw), ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING})
		require.NoError(t, err)
		return response.Client
	}
	first, second := create("a1", "one", firstPort), create("a2", "two", secondPort)
	type device struct {
		instance   app.Application
		controller app.AgentController
		handler    app.AgentRPCHandler
		cancel     context.CancelFunc
	}
	devices := make(map[string]device, 2)
	var workers conc.WaitGroup
	for _, identity := range []struct{ id, secret string }{{"a1", "secret"}, {"a2", "other-secret"}} {
		instance := app.NewApp()
		cfg := conf.Config{}
		cfg.Agent.ID, cfg.Agent.Secret = identity.id, identity.secret
		instance.SetConfig(cfg)
		instance.SetMasterCli(&agentSyncMasterClient{client: client})
		instance.SetFRPClientManager(frpc.NewFRPClientManager())
		instance.SetFRPServerManager(frps.NewFRPServerManager())
		instance.SetWorkersManager(workerd.NewWorkersManager())
		instance.SetWireGuardManager(wg.NewWireGuardManager(instance))
		controller := bizagent.NewAgentController(instance)
		instance.SetAgentController(controller)
		handler := agentrpc.NewAgentRPCHandler(instance, identity.id, identity.secret, bizagent.HandleMasterMessage)
		instance.SetAgentRPCHandler(handler)
		root, cancel := context.WithCancel(context.Background())
		devices[identity.id] = device{instance: instance, controller: controller, handler: handler, cancel: cancel}
		workers.Go(handler.Run)
		workers.Go(func() { controller.Run(root) })
	}
	t.Cleanup(func() {
		for _, current := range devices {
			current.cancel()
			current.handler.Stop()
		}
		workers.Wait()
		for _, current := range devices {
			current.instance.GetFRPClientManager().DeleteAll()
			current.instance.GetFRPServerManager().DeleteAll()
		}
	})
	payload := []byte("frp-panel\x00agent\xfftcp-echo")
	forward := func(port int) {
		t.Helper()
		require.Eventually(t, func() bool {
			conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 300*time.Millisecond)
			if err != nil {
				return false
			}
			defer conn.Close()
			_ = conn.SetDeadline(time.Now().Add(300 * time.Millisecond))
			middle := len(payload) / 2
			if _, err = conn.Write(payload[:middle]); err != nil {
				return false
			}
			if _, err = conn.Write(payload[middle:]); err != nil {
				return false
			}
			got := make([]byte, len(payload))
			_, err = io.ReadFull(conn, got)
			return err == nil && bytes.Equal(got, payload)
		}, 10*time.Second, 10*time.Millisecond)
	}
	closed := func(port int) {
		t.Helper()
		require.Eventually(t, func() bool {
			conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 50*time.Millisecond)
			if err == nil {
				conn.Close()
			}
			return err != nil
		}, 5*time.Second, 10*time.Millisecond)
	}
	runtimeMatches := func(id string, applied int64, running bool, proxyReady bool) {
		t.Helper()
		require.Eventually(t, func() bool {
			response, err := frpclient.GetFRPClientRuntime(ctx, &pb.GetFRPClientRuntimeRequest{FrpClientId: id})
			if err != nil || response.Freshness != pb.FRPRuntimeFreshness_FRP_RUNTIME_FRESHNESS_FRESH || response.Runtime == nil {
				return false
			}
			observed := response.Runtime
			if observed.AppliedVersion != applied || observed.Running != running {
				return false
			}
			if !proxyReady {
				return true
			}
			return len(observed.Proxies) == 1 && observed.Proxies[0].GetStatus() == "running" && observed.Proxies[0].GetType() == "tcp" && observed.Proxies[0].GetRemoteAddr() != ""
		}, 10*time.Second, 10*time.Millisecond)
	}
	serverRuntimeMatches := func(applied int64, running bool) {
		t.Helper()
		require.Eventually(t, func() bool {
			response, err := frpserver.GetFRPServerRuntime(ctx, &pb.GetFRPServerRuntimeRequest{FrpServerId: managedServer.FrpServerId})
			return err == nil && response.Freshness == pb.FRPRuntimeFreshness_FRP_RUNTIME_FRESHNESS_FRESH &&
				response.Runtime.GetAppliedVersion() == applied && response.Runtime.GetRunning() == running
		}, 10*time.Second, 10*time.Millisecond)
	}
	ping := func(agentID string) {
		t.Helper()
		pingCtx, stopPing := context.WithTimeout(context.Background(), time.Second)
		defer stopPing()
		response, err := rpc.CallAgent(app.NewContext(pingCtx, master), agentID, pb.Event_EVENT_PING, &pb.CommonRequest{})
		require.NoError(t, err)
		require.Equal(t, pb.Event_EVENT_PONG, response.GetEvent())
	}
	forward(firstPort)
	forward(secondPort)
	for _, agentID := range []string{"a1", "a2"} {
		require.Eventually(t, func() bool { return master.GetControlConnections().AgentConnection(agentID).GetOnline() }, time.Second, time.Millisecond)
	}
	// 周期触发会重新采样 FRP 已建立的代理阶段，配置版本无需变化。
	for _, current := range devices {
		current.controller.RequestReport()
	}
	runtimeMatches(first.FrpClientId, 1, true, true)
	runtimeMatches(second.FrpClientId, 1, true, true)
	serverRuntimeMatches(1, true)
	serverStopped := pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED
	_, err = frpserver.UpdateFRPServer(ctx, &pb.UpdateFRPServerRequest{FrpServerId: managedServer.FrpServerId, ExpectedVersion: 1, DesiredState: &serverStopped})
	require.NoError(t, err)
	closed(firstPort)
	closed(secondPort)
	serverRuntimeMatches(2, false)
	serverRunning := pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING
	_, err = frpserver.UpdateFRPServer(ctx, &pb.UpdateFRPServerRequest{FrpServerId: managedServer.FrpServerId, ExpectedVersion: 2, DesiredState: &serverRunning})
	require.NoError(t, err)
	forward(firstPort)
	forward(secondPort)
	serverRuntimeMatches(3, true)
	stopped := pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED
	_, err = frpclient.UpdateFRPClient(ctx, &pb.UpdateFRPClientRequest{FrpClientId: first.FrpClientId, ExpectedVersion: 1, DesiredState: &stopped})
	require.NoError(t, err)
	closed(firstPort)
	runtimeMatches(first.FrpClientId, 2, false, false)
	forward(secondPort)
	paused, err := agentbiz.StopAgent(ctx, &pb.StopAgentRequest{AgentId: "a1", ExpectedVersion: 1})
	require.NoError(t, err)
	require.EqualValues(t, 2, paused.Agent.Version)
	ping("a1")
	closed(secondPort)
	serverRuntimeMatches(3, false)
	_, err = agentbiz.StartAgent(ctx, &pb.StartAgentRequest{AgentId: "a1", ExpectedVersion: 2})
	require.NoError(t, err)
	closed(firstPort)
	forward(secondPort)
	serverRuntimeMatches(3, true)
	paused, err = agentbiz.StopAgent(ctx, &pb.StopAgentRequest{AgentId: "a2", ExpectedVersion: 1})
	require.NoError(t, err)
	require.EqualValues(t, 2, paused.Agent.Version)
	closed(secondPort)
	runtimeMatches(second.FrpClientId, 1, false, false)
	ping("a2")
	_, err = agentbiz.StartAgent(ctx, &pb.StartAgentRequest{AgentId: "a2", ExpectedVersion: 2})
	require.NoError(t, err)
	forward(secondPort)
	// 只断开控制流，托管业务继续运行；离线保存停止后，重连读取最新状态。
	oldSessions := map[string]string{
		"a1": devices["a1"].handler.GetSessionID(),
		"a2": devices["a2"].handler.GetSessionID(),
	}
	grpcServer.Stop()
	servers.Wait()
	for _, agentID := range []string{"a1", "a2"} {
		require.Eventually(t, func() bool { return !master.GetControlConnections().AgentConnection(agentID).GetOnline() }, time.Second, time.Millisecond)
	}
	responseRuntime, err := frpclient.GetFRPClientRuntime(ctx, &pb.GetFRPClientRuntimeRequest{FrpClientId: second.FrpClientId})
	require.NoError(t, err)
	require.Equal(t, pb.FRPRuntimeFreshness_FRP_RUNTIME_FRESHNESS_STALE, responseRuntime.Freshness)
	serverResponseRuntime, err := frpserver.GetFRPServerRuntime(ctx, &pb.GetFRPServerRuntimeRequest{FrpServerId: managedServer.FrpServerId})
	require.NoError(t, err)
	require.Equal(t, pb.FRPRuntimeFreshness_FRP_RUNTIME_FRESHNESS_STALE, serverResponseRuntime.Freshness)
	forward(secondPort)
	_, err = agentbiz.StopAgent(ctx, &pb.StopAgentRequest{AgentId: "a2", ExpectedVersion: 3})
	require.NoError(t, err)
	// Master 重启保留数据库，重新创建连接容器和运行缓存。
	restarted := app.NewApp()
	restarted.SetDBManager(master.GetDBManager())
	restarted.SetControlConnections(rpc.NewControlConnections())
	restarted.SetAgentRecvMap(&sync.Map{})
	restarted.SetFRPClientRuntimeCache(frpc.NewFRPClientRuntimeCache(restarted.GetControlConnections()))
	restarted.SetFRPServerRuntimeCache(frps.NewFRPServerRuntimeCache(restarted.GetControlConnections()))
	master = restarted
	ctx = app.NewContext(context.WithValue(context.Background(), defs.UserInfoKey, owner), master)
	responseRuntime, err = frpclient.GetFRPClientRuntime(ctx, &pb.GetFRPClientRuntimeRequest{FrpClientId: second.FrpClientId})
	require.NoError(t, err)
	require.Nil(t, responseRuntime.Runtime)
	require.Equal(t, pb.FRPRuntimeFreshness_FRP_RUNTIME_FRESHNESS_UNKNOWN, responseRuntime.Freshness)
	serverResponseRuntime, err = frpserver.GetFRPServerRuntime(ctx, &pb.GetFRPServerRuntimeRequest{FrpServerId: managedServer.FrpServerId})
	require.NoError(t, err)
	require.Nil(t, serverResponseRuntime.Runtime)
	require.Equal(t, pb.FRPRuntimeFreshness_FRP_RUNTIME_FRESHNESS_UNKNOWN, serverResponseRuntime.Freshness)
	listener, err = net.Listen("tcp", address)
	require.NoError(t, err)
	grpcServer = newRpcServer(master, insecure.NewCredentials())
	startServer(listener)
	closed(secondPort)
	runtimeMatches(second.FrpClientId, 1, false, false)
	for _, agentID := range []string{"a1", "a2"} {
		require.Eventually(t, func() bool {
			connection := master.GetControlConnections().AgentConnection(agentID)
			return connection.GetOnline() && connection.GetSessionId() != oldSessions[agentID]
		}, time.Second, time.Millisecond)
	}
	serverRuntimeMatches(3, true)
	_, err = agentbiz.StartAgent(ctx, &pb.StartAgentRequest{AgentId: "a2", ExpectedVersion: 4})
	require.NoError(t, err)
	forward(secondPort)
	_, err = frpserver.UpdateFRPServer(ctx, &pb.UpdateFRPServerRequest{FrpServerId: managedServer.FrpServerId, ExpectedVersion: 3, AgentId: lo.ToPtr("a2")})
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		_, found := devices["a1"].instance.GetFRPServerManager().GetRuntimeInfo(managedServer.FrpServerId)
		return !found
	}, time.Second, time.Millisecond)
	require.Eventually(t, func() bool {
		state, found := devices["a2"].instance.GetFRPServerManager().GetRuntimeInfo(managedServer.FrpServerId)
		return found && state.AppliedVersion == 4 && state.Running
	}, 10*time.Second, 10*time.Millisecond)
	forward(secondPort)
	serverRuntimeMatches(4, true)
	_, err = frpserver.UpdateFRPServer(ctx, &pb.UpdateFRPServerRequest{FrpServerId: managedServer.FrpServerId, ExpectedVersion: 4, AgentId: lo.ToPtr("")})
	require.NoError(t, err)
	closed(secondPort)
	require.Eventually(t, func() bool {
		_, found := devices["a2"].instance.GetFRPServerManager().GetRuntimeInfo(managedServer.FrpServerId)
		return !found
	}, time.Second, time.Millisecond)
	_, err = frpserver.UpdateFRPServer(ctx, &pb.UpdateFRPServerRequest{FrpServerId: managedServer.FrpServerId, ExpectedVersion: 5, AgentId: lo.ToPtr("a1")})
	require.NoError(t, err)
	forward(secondPort)
	_, err = frpclient.DeleteFRPClient(ctx, &pb.DeleteFRPClientRequest{FrpClientId: second.FrpClientId, ExpectedVersion: 1})
	require.NoError(t, err)
	closed(secondPort)
	require.Eventually(t, func() bool {
		_, found := devices["a2"].instance.GetFRPClientManager().GetRuntimeInfo(second.FrpClientId)
		return !found
	}, time.Second, time.Millisecond)
	_, found := devices["a1"].instance.GetFRPClientManager().GetRuntimeInfo(first.FrpClientId)
	require.True(t, found)
	_, err = frpserver.DeleteFRPServer(ctx, &pb.DeleteFRPServerRequest{FrpServerId: managedServer.FrpServerId, ExpectedVersion: 6})
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		_, found := devices["a1"].instance.GetFRPServerManager().GetRuntimeInfo(managedServer.FrpServerId)
		return !found
	}, time.Second, time.Millisecond)
	require.Eventually(t, func() bool {
		listener, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", frpsPort))
		if err != nil {
			return false
		}
		return listener.Close() == nil
	}, time.Second, time.Millisecond)
}
