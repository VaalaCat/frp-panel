package dao

import (
	"fmt"
	"testing"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/frpconfig"
	v1 "github.com/fatedier/frp/pkg/config/v1"
	"github.com/samber/lo"
	"github.com/sourcegraph/conc/pool"
	"github.com/stretchr/testify/require"
	"gorm.io/datatypes"
	"gorm.io/gorm"
)

func serviceTestSource(name, protocol string, port int) frpconfig.ProxySource {
	return frpconfig.ProxySource{Raw: []byte(fmt.Sprintf(`{"proxies":[{"name":%q,"type":%q,"localIP":"127.0.0.1","localPort":8080,"remotePort":%d}]}`, name, protocol, port)), Format: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON}
}

func TestServiceMultiIngressFilterKeepsTotalAndOwnership(t *testing.T) {
	ctx, owner := newFRPClientConfigTestContext(t)
	for index, id := range []string{"entry-one", "entry-two", "entry-three"} {
		require.NoError(t, NewMutation(ctx).CreateFRPServer(owner, &models.FRPServer{FRPServerID: id, Name: id, ConnectURLs: []string{"tcp://" + id + ".test:7000"}, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING, ConfigMode: models.FRPConfigModeStructured, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, ServerConfig: datatypes.NewJSONType(v1.ServerConfig{BindPort: 7000})}))
		_, err := NewMutation(ctx).CreateFRPService(owner, FRPServicePlacement{AgentID: "a1", FRPServerID: id}, serviceTestSource(id, "tcp", 18080+index), "")
		require.NoError(t, err)
	}
	rows, total, err := NewQuery(ctx).SearchFRPClientProxies(owner, FRPClientProxyFilter{ServiceOnly: true, ServerIDs: []string{"entry-one", "entry-two"}, PageSize: 1})
	require.NoError(t, err)
	require.EqualValues(t, 2, total)
	require.Len(t, rows, 1)
	foreign := &models.UserEntity{UserID: 2, TenantID: owner.GetTenantID()}
	require.NoError(t, NewMutation(ctx).CreateFRPServer(foreign, &models.FRPServer{FRPServerID: "foreign", Name: "foreign", ConnectURLs: []string{"tcp://foreign.test:7000"}, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING, ConfigMode: models.FRPConfigModeStructured, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON}))
	_, _, err = NewQuery(ctx).SearchFRPClientProxies(owner, FRPClientProxyFilter{ServerIDs: []string{"entry-one", "foreign"}})
	require.ErrorIs(t, err, gorm.ErrRecordNotFound)
}

func TestServiceCreateReusesCompatibleAutoClient(t *testing.T) {
	ctx, owner := newFRPClientConfigTestContext(t)
	server := &models.FRPServer{FRPServerID: "entry", Name: "entry", ConnectURLs: []string{"tcp://entry.test:7000"}, ConfigMode: models.FRPConfigModeStructured, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING, ServerConfig: datatypes.NewJSONType(v1.ServerConfig{BindPort: 7000})}
	require.NoError(t, NewMutation(ctx).CreateFRPServer(owner, server))
	placement := FRPServicePlacement{AgentID: "a1", FRPServerID: "entry"}
	created, err := NewMutation(ctx).CreateFRPService(owner, placement, serviceTestSource("one", "tcp", 18080), "")
	require.NoError(t, err)
	require.True(t, created.Client.CreatedByService)
	require.Equal(t, "home@1", created.Client.Name)
	require.EqualValues(t, 1, created.Client.Version)
	second, err := NewMutation(ctx).CreateFRPService(owner, placement, serviceTestSource("two", "udp", 18080), "")
	require.NoError(t, err)
	require.Equal(t, created.Client.FRPClientID, second.Client.FRPClientID)
	require.Equal(t, created.Client.Name, second.Client.Name)
	require.EqualValues(t, 2, second.Client.Version)
	require.Len(t, second.Changes, 1)
	_, err = NewMutation(ctx).CreateFRPService(owner, placement, serviceTestSource("conflict", "tcp", 18080), "")
	require.Error(t, err)
	parent, err := NewQuery(ctx).GetFRPClient(owner, created.Client.FRPClientID)
	require.NoError(t, err)
	require.EqualValues(t, 2, parent.Version)
	parent.DesiredState = pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED
	require.NoError(t, NewMutation(ctx).UpdateFRPClient(owner, 2, parent))
	third, err := NewMutation(ctx).CreateFRPService(owner, placement, serviceTestSource("three", "tcp", 18081), "")
	require.NoError(t, err)
	require.Equal(t, parent.FRPClientID, third.Client.FRPClientID)
	require.Equal(t, pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED, third.Client.DesiredState)
	require.NoError(t, ctx.GetApp().GetDBManager().GetDefaultDB().Exec("CREATE TRIGGER reject_service BEFORE INSERT ON frp_client_proxies BEGIN SELECT RAISE(ABORT, 'write failed'); END").Error)
	server.ConnectURLs = []string{"tcp://new-entry.test:7001"}
	require.NoError(t, NewMutation(ctx).UpdateFRPServer(owner, 1, server))
	_, err = NewMutation(ctx).CreateFRPService(owner, placement, serviceTestSource("failed", "tcp", 18082), "")
	require.Error(t, err)
	clients, total, err := NewQuery(ctx).ListFRPClients(owner, 1, 100, "", nil, nil, nil)
	require.NoError(t, err)
	require.EqualValues(t, 1, total)
	require.Len(t, clients, 1, "failed creation must leave no new pool client")
}

