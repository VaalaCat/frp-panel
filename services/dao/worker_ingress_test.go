package dao

import (
	"testing"

	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	v1 "github.com/fatedier/frp/pkg/config/v1"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"gorm.io/datatypes"
)

func newWorkerIngressTestContext(t *testing.T) (*app.Context, models.UserInfo, *models.Worker, *models.FRPClient) {
	t.Helper()
	ctx, userInfo := newFRPClientConfigTestContext(t)
	db := ctx.GetApp().GetDBManager().GetDefaultDB()
	require.NoError(t, db.AutoMigrate(&models.Worker{}))
	worker := workerAgentRecord("worker-one", "a1")
	worker.Socket = models.JSON[*pb.Socket]{Data: &pb.Socket{
		Address: proto.String("unix-abstract:worker-one"),
	}}
	require.NoError(t, NewMutation(ctx).CreateWorkerForAgents(userInfo, worker))
	client := structuredFRPClient("client-one", v1.ClientCommonConfig{})
	client.AgentID = proto.String("a1")
	require.NoError(t, NewMutation(ctx).CreateFRPClient(userInfo, client))
	return ctx, userInfo, worker, client
}

func workerIngressProxy(t *testing.T, proxyID, domain string) *models.FRPClientProxy {
	t.Helper()
	config, err := models.NewFRPClientProxyConfig(&v1.HTTPProxyConfig{
		ProxyBaseConfig: v1.ProxyBaseConfig{Name: "worker-http", Type: "http"},
		DomainConfig:    v1.DomainConfig{CustomDomains: []string{domain}},
	})
	require.NoError(t, err)
	return &models.FRPClientProxy{
		FRPClientProxyID: proxyID, Name: config.Name(), ProxyType: config.Type(),
		TypedConfig: datatypes.NewJSONType(config),
	}
}

func TestWorkerIngressUpsertKeepsProxyID(t *testing.T) {
	ctx, userInfo, worker, client := newWorkerIngressTestContext(t)
	mutation := NewMutation(ctx)
	proxy := workerIngressProxy(t, "first-id", "first.example.test")
	saved, err := mutation.CreateWorkerIngress(userInfo, worker.ID, client.FRPClientID, 1, proxy)
	require.NoError(t, err)
	require.EqualValues(t, 2, saved.Version)
	require.Equal(t, worker.ID, *proxy.WorkerID)

	replacement := workerIngressProxy(t, "unused-id", "second.example.test")
	saved, err = mutation.CreateWorkerIngress(userInfo, worker.ID, client.FRPClientID, 2, replacement)
	require.NoError(t, err)
	require.Equal(t, proxy.FRPClientProxyID, replacement.FRPClientProxyID)
	require.EqualValues(t, 3, saved.Version)
	listed, err := NewQuery(ctx).ListWorkerIngresses(userInfo, worker.ID)
	require.NoError(t, err)
	require.Len(t, listed, 1)
	_, err = mutation.CreateWorkerIngress(userInfo, worker.ID, client.FRPClientID, 2, replacement)
	require.ErrorIs(t, err, ErrFRPClientVersionConflict)
}