func TestServiceClientNameKeepsNodeAndCustomNameAcrossTunnelSelection(t *testing.T) {
	ctx, owner := newFRPClientConfigTestContext(t)
	server := &models.FRPServer{
		FRPServerID: "hk", Name: "香港网关",
		ConnectURLs:  []string{"tcp://hk.test:7000", "wss://hk.test:7000"},
		ConfigMode:   models.FRPConfigModeStructured,
		ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON,
		DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING,
		ServerConfig: datatypes.NewJSONType(v1.ServerConfig{BindPort: 7000}),
	}
	require.NoError(t, NewMutation(ctx).CreateFRPServer(owner, server))
	url := server.ConnectURLs[1]
	placement := FRPServicePlacement{AgentID: "a1", FRPServerID: "hk", ConnectURL: &url}
	created, err := NewMutation(ctx).CreateFRPService(owner, placement, serviceTestSource("web", "tcp", 18080), "")
	require.NoError(t, err)
	require.Equal(t, "home@1", created.Client.Name)
	require.Equal(t, "wss", created.Client.CommonConfig.Data().Transport.Protocol)
	created.Client.Name = "我的自定义连接器"
	require.NoError(t, NewMutation(ctx).UpdateFRPClient(owner, created.Client.Version, created.Client))
	other, err := NewMutation(ctx).CreateFRPService(owner,
		FRPServicePlacement{AgentID: "a1", FRPServerID: "hk", ConnectURL: lo.ToPtr(server.ConnectURLs[0])},
		serviceTestSource("other", "tcp", 18081), "")
	require.NoError(t, err)
	require.Equal(t, "home@2", other.Client.Name)
	require.NotEqual(t, created.Client.FRPClientID, other.Client.FRPClientID)
	reused, err := NewMutation(ctx).CreateFRPService(owner, placement, serviceTestSource("dns", "udp", 18080), "")
	require.NoError(t, err)
	require.Equal(t, created.Client.FRPClientID, reused.Client.FRPClientID)
	require.Equal(t, "我的自定义连接器", reused.Client.Name)
	nextServer := *server
	nextServer.FRPServerID = "next"
	require.NoError(t, NewMutation(ctx).CreateFRPServer(owner, &nextServer))
	third, err := NewMutation(ctx).CreateFRPService(owner,
		FRPServicePlacement{AgentID: "a1", FRPServerID: "next"}, serviceTestSource("third", "tcp", 18082), "")
	require.NoError(t, err)
	require.Equal(t, "home@3", third.Client.Name)
	require.NoError(t, NewMutation(ctx).CreateAgent(owner, &models.Agent{AgentID: "a2", Name: "branch", Secret: "secret"}))
	otherNode, err := NewMutation(ctx).CreateFRPService(owner,
		FRPServicePlacement{AgentID: "a2", FRPServerID: "hk"}, serviceTestSource("branch", "tcp", 18083), "")
	require.NoError(t, err)
	require.Equal(t, "branch@1", otherNode.Client.Name)
}

func TestServiceMoveKeepsIDAndRollsBack(t *testing.T) {
	ctx, owner := newFRPClientConfigTestContext(t)
	require.NoError(t, NewMutation(ctx).CreateAgent(owner, &models.Agent{AgentID: "a2", Name: "a2", Secret: "secret"}))
	for _, id := range []string{"entry-one", "entry-two"} {
		require.NoError(t, NewMutation(ctx).CreateFRPServer(owner, &models.FRPServer{FRPServerID: id, Name: id, ConnectURLs: []string{"tcp://" + id + ".test:7000"}, ConfigMode: models.FRPConfigModeStructured, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING, ServerConfig: datatypes.NewJSONType(v1.ServerConfig{BindPort: 7000})}))
	}
	first, err := NewMutation(ctx).CreateFRPService(owner, FRPServicePlacement{AgentID: "a1", FRPServerID: "entry-one"}, serviceTestSource("one", "tcp", 18080), "")
	require.NoError(t, err)
	target, err := NewMutation(ctx).CreateFRPService(owner, FRPServicePlacement{AgentID: "a2", FRPServerID: "entry-two"}, serviceTestSource("two", "tcp", 18081), "")
	require.NoError(t, err)
	originalID := first.Proxy.FRPClientProxyID
	changed := serviceTestSource("one", "tcp", 18081)
	placement := FRPServicePlacement{AgentID: "a2", FRPServerID: "entry-two"}
	_, err = NewMutation(ctx).UpdateFRPService(owner, first.Client.FRPClientID, originalID, 1, &placement, &changed, nil, nil)
	require.Error(t, err)
	proxy, parent, err := NewQuery(ctx).GetFRPService(owner, originalID)
	require.NoError(t, err)
	require.Equal(t, first.Client.FRPClientID, proxy.FRPClientID)
	require.EqualValues(t, 1, parent.Version)
	moved, err := NewMutation(ctx).UpdateFRPService(owner, first.Client.FRPClientID, originalID, 1, &placement, nil, nil, nil)
	require.NoError(t, err)
	require.Equal(t, originalID, moved.Proxy.FRPClientProxyID)
	require.Equal(t, target.Client.FRPClientID, moved.Client.FRPClientID)
	require.EqualValues(t, 2, moved.Client.Version)
	require.Len(t, moved.Changes, 2)
	// Match the two numeric versions: stale parent identity must still conflict.
	stopped := true
	_, err = NewMutation(ctx).UpdateFRPService(owner, first.Client.FRPClientID, originalID, 2, nil, nil, &stopped, nil)
	require.ErrorIs(t, err, ErrFRPClientVersionConflict)
	_, err = NewQuery(ctx).GetFRPClient(owner, first.Client.FRPClientID)
	require.ErrorIs(t, err, gorm.ErrRecordNotFound)
	for _, foreign := range []models.UserInfo{&models.UserEntity{UserID: owner.GetUserID() + 1, TenantID: owner.GetTenantID()}, &models.UserEntity{UserID: owner.GetUserID(), TenantID: owner.GetTenantID() + 1}} {
		_, _, err = NewQuery(ctx).GetFRPService(foreign, originalID)
		require.ErrorIs(t, err, gorm.ErrRecordNotFound)
		_, err = NewMutation(ctx).DeleteFRPService(foreign, moved.Client.FRPClientID, originalID, 2)
		require.Error(t, err)
	}
}

func TestServiceReclaimPreservesDependencies(t *testing.T) {
	ctx, owner := newFRPClientConfigTestContext(t)
	require.NoError(t, NewMutation(ctx).CreateFRPServer(owner, &models.FRPServer{FRPServerID: "entry", Name: "entry", ConnectURLs: []string{"tcp://entry.test:7000"}, ConfigMode: models.FRPConfigModeStructured, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING, ServerConfig: datatypes.NewJSONType(v1.ServerConfig{BindPort: 7000})}))
	created, err := NewMutation(ctx).CreateFRPService(owner, FRPServicePlacement{AgentID: "a1", FRPServerID: "entry"}, serviceTestSource("one", "tcp", 18080), "")
	require.NoError(t, err)
	visitor := structuredFRPVisitor(t, "visitor", "visitor")
	parent, err := NewMutation(ctx).CreateFRPClientVisitor(owner, created.Client.FRPClientID, 1, visitor)
	require.NoError(t, err)
	deleted, err := NewMutation(ctx).DeleteFRPService(owner, parent.FRPClientID, created.Proxy.FRPClientProxyID, 2)
	require.NoError(t, err)
	require.Len(t, deleted.Changes, 1)
	require.False(t, deleted.Changes[0].Deleted)
	_, err = NewQuery(ctx).GetFRPClient(owner, parent.FRPClientID)
	require.NoError(t, err, "visitor dependency must preserve automatic client")
	rows, total, err := NewQuery(ctx).SearchFRPClientProxies(owner, FRPClientProxyFilter{ServiceOnly: true})
	require.NoError(t, err)
	require.Empty(t, rows)
	require.Zero(t, total)
}