func TestWorkerIngressRejectsInvalidAssociations(t *testing.T) {
	for _, scenario := range []string{"foreign owner", "foreign tenant", "raw client", "unbound client", "unassigned agent", "invalid socket", "empty socket", "unsupported protocol", "name conflict"} {
		t.Run(scenario, func(t *testing.T) {
			ctx, userInfo, worker, client := newWorkerIngressTestContext(t)
			db := ctx.GetApp().GetDBManager().GetDefaultDB()
			requestedOwner := userInfo
			proxy := workerIngressProxy(t, "ingress", "api.example.test")
			switch scenario {
			case "foreign owner":
				requestedOwner = &models.UserEntity{UserID: userInfo.GetUserID() + 1, TenantID: userInfo.GetTenantID()}
			case "foreign tenant":
				requestedOwner = &models.UserEntity{UserID: userInfo.GetUserID(), TenantID: userInfo.GetTenantID() + 1}
			case "raw client":
				require.NoError(t, db.Model(client).Update("config_mode", models.FRPConfigModeRaw).Error)
			case "unbound client":
				require.NoError(t, db.Model(client).Update("agent_id", nil).Error)
			case "unassigned agent":
				require.NoError(t, db.Model(worker).Association("Agents").Clear())
			case "invalid socket", "empty socket":
				address := "127.0.0.1:8080"
				if scenario == "empty socket" {
					address = "unix-abstract:"
				}
				require.NoError(t, db.Model(worker).Update("socket", models.JSON[*pb.Socket]{Data: &pb.Socket{Address: &address}}).Error)
			case "unsupported protocol":
				config, err := models.NewFRPClientProxyConfig(&v1.UDPProxyConfig{
					ProxyBaseConfig: v1.ProxyBaseConfig{Name: "worker-udp", Type: "udp", ProxyBackend: v1.ProxyBackend{LocalPort: 8080}},
					RemotePort:      18080,
				})
				require.NoError(t, err)
				proxy.TypedConfig = datatypes.NewJSONType(config)
				proxy.ProxyType, proxy.Name = config.Type(), config.Name()
			case "name conflict":
				ordinary := structuredFRPProxy(t, "ordinary", "worker-http")
				var err error
				client, err = NewMutation(ctx).CreateFRPClientProxy(userInfo, client.FRPClientID, 1, ordinary)
				require.NoError(t, err)
			}
			_, err := NewMutation(ctx).CreateWorkerIngress(requestedOwner, worker.ID, client.FRPClientID, client.Version, proxy)
			require.Error(t, err)
			saved, err := NewQuery(ctx).GetFRPClient(userInfo, client.FRPClientID)
			require.NoError(t, err)
			require.Equal(t, client.Version, saved.Version)
			require.Nil(t, proxy.WorkerID)
			proxies, err := NewQuery(ctx).ListWorkerIngresses(userInfo, worker.ID)
			require.NoError(t, err)
			require.Empty(t, proxies)
		})
	}
}

func TestWorkerIngressGenericUpdateKeepsAssociation(t *testing.T) {
	ctx, userInfo, worker, client := newWorkerIngressTestContext(t)
	proxy := workerIngressProxy(t, "ingress", "first.example.test")
	_, err := NewMutation(ctx).CreateWorkerIngress(userInfo, worker.ID, client.FRPClientID, 1, proxy)
	require.NoError(t, err)
	replacement := workerIngressProxy(t, proxy.FRPClientProxyID, "second.example.test")
	replacement.WorkerID = proto.String("forged")
	updated, err := NewMutation(ctx).UpdateFRPClientProxy(userInfo, client.FRPClientID, 2, replacement, nil)
	require.NoError(t, err)
	require.EqualValues(t, 3, updated.Version)
	require.Equal(t, worker.ID, *replacement.WorkerID)
	saved, err := NewQuery(ctx).GetFRPClientProxy(userInfo, client.FRPClientID, proxy.FRPClientProxyID)
	require.NoError(t, err)
	require.Equal(t, replacement, saved)
	config := saved.TypedConfig.Data().Configurer().(*v1.HTTPProxyConfig)
	require.Equal(t, []string{"second.example.test"}, config.CustomDomains)
	require.Equal(t, "@worker-one", config.Plugin.ClientPluginOptions.(*v1.UnixDomainSocketPluginOptions).UnixPath)
	ordinary := structuredFRPProxy(t, "ordinary", "ordinary")
	ordinary.WorkerID = proto.String(worker.ID)
	_, err = NewMutation(ctx).CreateFRPClientProxy(userInfo, client.FRPClientID, 3, ordinary)
	require.Error(t, err)
}

func TestWorkerIngressUniquePairAllowsOrdinaryProxies(t *testing.T) {
	ctx, userInfo, worker, client := newWorkerIngressTestContext(t)
	mutation := NewMutation(ctx)
	for _, name := range []string{"first", "second"} {
		ordinary := structuredFRPProxy(t, name, name)
		var err error
		client, err = mutation.CreateFRPClientProxy(userInfo, client.FRPClientID, client.Version, ordinary)
		require.NoError(t, err)
	}
	proxy := workerIngressProxy(t, "ingress", "api.example.test")
	_, err := mutation.CreateWorkerIngress(userInfo, worker.ID, client.FRPClientID, client.Version, proxy)
	require.NoError(t, err)
	duplicate := *proxy
	duplicate.FRPClientProxyID, duplicate.Name = "duplicate", "other-name"
	require.Error(t, ctx.GetApp().GetDBManager().GetDefaultDB().Create(&duplicate).Error)
}

func TestWorkerIngressRejectsForeignWorkerForOwnedClient(t *testing.T) {
	for _, column := range []string{"user_id", "tenant_id"} {
		t.Run(column, func(t *testing.T) {
			ctx, userInfo, worker, client := newWorkerIngressTestContext(t)
			db := ctx.GetApp().GetDBManager().GetDefaultDB()
			require.NoError(t, db.Model(worker).Update(column, 99).Error)
			proxy := workerIngressProxy(t, "ingress", "api.example.test")
			_, err := NewMutation(ctx).CreateWorkerIngress(userInfo, worker.ID, client.FRPClientID, 1, proxy)
			require.Error(t, err)
			saved, err := NewQuery(ctx).GetFRPClient(userInfo, client.FRPClientID)
			require.NoError(t, err)
			require.EqualValues(t, 1, saved.Version)
			proxies, err := NewQuery(ctx).ListFRPClientProxies(userInfo, client.FRPClientID)
			require.NoError(t, err)
			require.Empty(t, proxies)
			_, err = NewQuery(ctx).ListWorkerIngresses(userInfo, worker.ID)
			require.Error(t, err)
		})
	}
}

func TestWorkerIngressWorkerLifecycle(t *testing.T) {
	ctx, owner, worker, client := newWorkerIngressTestContext(t)
	mutation, query := NewMutation(ctx), NewQuery(ctx)
	require.NoError(t, mutation.CreateAgent(owner, &models.Agent{AgentID: "a2", Name: "second", Secret: "secret"}))
	worker.Agents = append(worker.Agents, models.Agent{AgentID: "a2"})
	_, err := mutation.UpdateWorkerForAgents(owner, worker.Version, worker)
	require.NoError(t, err)
	second := structuredFRPClient("client-two", v1.ClientCommonConfig{})
	second.AgentID = proto.String("a2")
	require.NoError(t, mutation.CreateFRPClient(owner, second))
	for _, c := range []*models.FRPClient{client, second} {
		_, err = mutation.CreateWorkerIngress(owner, worker.ID, c.FRPClientID, 1, workerIngressProxy(t, c.FRPClientID+"-ingress", "api.example.test"))
		require.NoError(t, err)
		_, err = mutation.CreateFRPClientProxy(owner, c.FRPClientID, 2, structuredFRPProxy(t, c.FRPClientID+"-ordinary", "ordinary"))
		require.NoError(t, err)
	}
	affected, err := mutation.DeleteWorkerForAgents(owner, worker.ID, 1)
	require.ErrorIs(t, err, ErrWorkerVersionConflict)
	require.Empty(t, affected)
	worker.Code = "changed"
	affected, err = mutation.UpdateWorkerForAgents(owner, worker.Version, worker)
	require.NoError(t, err)
	require.Empty(t, affected)
	worker.Agents = []models.Agent{{AgentID: "a2"}}
	worker.Socket = models.JSON[*pb.Socket]{Data: &pb.Socket{Address: proto.String("unix-abstract:updated")}}
	affected, err = mutation.UpdateWorkerForAgents(owner, worker.Version, worker)
	require.NoError(t, err)
	require.Len(t, affected, 2)
	for _, c := range affected {
		require.EqualValues(t, 4, c.Version)
	}
	proxies, err := query.ListFRPClientProxies(owner, client.FRPClientID)
	require.NoError(t, err)
	require.Len(t, proxies, 1)
	require.Nil(t, proxies[0].WorkerID)
	saved, err := query.GetFRPClientProxy(owner, second.FRPClientID, second.FRPClientID+"-ingress")
	require.NoError(t, err)
	require.Equal(t, "@updated", saved.TypedConfig.Data().Configurer().(*v1.HTTPProxyConfig).Plugin.ClientPluginOptions.(*v1.UnixDomainSocketPluginOptions).UnixPath)
	affected, err = mutation.DeleteWorkerForAgents(owner, worker.ID, worker.Version)
	require.NoError(t, err)
	require.Len(t, affected, 1)
	require.Equal(t, second.FRPClientID, affected[0].FRPClientID)
	require.EqualValues(t, 5, affected[0].Version)
	proxies, err = query.ListFRPClientProxies(owner, second.FRPClientID)
	require.NoError(t, err)
	require.Len(t, proxies, 1)
	require.Nil(t, proxies[0].WorkerID)
}