func TestServiceListenerRulesAcrossExplicitAndAutomaticClients(t *testing.T) {
	ctx, owner := newFRPClientConfigTestContext(t)
	require.NoError(t, NewMutation(ctx).CreateFRPServer(owner, &models.FRPServer{FRPServerID: "entry", Name: "entry", ConnectURLs: []string{"tcp://entry.test:7000"}, ConfigMode: models.FRPConfigModeStructured, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING, ServerConfig: datatypes.NewJSONType(v1.ServerConfig{BindPort: 7000, VhostHTTPPort: 8080})}))
	placement := FRPServicePlacement{AgentID: "a1", FRPServerID: "entry"}
	first, err := NewMutation(ctx).CreateFRPService(owner, placement, serviceTestSource("one", "tcp", 18080), "")
	require.NoError(t, err)
	explicit := structuredFRPClient("manual", v1.ClientCommonConfig{ServerAddr: "entry.test", ServerPort: 7000})
	explicit.AgentID, explicit.FRPServerID = lo.ToPtr("a1"), lo.ToPtr("entry")
	require.NoError(t, NewMutation(ctx).CreateFRPClient(owner, explicit))
	duplicate := structuredFRPProxy(t, "duplicate", "duplicate")
	_, err = NewMutation(ctx).CreateFRPClientProxy(owner, explicit.FRPClientID, 1, duplicate)
	require.Error(t, err, "explicit path cannot bypass an occupied TCP port")
	for _, port := range []int{7000, 8080} {
		_, err = NewMutation(ctx).CreateFRPService(owner, placement, serviceTestSource(fmt.Sprint(port), "tcp", port), "")
		require.Error(t, err)
	}
	_, err = NewMutation(ctx).CreateFRPService(owner, placement, serviceTestSource("udp", "udp", 18080), "")
	require.NoError(t, err)
	http := func(name, location, httpUser, group string) frpconfig.ProxySource {
		return frpconfig.ProxySource{Raw: []byte(fmt.Sprintf(`{"proxies":[{"name":%q,"type":"http","localPort":8080,"customDomains":["WEB.TEST"],"locations":[%q],"routeByHTTPUser":%q,"loadBalancer":{"group":%q,"groupKey":"secret"}}]}`, name, location, httpUser, group)), Format: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON}
	}
	for _, source := range []frpconfig.ProxySource{http("route-one", "/one", "", ""), http("route-two", "/two", "", ""), http("user-route", "/one", "user", ""), http("lb-one", "/lb", "", "group"), http("lb-two", "/lb", "", "group")} {
		_, err = NewMutation(ctx).CreateFRPService(owner, placement, source, "")
		require.NoError(t, err)
	}
	_, err = NewMutation(ctx).CreateFRPService(owner, placement, http("different-group-route", "/other", "", "group"), "")
	require.Error(t, err, "same group must use the same route")
	_, err = NewMutation(ctx).CreateFRPService(owner, placement, http("duplicate-route", "/one", "", ""), "")
	require.Error(t, err)
	got, err := NewQuery(ctx).GetFRPClient(owner, first.Client.FRPClientID)
	require.NoError(t, err)
	require.EqualValues(t, 7, got.Version)
}

func TestServiceManualStartSelectionSurvivesRenameAndRemoval(t *testing.T) {
	ctx, owner := newFRPClientConfigTestContext(t)
	require.NoError(t, NewMutation(ctx).CreateFRPServer(owner, &models.FRPServer{FRPServerID: "entry", Name: "entry", ConnectURLs: []string{"tcp://entry.test:7000"}, ConfigMode: models.FRPConfigModeStructured, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING}))
	client := structuredFRPClient("manual", v1.ClientCommonConfig{})
	client.AgentID, client.FRPServerID = lo.ToPtr("a1"), lo.ToPtr("entry")
	require.NoError(t, NewMutation(ctx).CreateFRPClient(owner, client))
	one := structuredFRPProxy(t, "one", "one")
	_, err := NewMutation(ctx).CreateFRPClientProxy(owner, "manual", 1, one)
	require.NoError(t, err)
	visitor := structuredFRPVisitor(t, "visitor", "visitor")
	_, err = NewMutation(ctx).CreateFRPClientVisitor(owner, "manual", 2, visitor)
	require.NoError(t, err)
	_, err = NewMutation(ctx).UpdateFRPClientCommonConfig(owner, "manual", 3, v1.ClientCommonConfig{Start: []string{"one", "visitor"}})
	require.NoError(t, err)
	renamed := serviceTestSource("renamed", "tcp", 18080)
	result, err := NewMutation(ctx).UpdateFRPService(owner, "manual", "one", 4, nil, &renamed, nil, nil)
	require.NoError(t, err)
	require.Equal(t, []string{"renamed", "visitor"}, result.Client.CommonConfig.Data().Start)
	result, err = NewMutation(ctx).DeleteFRPService(owner, "manual", "one", 5)
	require.NoError(t, err)
	require.Equal(t, []string{"visitor"}, result.Client.CommonConfig.Data().Start)
	require.False(t, result.Changes[0].Deleted)
}