func TestWorkerIngressWorkerCascadeRollback(t *testing.T) {
	for _, scenario := range []string{"invalid socket", "remove referenced proxy", "delete referenced proxy"} {
		t.Run(scenario, func(t *testing.T) {
			ctx, owner, worker, client := newWorkerIngressTestContext(t)
			mutation, query := NewMutation(ctx), NewQuery(ctx)
			proxy := workerIngressProxy(t, "ingress", "api.example.test")
			_, err := mutation.CreateWorkerIngress(owner, worker.ID, client.FRPClientID, 1, proxy)
			require.NoError(t, err)
			_, err = mutation.UpdateFRPClientCommonConfig(owner, client.FRPClientID, 2, v1.ClientCommonConfig{Start: []string{proxy.Name}})
			require.NoError(t, err)
			if scenario == "invalid socket" {
				worker.Socket = models.JSON[*pb.Socket]{Data: &pb.Socket{Address: proto.String("127.0.0.1:8080")}}
			} else {
				worker.Agents = nil
			}
			var affected []*models.FRPClient
			if scenario == "delete referenced proxy" {
				affected, err = mutation.DeleteWorkerForAgents(owner, worker.ID, worker.Version)
			} else {
				affected, err = mutation.UpdateWorkerForAgents(owner, worker.Version, worker)
			}
			require.Error(t, err)
			require.Empty(t, affected)
			saved, err := query.GetWorkerForOwner(owner, worker.ID)
			require.NoError(t, err)
			require.EqualValues(t, 1, saved.Version)
			require.Len(t, saved.Agents, 1)
			require.Equal(t, "unix-abstract:worker-one", saved.Socket.Data.GetAddress())
			savedClient, err := query.GetFRPClient(owner, client.FRPClientID)
			require.NoError(t, err)
			require.EqualValues(t, 3, savedClient.Version)
			proxies, err := query.ListWorkerIngresses(owner, worker.ID)
			require.NoError(t, err)
			require.Len(t, proxies, 1)
		})
	}
}

func TestWorkerIngressClientBindingLifecycle(t *testing.T) {
	for _, scenario := range []string{"assigned agent", "other agent", "unbound", "stopped", "referenced proxy rollback"} {
		t.Run(scenario, func(t *testing.T) {
			ctx, owner, worker, client := newWorkerIngressTestContext(t)
			mutation, query := NewMutation(ctx), NewQuery(ctx)
			require.NoError(t, mutation.CreateAgent(owner, &models.Agent{AgentID: "a2", Name: "second", Secret: "secret"}))
			require.NoError(t, mutation.CreateAgent(owner, &models.Agent{AgentID: "a3", Name: "third", Secret: "secret"}))
			worker.Agents = append(worker.Agents, models.Agent{AgentID: "a2"})
			_, err := mutation.UpdateWorkerForAgents(owner, 1, worker)
			require.NoError(t, err)
			if scenario == "stopped" {
				require.NoError(t, ctx.GetApp().GetDBManager().GetDefaultDB().Model(client).Update("desired_state", pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING).Error)
			}
			client, err = mutation.CreateWorkerIngress(owner, worker.ID, client.FRPClientID, 1, workerIngressProxy(t, "ingress", "api.example.test"))
			require.NoError(t, err)
			client, err = mutation.CreateFRPClientProxy(owner, client.FRPClientID, client.Version, structuredFRPProxy(t, "ordinary", "ordinary"))
			require.NoError(t, err)
			switch scenario {
			case "assigned agent":
				client.AgentID = proto.String("a2")
			case "other agent":
				client.AgentID = proto.String("a3")
			case "unbound":
				client.AgentID = nil
			case "stopped":
				client.DesiredState = pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED
			case "referenced proxy rollback":
				client, err = mutation.UpdateFRPClientCommonConfig(owner, client.FRPClientID, client.Version, v1.ClientCommonConfig{Start: []string{"worker-http"}})
				require.NoError(t, err)
				client.AgentID = nil
			}
			version := client.Version
			err = mutation.UpdateFRPClient(owner, version, client)
			saved, readErr := query.GetFRPClient(owner, client.FRPClientID)
			require.NoError(t, readErr)
			if scenario == "referenced proxy rollback" {
				require.Error(t, err)
				require.Equal(t, version, saved.Version)
				require.Equal(t, "a1", *saved.AgentID)
			} else {
				require.NoError(t, err)
				require.Equal(t, version+1, saved.Version)
			}
			proxies, err := query.ListWorkerIngresses(owner, worker.ID)
			require.NoError(t, err)
			if scenario == "other agent" || scenario == "unbound" {
				require.Empty(t, proxies)
			} else {
				require.Len(t, proxies, 1)
				require.Equal(t, "ingress", proxies[0].FRPClientProxyID)
			}
			_, err = query.GetFRPClientProxy(owner, client.FRPClientID, "ordinary")
			require.NoError(t, err)
		})
	}
}

func TestWorkerIngressClientDeletionCleansChildrenAtomically(t *testing.T) {
	ctx, owner, worker, client := newWorkerIngressTestContext(t)
	mutation, query := NewMutation(ctx), NewQuery(ctx)
	client, err := mutation.CreateWorkerIngress(owner, worker.ID, client.FRPClientID, 1, workerIngressProxy(t, "ingress", "api.example.test"))
	require.NoError(t, err)
	client, err = mutation.CreateFRPClientProxy(owner, client.FRPClientID, client.Version, structuredFRPProxy(t, "ordinary", "ordinary"))
	require.NoError(t, err)
	client, err = mutation.CreateFRPClientVisitor(owner, client.FRPClientID, client.Version, structuredFRPVisitor(t, "visitor", "visitor"))
	require.NoError(t, err)
	require.ErrorIs(t, mutation.DeleteFRPClient(owner, client.FRPClientID, 1), ErrFRPClientVersionConflict)
	db := ctx.GetApp().GetDBManager().GetDefaultDB()
	// 子项清理失败也必须回滚父项删除。
	require.NoError(t, db.Exec("CREATE TRIGGER reject_visitor_delete BEFORE DELETE ON frp_client_visitors BEGIN SELECT RAISE(ABORT, 'delete failed'); END").Error)
	require.Error(t, mutation.DeleteFRPClient(owner, client.FRPClientID, client.Version))
	saved, err := query.GetFRPClient(owner, client.FRPClientID)
	require.NoError(t, err)
	require.Equal(t, client.Version, saved.Version)
	proxies, err := query.ListFRPClientProxies(owner, client.FRPClientID)
	require.NoError(t, err)
	require.Len(t, proxies, 2)
	visitors, err := query.ListFRPClientVisitors(owner, client.FRPClientID)
	require.NoError(t, err)
	require.Len(t, visitors, 1)
	require.NoError(t, db.Exec("DROP TRIGGER reject_visitor_delete").Error)
	require.NoError(t, mutation.DeleteFRPClient(owner, client.FRPClientID, client.Version))
	for _, table := range []string{"frp_clients", "frp_client_proxies", "frp_client_visitors"} {
		var count int64
		require.NoError(t, db.Table(table).Where("frp_client_id = ?", client.FRPClientID).Count(&count).Error)
		require.Zero(t, count)
	}
}