func TestServiceIsolationDependenciesAndConcurrentReclaim(t *testing.T) {
	ctx, owner := newFRPClientConfigTestContext(t)
	db := ctx.GetApp().GetDBManager().GetDefaultDB()
	require.NoError(t, db.AutoMigrate(&models.User{}))
	platformOwner := &models.UserEntity{UserID: owner.GetUserID(), TenantID: owner.GetTenantID(), UserName: "owner", Email: "owner@test", Token: "platform-secret"}
	require.NoError(t, db.Create(&models.User{UserEntity: platformOwner}).Error)
	require.NoError(t, NewMutation(ctx).CreateFRPServer(owner, &models.FRPServer{FRPServerID: "entry", Name: "entry", ConnectURLs: []string{"tcp://entry.test:7000"}, AgentID: lo.ToPtr("a1"), PlatformAuth: true, ConfigMode: models.FRPConfigModeStructured, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING}))
	placement := FRPServicePlacement{AgentID: "a1", FRPServerID: "entry"}
	manual := structuredFRPClient("manual", v1.ClientCommonConfig{})
	manual.AgentID, manual.FRPServerID = lo.ToPtr("a1"), lo.ToPtr("entry")
	require.NoError(t, NewMutation(ctx).CreateFRPClient(owner, manual))
	first, err := NewMutation(ctx).CreateFRPService(owner, placement, serviceTestSource("one", "tcp", 18080), "")
	require.NoError(t, err)
	require.NotEqual(t, "manual", first.Client.FRPClientID)
	require.Equal(t, "platform-secret", first.Client.CommonConfig.Data().Metadatas[defs.FRPAuthTokenKey])
	common := first.Client.CommonConfig.Data()
	common.Transport.PoolCount = 3
	_, err = NewMutation(ctx).UpdateFRPClientCommonConfig(owner, first.Client.FRPClientID, 1, common)
	require.NoError(t, err)
	second, err := NewMutation(ctx).CreateFRPService(owner, placement, serviceTestSource("two", "tcp", 18081), "")
	require.NoError(t, err)
	require.NotEqual(t, first.Client.FRPClientID, second.Client.FRPClientID, "changed transport makes client incompatible")
	for _, foreign := range []models.UserInfo{&models.UserEntity{UserID: owner.GetUserID() + 1, TenantID: owner.GetTenantID()}, &models.UserEntity{UserID: owner.GetUserID(), TenantID: owner.GetTenantID() + 1}} {
		_, err = NewMutation(ctx).CreateFRPService(foreign, placement, serviceTestSource("foreign", "tcp", 18082), "")
		require.Error(t, err)
		rows, total, err := NewQuery(ctx).SearchFRPClientProxies(foreign, FRPClientProxyFilter{ServiceOnly: true})
		require.NoError(t, err)
		require.Empty(t, rows)
		require.Zero(t, total)
		_, err = NewMutation(ctx).UpdateFRPService(foreign, first.Client.FRPClientID, first.Proxy.FRPClientProxyID, 2, &placement, nil, nil, nil)
		require.Error(t, err)
	}
	// Two writers start with the same parent version. A successful new dependency must survive reclamation.
	gate := make(chan struct{})
	workers := pool.New().WithMaxGoroutines(2)
	outcomes := [2]error{}
	visitor := structuredFRPVisitor(t, "concurrent", "concurrent")
	workers.Go(func() {
		<-gate
		_, outcomes[0] = NewMutation(ctx).CreateFRPClientVisitor(owner, second.Client.FRPClientID, 1, visitor)
	})
	workers.Go(func() {
		<-gate
		_, outcomes[1] = NewMutation(ctx).DeleteFRPService(owner, second.Client.FRPClientID, second.Proxy.FRPClientProxyID, 1)
	})
	close(gate)
	workers.Wait()
	require.True(t, outcomes[0] == nil || outcomes[1] == nil)
	require.False(t, outcomes[0] == nil && outcomes[1] == nil)
	if outcomes[0] == nil {
		_, err = NewQuery(ctx).GetFRPClientVisitor(owner, second.Client.FRPClientID, "concurrent")
		require.NoError(t, err)
	} else {
		_, err = NewQuery(ctx).GetFRPClient(owner, second.Client.FRPClientID)
		require.ErrorIs(t, err, gorm.ErrRecordNotFound)
	}
	// A Worker and an out-of-scope protocol both count as real dependencies.
	extra := structuredFRPProxy(t, "worker", "worker")
	extra.Stopped = true
	extra.WorkerID = lo.ToPtr("worker-id")
	extra.FRPClientID = first.Client.FRPClientID
	extra.TenantID = owner.GetTenantID()
	require.NoError(t, db.Create(extra).Error)
	result, err := NewMutation(ctx).DeleteFRPService(owner, first.Client.FRPClientID, first.Proxy.FRPClientProxyID, 2)
	require.NoError(t, err)
	require.False(t, result.Changes[0].Deleted)
	rows, total, err := NewQuery(ctx).SearchFRPClientProxies(owner, FRPClientProxyFilter{ServiceOnly: true, ClientID: first.Client.FRPClientID})
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, extra.FRPClientProxyID, rows[0].FRPClientProxyID)
	require.EqualValues(t, 1, total)
}

func TestServiceKnownListenersAndDynamicRoutes(t *testing.T) {
	ctx, owner := newFRPClientConfigTestContext(t)
	require.NoError(t, NewMutation(ctx).CreateFRPServer(owner, &models.FRPServer{FRPServerID: "entry", Name: "entry", ConnectURLs: []string{"tcp://entry.test:7000"}, ConfigMode: models.FRPConfigModeStructured, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING, ServerConfig: datatypes.NewJSONType(v1.ServerConfig{BindAddr: "127.0.0.1", ProxyBindAddr: "127.0.0.2", BindPort: 7000, VhostHTTPPort: 8080, SubDomainHost: "test"})}))
	placement := FRPServicePlacement{AgentID: "a1", FRPServerID: "entry"}
	_, err := NewMutation(ctx).CreateFRPService(owner, placement, serviceTestSource("collision", "tcp", 8080), "")
	require.Error(t, err, "HTTP listener is on proxy address, independent of control bind address")
	_, err = NewMutation(ctx).CreateFRPService(owner, placement, serviceTestSource("separate", "tcp", 7000), "")
	require.NoError(t, err, "control uses a separate address")
	source := func(name, fields string) frpconfig.ProxySource {
		return frpconfig.ProxySource{Raw: []byte(fmt.Sprintf(`{"proxies":[{"name":%q,"type":"http","localPort":8080,%s}]}`, name, fields)), Format: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON}
	}
	_, err = NewMutation(ctx).CreateFRPService(owner, placement, source("sub", `"subdomain":"web"`), "")
	require.NoError(t, err)
	_, err = NewMutation(ctx).CreateFRPService(owner, placement, source("domain", `"customDomains":["web.test"]`), "")
	require.Error(t, err, "subdomain and custom domain resolve to same route")
	for _, name := range []string{"dynamic-one", "dynamic-two"} {
		_, err = NewMutation(ctx).CreateFRPService(owner, placement, source(name, `"customDomains":["{{ .Envs.SERVICE_DOMAIN }}"]`), "")
		require.NoError(t, err, "node-dependent domains are not determinate conflicts")
	}
}

func TestServiceLastSelectionAllowsLaterDependencyEditing(t *testing.T) {
	ctx, owner := newFRPClientConfigTestContext(t)
	require.NoError(t, NewMutation(ctx).CreateFRPServer(owner, &models.FRPServer{FRPServerID: "entry", Name: "entry", ConnectURLs: []string{"tcp://entry.test:7000"}, ConfigMode: models.FRPConfigModeStructured, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING}))
	first, err := NewMutation(ctx).CreateFRPService(owner, FRPServicePlacement{AgentID: "a1", FRPServerID: "entry"}, serviceTestSource("one", "tcp", 18080), "")
	require.NoError(t, err)
	visitor := structuredFRPVisitor(t, "visitor", "visitor")
	_, err = NewMutation(ctx).CreateFRPClientVisitor(owner, first.Client.FRPClientID, 1, visitor)
	require.NoError(t, err)
	_, err = NewMutation(ctx).UpdateFRPClientCommonConfig(owner, first.Client.FRPClientID, 2, v1.ClientCommonConfig{Start: []string{"one"}})
	require.NoError(t, err)
	_, err = NewMutation(ctx).DeleteFRPService(owner, first.Client.FRPClientID, first.Proxy.FRPClientProxyID, 3)
	require.NoError(t, err)
	_, err = NewMutation(ctx).UpdateFRPClientVisitor(owner, first.Client.FRPClientID, 4, visitor)
	require.NoError(t, err, "selection must not poison future writes")
}

func TestServiceDefaultHTTPRouteAllowsExplicitSlash(t *testing.T) {
	ctx, owner := newFRPClientConfigTestContext(t)
	require.NoError(t, NewMutation(ctx).CreateFRPServer(owner, &models.FRPServer{FRPServerID: "entry", Name: "entry", ConnectURLs: []string{"tcp://entry.test:7000"}, ConfigMode: models.FRPConfigModeStructured, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING}))
	placement := FRPServicePlacement{AgentID: "a1", FRPServerID: "entry"}
	for _, raw := range []string{`{"proxies":[{"name":"default","type":"http","customDomains":["web.test"],"localPort":8080}]}`, `{"proxies":[{"name":"slash","type":"http","customDomains":["web.test"],"locations":["/"],"localPort":8080}]}`} {
		_, err := NewMutation(ctx).CreateFRPService(owner, placement, frpconfig.ProxySource{Raw: []byte(raw), Format: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON}, "")
		require.NoError(t, err)
	}
}

func TestServiceUDPControlListeners(t *testing.T) {
	ctx, owner := newFRPClientConfigTestContext(t)
	require.NoError(t, NewMutation(ctx).CreateFRPServer(owner, &models.FRPServer{FRPServerID: "entry", Name: "entry", ConnectURLs: []string{"tcp://entry.test:7000"}, ConfigMode: models.FRPConfigModeStructured, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING, ServerConfig: datatypes.NewJSONType(v1.ServerConfig{BindAddr: "127.0.0.1", ProxyBindAddr: "127.0.0.1", BindPort: 7000, KCPBindPort: 18080, QUICBindPort: 18081})}))
	placement := FRPServicePlacement{AgentID: "a1", FRPServerID: "entry"}
	for _, port := range []int{18080, 18081} {
		_, err := NewMutation(ctx).CreateFRPService(owner, placement, serviceTestSource(fmt.Sprint(port), "udp", port), "")
		require.Error(t, err)
	}
	_, err := NewMutation(ctx).CreateFRPService(owner, placement, serviceTestSource("tcp-same", "tcp", 18080), "")
	require.NoError(t, err)
}

func TestServiceSelectedRenameCannotBypassListeners(t *testing.T) {
	ctx, owner := newFRPClientConfigTestContext(t)
	require.NoError(t, NewMutation(ctx).CreateFRPServer(owner, &models.FRPServer{FRPServerID: "entry", Name: "entry", ConnectURLs: []string{"tcp://entry.test:7000"}, ConfigMode: models.FRPConfigModeStructured, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING}))
	placement := FRPServicePlacement{AgentID: "a1", FRPServerID: "entry"}
	one, err := NewMutation(ctx).CreateFRPService(owner, placement, serviceTestSource("one", "tcp", 18080), "")
	require.NoError(t, err)
	two, err := NewMutation(ctx).CreateFRPService(owner, placement, serviceTestSource("two", "tcp", 18081), "")
	require.NoError(t, err)
	_, err = NewMutation(ctx).UpdateFRPClientCommonConfig(owner, one.Client.FRPClientID, 2, v1.ClientCommonConfig{Start: []string{"one", "two"}})
	require.NoError(t, err)
	source := serviceTestSource("renamed", "tcp", 18080)
	_, err = NewMutation(ctx).UpdateFRPService(owner, two.Client.FRPClientID, two.Proxy.FRPClientProxyID, 3, nil, &source, nil, nil)
	require.Error(t, err)
	_, parent, err := NewQuery(ctx).GetFRPService(owner, two.Proxy.FRPClientProxyID)
	require.NoError(t, err)
	require.EqualValues(t, 3, parent.Version)
	for _, fields := range []string{`"customDomains":["one.test","two.test"]`, `"customDomains":["one.test"],"locations":["","/api"]`} {
		raw := []byte(`{"proxies":[{"name":"group","type":"http","localPort":8080,"loadBalancer":{"group":"g","groupKey":"secret"},` + fields + `}]}`)
		_, err = NewMutation(ctx).CreateFRPService(owner, placement, frpconfig.ProxySource{Raw: raw, Format: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON}, "")
		require.Error(t, err)
	}
}

func TestServiceStaticRawEntryListeners(t *testing.T) {
	ctx, owner := newFRPClientConfigTestContext(t)
	require.NoError(t, NewMutation(ctx).CreateFRPServer(owner, &models.FRPServer{FRPServerID: "entry", Name: "entry", ConnectURLs: []string{"tcp://entry.test:7000"}, ConfigMode: models.FRPConfigModeRaw, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING, RawConfig: []byte(`{"bindAddr":"127.0.0.1","proxyBindAddr":"127.0.0.1","bindPort":7000,"vhostHTTPPort":8080,"allowPorts":[{"single":18080}]}`)}))
	placement := FRPServicePlacement{AgentID: "a1", FRPServerID: "entry"}
	for _, port := range []int{8080, 18081} {
		_, err := NewMutation(ctx).CreateFRPService(owner, placement, serviceTestSource(fmt.Sprint(port), "tcp", port), "")
		require.Error(t, err)
	}
	_, err := NewMutation(ctx).CreateFRPService(owner, placement, serviceTestSource("allowed", "tcp", 18080), "")
	require.NoError(t, err)
}

func TestServiceAdditionalKnownTCPListeners(t *testing.T) {
	for _, dashboard := range []bool{false, true} {
		ctx, owner := newFRPClientConfigTestContext(t)
		config := v1.ServerConfig{BindAddr: "127.0.0.1", ProxyBindAddr: "127.0.0.1", BindPort: 7000}
		if dashboard {
			config.WebServer = v1.WebServerConfig{Addr: "127.0.0.1", Port: 18080}
		} else {
			config.SSHTunnelGateway.BindPort = 18080
		}
		require.NoError(t, NewMutation(ctx).CreateFRPServer(owner, &models.FRPServer{FRPServerID: "entry", Name: "entry", ConnectURLs: []string{"tcp://entry.test:7000"}, ConfigMode: models.FRPConfigModeStructured, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING, ServerConfig: datatypes.NewJSONType(config)}))
		_, err := NewMutation(ctx).CreateFRPService(owner, FRPServicePlacement{AgentID: "a1", FRPServerID: "entry"}, serviceTestSource("collision", "tcp", 18080), "")
		require.Error(t, err)
	}
}