func TestWorkerIngressRawConversionDetachesAssociation(t *testing.T) {
	ctx, owner, worker, client := newWorkerIngressTestContext(t)
	mutation, query := NewMutation(ctx), NewQuery(ctx)
	client, err := mutation.CreateWorkerIngress(owner, worker.ID, client.FRPClientID, 1, workerIngressProxy(t, "ingress", "api.example.test"))
	require.NoError(t, err)
	client, err = mutation.ConvertFRPClientConfigMode(owner, client.FRPClientID, client.Version, models.FRPConfigModeRaw)
	require.NoError(t, err)
	require.Contains(t, string(client.RawConfig), "@worker-one")
	proxies, err := query.ListWorkerIngresses(owner, worker.ID)
	require.NoError(t, err)
	require.Empty(t, proxies)
	worker.Socket = models.JSON[*pb.Socket]{Data: &pb.Socket{Address: proto.String("unix-abstract:after")}}
	affected, err := mutation.UpdateWorkerForAgents(owner, worker.Version, worker)
	require.NoError(t, err)
	require.Empty(t, affected)
	saved, err := query.GetFRPClient(owner, client.FRPClientID)
	require.NoError(t, err)
	require.Equal(t, client.RawConfig, saved.RawConfig)
	client, err = mutation.ConvertFRPClientConfigMode(owner, client.FRPClientID, client.Version, models.FRPConfigModeStructured)
	require.NoError(t, err)
	proxies, err = query.ListFRPClientProxies(owner, client.FRPClientID)
	require.NoError(t, err)
	require.Len(t, proxies, 1)
	require.Nil(t, proxies[0].WorkerID)
	require.Equal(t, "@worker-one", proxies[0].TypedConfig.Data().Configurer().(*v1.HTTPProxyConfig).Plugin.ClientPluginOptions.(*v1.UnixDomainSocketPluginOptions).UnixPath)
}

func TestWorkerServiceRejectsSecondIngressOnConnector(t *testing.T) {
	ctx, owner, worker, _ := newWorkerIngressTestContext(t)
	mutation, query := NewMutation(ctx), NewQuery(ctx)
	for _, id := range []string{"entry-a", "entry-b"} {
		require.NoError(t, mutation.CreateFRPServer(owner, &models.FRPServer{FRPServerID: id, Name: id, ConnectURLs: []string{"tcp://" + id + ".test:7000"}, ConfigMode: models.FRPConfigModeStructured, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING, ServerConfig: datatypes.NewJSONType(v1.ServerConfig{BindPort: 7000})}))
	}
	placementA := FRPServicePlacement{AgentID: "a1", FRPServerID: "entry-a", WorkerID: worker.ID}
	placementB := FRPServicePlacement{AgentID: "a1", FRPServerID: "entry-b", WorkerID: worker.ID}
	first, err := mutation.CreateFRPService(owner, placementA, serviceTestSource("one", "tcp", 18080), "")
	require.NoError(t, err)

	_, err = mutation.CreateFRPService(owner, placementA, serviceTestSource("two", "tcp", 18081), "")
	require.ErrorIs(t, err, ErrWorkerIngressExists)
	ingresses, err := query.ListWorkerIngresses(owner, worker.ID)
	require.NoError(t, err)
	require.Len(t, ingresses, 1)

	other, err := mutation.CreateFRPService(owner, placementB, serviceTestSource("three", "tcp", 18082), "")
	require.NoError(t, err)
	_, err = mutation.UpdateFRPService(owner, other.Client.FRPClientID, other.Proxy.FRPClientProxyID, other.Client.Version, &placementA, nil, nil, nil)
	require.ErrorIs(t, err, ErrWorkerIngressExists)
	moved, _, err := query.GetFRPService(owner, other.Proxy.FRPClientProxyID)
	require.NoError(t, err)
	require.Equal(t, other.Client.FRPClientID, moved.FRPClientID)
	require.NotEqual(t, first.Client.FRPClientID, other.Client.FRPClientID)
}