func TestServiceConnectionSelectionKeepsOtherServices(t *testing.T) {
	ctx, owner := newFRPClientConfigTestContext(t)
	server := &models.FRPServer{
		FRPServerID: "entry", Name: "entry",
		ConnectURLs: datatypes.JSONSlice[string]{"tcp://entry.test:7000", "tcp://10.0.0.2:7000"},
		ConfigMode:  models.FRPConfigModeStructured, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON,
		DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING,
		ServerConfig: datatypes.NewJSONType(v1.ServerConfig{BindPort: 7000}),
	}
	require.NoError(t, NewMutation(ctx).CreateFRPServer(owner, server))
	placement := FRPServicePlacement{AgentID: "a1", FRPServerID: "entry"}
	one, err := NewMutation(ctx).CreateFRPService(owner, placement, serviceTestSource("one", "tcp", 18080), "")
	require.NoError(t, err)
	two, err := NewMutation(ctx).CreateFRPService(owner, placement, serviceTestSource("two", "tcp", 18081), "")
	require.NoError(t, err)
	require.Equal(t, one.Client.FRPClientID, two.Client.FRPClientID)
	placement.ConnectURL = lo.ToPtr("tcp://10.0.0.2:7000")
	moved, err := NewMutation(ctx).UpdateFRPService(owner, one.Client.FRPClientID, one.Proxy.FRPClientProxyID, two.Client.Version, &placement, nil, nil, nil)
	require.NoError(t, err)
	require.Equal(t, one.Proxy.FRPClientProxyID, moved.Proxy.FRPClientProxyID)
	require.NotEqual(t, one.Client.FRPClientID, moved.Client.FRPClientID)
	require.Equal(t, "tcp://10.0.0.2:7000", frpconfig.ClientServerURL(moved.Client.CommonConfig.Data()))
	_, unchanged, err := NewQuery(ctx).GetFRPService(owner, two.Proxy.FRPClientProxyID)
	require.NoError(t, err)
	require.Equal(t, "entry.test", unchanged.CommonConfig.Data().ServerAddr)
	third, err := NewMutation(ctx).CreateFRPService(owner, placement, serviceTestSource("three", "udp", 18081), "")
	require.NoError(t, err)
	require.Equal(t, moved.Client.FRPClientID, third.Client.FRPClientID)
	placement.ConnectURL = lo.ToPtr("tcp://entry.test:7000")
	require.NoError(t, ctx.GetApp().GetDBManager().GetDefaultDB().Exec("CREATE TRIGGER reject_connection_move BEFORE UPDATE ON frp_client_proxies BEGIN SELECT RAISE(ABORT, 'write failed'); END").Error)
	_, err = NewMutation(ctx).UpdateFRPService(owner, third.Client.FRPClientID, moved.Proxy.FRPClientProxyID, third.Client.Version, &placement, nil, nil, nil)
	require.Error(t, err)
	_, kept, err := NewQuery(ctx).GetFRPService(owner, moved.Proxy.FRPClientProxyID)
	require.NoError(t, err)
	require.Equal(t, third.Client.Version, kept.Version)
	require.Equal(t, third.Client.FRPClientID, kept.FRPClientID)
}

func TestServiceRemovedConnectionSnapshotRemainsEditable(t *testing.T) {
	ctx, owner := newFRPClientConfigTestContext(t)
	server := &models.FRPServer{FRPServerID: "entry", Name: "entry", ConnectURLs: datatypes.JSONSlice[string]{"tcp://entry.test:7000"}, ConfigMode: models.FRPConfigModeStructured, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING, ServerConfig: datatypes.NewJSONType(v1.ServerConfig{BindPort: 7000})}
	require.NoError(t, NewMutation(ctx).CreateFRPServer(owner, server))
	placement := FRPServicePlacement{AgentID: "a1", FRPServerID: "entry"}
	one, err := NewMutation(ctx).CreateFRPService(owner, placement, serviceTestSource("one", "tcp", 18080), "")
	require.NoError(t, err)
	server.ConnectURLs = datatypes.JSONSlice[string]{"tcp://new-entry.test:7000"}
	require.NoError(t, NewMutation(ctx).UpdateFRPServer(owner, server.Version, server))
	renamed := serviceTestSource("renamed", "tcp", 18080)
	updated, err := NewMutation(ctx).UpdateFRPService(owner, one.Client.FRPClientID, one.Proxy.FRPClientProxyID, one.Client.Version, &placement, &renamed, nil, nil)
	require.NoError(t, err)
	require.Equal(t, "entry.test", updated.Client.CommonConfig.Data().ServerAddr)
	placement.ConnectURL = lo.ToPtr("tcp://entry.test:7000")
	_, err = NewMutation(ctx).UpdateFRPService(owner, updated.Client.FRPClientID, updated.Proxy.FRPClientProxyID, updated.Client.Version, &placement, nil, nil, nil)
	require.Error(t, err, "explicit selection must validate even when the snapshot matches")
}

func TestServiceNativeHTTPSKeepsIdentityAndRoutes(t *testing.T) {
	ctx, owner := newFRPClientConfigTestContext(t)
	require.NoError(t, NewMutation(ctx).CreateAgent(owner, &models.Agent{AgentID: "a2", Name: "Office", Secret: "secret"}))
	for _, id := range []string{"entry", "next"} {
		require.NoError(t, NewMutation(ctx).CreateFRPServer(owner, &models.FRPServer{FRPServerID: id, Name: id, ConnectURLs: []string{"tcp://" + id + ".test:7000"}, ConfigMode: models.FRPConfigModeStructured, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING, ServerConfig: datatypes.NewJSONType(v1.ServerConfig{BindPort: 7000, VhostHTTPSPort: 8443, SubDomainHost: "apps.example.com"})}))
	}
	placement := FRPServicePlacement{AgentID: "a1", FRPServerID: "entry"}
	source := frpconfig.ProxySource{Raw: []byte(`{"proxies":[{"name":"album","type":"https","subdomain":"album","localIP":"127.0.0.1","localPort":443}]}`), Format: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON}
	created, err := NewMutation(ctx).CreateFRPService(owner, placement, source, "https://album.apps.example.com/photos")
	require.NoError(t, err)
	require.Equal(t, "https", created.Proxy.ProxyType)
	require.Equal(t, "https://album.apps.example.com/photos", created.Proxy.PublicURL)
	_, _, err = NewQuery(ctx).GetFRPService(owner, created.Proxy.FRPClientProxyID)
	require.NoError(t, err)
	rows, total, err := NewQuery(ctx).SearchFRPClientProxies(owner, FRPClientProxyFilter{ServiceOnly: true, ProxyType: "https"})
	require.NoError(t, err)
	require.EqualValues(t, 1, total)
	require.Len(t, rows, 1)
	conflict := frpconfig.ProxySource{Raw: []byte(`{"proxies":[{"name":"alias","type":"https","customDomains":["album.apps.example.com"],"locations":["/else"],"routeByHTTPUser":"other","localPort":443}]}`), Format: source.Format}
	_, err = NewMutation(ctx).CreateFRPService(owner, placement, conflict, "https://album.apps.example.com/else")
	require.Error(t, err, "HTTPS has no path/user route distinction")
	conflict.Raw = []byte(`{"proxies":[{"name":"other","type":"https","customDomains":["other.apps.example.com"],"localPort":443}]}`)
	_, err = NewMutation(ctx).CreateFRPService(owner, placement, conflict, "http://other.apps.example.com")
	require.NoError(t, err, "external protocol may differ from native HTTPS")
	source.Raw = []byte(`{"proxies":[{"name":"album","type":"https","subdomain":"album","localPort":9443}]}`)
	updated, err := NewMutation(ctx).UpdateFRPService(owner, created.Client.FRPClientID, created.Proxy.FRPClientProxyID, 2, nil, &source, nil, nil)
	require.NoError(t, err)
	move := FRPServicePlacement{AgentID: "a2", FRPServerID: "next"}
	moved, err := NewMutation(ctx).UpdateFRPService(owner, updated.Client.FRPClientID, created.Proxy.FRPClientProxyID, updated.Client.Version, &move, nil, nil, nil)
	require.NoError(t, err)
	require.Equal(t, created.Proxy.FRPClientProxyID, moved.Proxy.FRPClientProxyID)
	require.Equal(t, "https", moved.Proxy.ProxyType)
}

func TestServiceCountsMatchOwnedServiceList(t *testing.T) {
	ctx, owner := newFRPClientConfigTestContext(t)
	db := ctx.GetApp().GetDBManager().GetDefaultDB()
	require.NoError(t, NewMutation(ctx).CreateFRPServer(owner, &models.FRPServer{FRPServerID: "entry", Name: "entry", ConnectURLs: []string{"tcp://entry.test:7000"}, ConfigMode: models.FRPConfigModeStructured, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING}))
	for _, id := range []string{"one", "two", "empty", "raw", "foreign"} {
		record := structuredFRPClient(id, v1.ClientCommonConfig{})
		record.AgentID = lo.ToPtr("a1")
		record.FRPServerID = lo.ToPtr("entry")
		record.TenantID = owner.GetTenantID()
		record.OwnerUserID = owner.GetUserID()
		record.Version = 1
		if id == "raw" {
			record.ConfigMode = models.FRPConfigModeRaw
		}
		if id == "foreign" {
			record.OwnerUserID = 2
			record.TenantID = 2
		}
		require.NoError(t, db.Omit("Agent", "FRPServer").Create(record).Error)
	}
	proxies := []*models.FRPClientProxy{
		{FRPClientProxyID: "tcp", TenantID: 1, FRPClientID: "one", Name: "tcp", ProxyType: "tcp"},
		{FRPClientProxyID: "udp", TenantID: 1, FRPClientID: "one", Name: "udp", ProxyType: "udp", Stopped: true},
		{FRPClientProxyID: "https", TenantID: 1, FRPClientID: "two", Name: "https", ProxyType: "https"},
		{FRPClientProxyID: "worker", TenantID: 1, FRPClientID: "one", Name: "worker", ProxyType: "http", WorkerID: lo.ToPtr("worker")},
		{FRPClientProxyID: "raw-proxy", TenantID: 1, FRPClientID: "raw", Name: "raw", ProxyType: "tcp"},
		{FRPClientProxyID: "foreign-proxy", TenantID: 2, FRPClientID: "foreign", Name: "foreign", ProxyType: "http"},
	}
	for _, proxy := range proxies {
		require.NoError(t, db.Create(proxy).Error)
	}
	require.NoError(t, db.Create(&models.FRPClientVisitor{FRPClientVisitorID: "visitor", FRPClientID: "one", TenantID: 1, Name: "visitor", VisitorType: "stcp"}).Error)
	clients, err := NewQuery(ctx).CountFRPServicesByClient(owner, []string{"one", "two", "empty", "raw", "foreign"})
	require.NoError(t, err)
	require.Equal(t, map[string]int64{"one": 3, "two": 1, "empty": 0, "raw": 0, "foreign": 0}, clients)
	servers, err := NewQuery(ctx).CountFRPServicesByServer(owner, []string{"entry", "missing"})
	require.NoError(t, err)
	rows, total, err := NewQuery(ctx).SearchFRPClientProxies(owner, FRPClientProxyFilter{ServiceOnly: true, ServerID: "entry"})
	require.NoError(t, err)
	require.EqualValues(t, 4, total)
	require.Len(t, rows, 4)
	workerRows, workerTotal, err := NewQuery(ctx).SearchFRPClientProxies(owner, FRPClientProxyFilter{ServiceOnly: true, Keyword: "worker", AgentIDs: []string{"a1"}, ServerID: "entry", ProxyType: "http"})
	require.NoError(t, err)
	require.EqualValues(t, 1, workerTotal)
	require.Len(t, workerRows, 1)
	require.Equal(t, "worker", *workerRows[0].WorkerID)
	require.Equal(t, total, servers["entry"])
	require.Zero(t, servers["missing"])
}

// 服务 = 结构化连接器上的全部代理：STCP 这类私有协议，以及没有节点、没有网关的外部连接器上的代理都要算进去。
func TestServiceScopeIncludesPrivateProtocolsAndExternalConnectors(t *testing.T) {
	ctx, owner := newFRPClientConfigTestContext(t)
	require.NoError(t, NewMutation(ctx).CreateFRPServer(owner, &models.FRPServer{FRPServerID: "entry", Name: "entry", ConnectURLs: []string{"tcp://entry.test:7000"}, ConfigMode: models.FRPConfigModeStructured, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING}))
	private, err := NewMutation(ctx).CreateFRPService(owner, FRPServicePlacement{AgentID: "a1", FRPServerID: "entry"}, frpconfig.ProxySource{
		Raw:    []byte(`{"proxies":[{"name":"private-db","type":"stcp","secretKey":"k","localIP":"127.0.0.1","localPort":5432}]}`),
		Format: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON,
	}, "")
	require.NoError(t, err)
	require.NoError(t, NewMutation(ctx).CreateFRPClient(owner, structuredFRPClient("ext", v1.ClientCommonConfig{})))
	_, err = NewMutation(ctx).CreateFRPClientProxy(owner, "ext", 1, structuredFRPProxy(t, "ext-proxy", "ext"))
	require.NoError(t, err)

	names := func(filter FRPClientProxyFilter) []string {
		rows, total, err := NewQuery(ctx).SearchFRPClientProxies(owner, filter)
		require.NoError(t, err)
		require.EqualValues(t, len(rows), total)
		return lo.Map(rows, func(row *models.FRPClientProxy, _ int) string { return row.Name })
	}
	require.Equal(t, []string{"ext", "private-db"}, names(FRPClientProxyFilter{ServiceOnly: true}))
	require.Equal(t, []string{"private-db"}, names(FRPClientProxyFilter{ServiceOnly: true, ProxyType: "stcp"}))

	counts, err := NewQuery(ctx).CountFRPServicesByClient(owner, []string{private.Client.FRPClientID, "ext"})
	require.NoError(t, err)
	require.Equal(t, map[string]int64{private.Client.FRPClientID: 1, "ext": 1}, counts)

	// 列表里出现的服务都能按 ID 取到。
	for _, id := range []string{private.Proxy.FRPClientProxyID, "ext-proxy"} {
		_, _, err = NewQuery(ctx).GetFRPService(owner, id)
		require.NoError(t, err)
	}
}

// 没有节点、没有网关的外部连接器上的服务，和私有协议的服务，都能经服务路径读取、停用、改配置和删除；换绑才要求节点和网关。
func TestServiceMutationsCoverExternalConnectorsAndPrivateProtocols(t *testing.T) {
	ctx, owner := newFRPClientConfigTestContext(t)
	require.NoError(t, NewMutation(ctx).CreateFRPServer(owner, &models.FRPServer{FRPServerID: "entry", Name: "entry", ConnectURLs: []string{"tcp://entry.test:7000"}, ConfigMode: models.FRPConfigModeStructured, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING}))
	require.NoError(t, NewMutation(ctx).CreateFRPClient(owner, structuredFRPClient("ext", v1.ClientCommonConfig{})))
	_, err := NewMutation(ctx).CreateFRPClientProxy(owner, "ext", 1, structuredFRPProxy(t, "ext-proxy", "ext"))
	require.NoError(t, err)

	proxy, client, err := NewQuery(ctx).GetFRPService(owner, "ext-proxy")
	require.NoError(t, err)
	require.Equal(t, "ext", proxy.Name)
	require.Nil(t, client.AgentID)
	require.Nil(t, client.FRPServerID)

	stopped, err := NewMutation(ctx).UpdateFRPService(owner, "ext", "ext-proxy", client.Version, nil, nil, lo.ToPtr(true), nil)
	require.NoError(t, err)
	require.True(t, stopped.Proxy.Stopped)
	require.EqualValues(t, 3, stopped.Client.Version)
	require.Equal(t, []FRPServiceChange{{ClientID: "ext", Version: 3}}, stopped.Changes, "no node to notify, and the connector is kept")

	renamed, err := NewMutation(ctx).UpdateFRPService(owner, "ext", "ext-proxy", stopped.Client.Version, nil, &frpconfig.ProxySource{
		Raw:    []byte(`{"proxies":[{"name":"ext-renamed","type":"tcp","localIP":"127.0.0.1","localPort":9090,"remotePort":19090}]}`),
		Format: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON,
	}, nil, nil)
	require.NoError(t, err)
	require.Equal(t, "ext-renamed", renamed.Proxy.Name)
	require.True(t, renamed.Proxy.Stopped, "editing the source keeps the stopped flag")

	// 换绑要求节点和网关同时给出。
	_, err = NewMutation(ctx).UpdateFRPService(owner, "ext", "ext-proxy", renamed.Client.Version, &FRPServicePlacement{AgentID: "a1"}, nil, nil, nil)
	require.Error(t, err)
	moved, err := NewMutation(ctx).UpdateFRPService(owner, "ext", "ext-proxy", renamed.Client.Version, &FRPServicePlacement{AgentID: "a1", FRPServerID: "entry"}, nil, nil, nil)
	require.NoError(t, err)
	require.NotEqual(t, "ext", moved.Client.FRPClientID)
	require.Equal(t, "a1", lo.FromPtr(moved.Client.AgentID))
	_, err = NewQuery(ctx).GetFRPClient(owner, "ext")
	require.NoError(t, err, "a connector that was not created by a service is never reclaimed")

	_, err = NewMutation(ctx).CreateFRPClientProxy(owner, "ext", 5, structuredFRPProxy(t, "ext-second", "second"))
	require.NoError(t, err)
	_, client, err = NewQuery(ctx).GetFRPService(owner, "ext-second")
	require.NoError(t, err)
	deleted, err := NewMutation(ctx).DeleteFRPService(owner, "ext", "ext-second", client.Version)
	require.NoError(t, err)
	require.Equal(t, []FRPServiceChange{{ClientID: "ext", Version: client.Version + 1}}, deleted.Changes)
	_, err = NewQuery(ctx).GetFRPClient(owner, "ext")
	require.NoError(t, err, "an external connector stays after its last service is deleted")
	_, _, err = NewQuery(ctx).GetFRPService(owner, "ext-second")
	require.ErrorIs(t, err, gorm.ErrRecordNotFound)

	private, err := NewMutation(ctx).CreateFRPService(owner, FRPServicePlacement{AgentID: "a1", FRPServerID: "entry"}, frpconfig.ProxySource{
		Raw:    []byte(`{"proxies":[{"name":"private-db","type":"stcp","secretKey":"k","localIP":"127.0.0.1","localPort":5432}]}`),
		Format: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON,
	}, "")
	require.NoError(t, err)
	privateID := private.Proxy.FRPClientProxyID
	updated, err := NewMutation(ctx).UpdateFRPService(owner, private.Client.FRPClientID, privateID, private.Client.Version, nil, &frpconfig.ProxySource{
		Raw:    []byte(`{"proxies":[{"name":"private-db","type":"stcp","secretKey":"k2","localIP":"127.0.0.1","localPort":5433}]}`),
		Format: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON,
	}, lo.ToPtr(true), nil)
	require.NoError(t, err)
	require.Equal(t, "stcp", updated.Proxy.ProxyType)
	require.True(t, updated.Proxy.Stopped)
	// 私有服务和换绑过来的服务共用同一个自动连接器：删私有服务不回收，删掉最后一个服务才回收。
	require.Equal(t, moved.Client.FRPClientID, private.Client.FRPClientID)
	removed, err := NewMutation(ctx).DeleteFRPService(owner, private.Client.FRPClientID, privateID, updated.Client.Version)
	require.NoError(t, err)
	require.False(t, removed.Changes[0].Deleted)
	last, err := NewMutation(ctx).DeleteFRPService(owner, moved.Client.FRPClientID, "ext-proxy", removed.Client.Version)
	require.NoError(t, err)
	require.True(t, last.Changes[0].Deleted, "deleting the last service reclaims the connector the service created")
}
