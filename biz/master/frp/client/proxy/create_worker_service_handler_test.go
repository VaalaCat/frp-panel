package proxy_test

import (
	"testing"

	frpagent "github.com/VaalaCat/frp-panel/biz/agent"
	frpclient "github.com/VaalaCat/frp-panel/biz/master/frp/client"
	frpproxy "github.com/VaalaCat/frp-panel/biz/master/frp/client/proxy"
	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/internal/testutil/frptest"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	v1 "github.com/fatedier/frp/pkg/config/v1"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
)

func TestWorkerServiceUsesAutomaticServiceCreation(t *testing.T) {
	stream := &frptest.NotificationStream{Sent: make(chan *pb.MasterMessage, 16)}
	ctx, owner := frptest.NewContext(t, stream)
	mutation := dao.NewMutation(ctx)
	require.NoError(t, mutation.CreateFRPServer(owner, &models.FRPServer{
		FRPServerID: "entry", Name: "entry", ConnectURLs: []string{"tcp://127.0.0.1:7000"},
		ConfigMode: models.FRPConfigModeStructured, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON,
		DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING,
	}))
	worker := &models.Worker{
		WorkerEntity: &models.WorkerEntity{
			ID: "worker", Name: "worker", Socket: models.JSON[*pb.Socket]{Data: &pb.Socket{Address: proto.String("unix-abstract:worker")}},
		},
		Agents: []models.Agent{{AgentID: "a1"}},
	}
	require.NoError(t, mutation.CreateWorkerForAgents(owner, worker))
	ordinary, err := frpproxy.CreateFRPClientProxy(ctx, &pb.CreateFRPClientProxyRequest{
		AgentId: "a1", FrpServerId: "entry",
		RawConfig:    []byte(`{"proxies":[{"name":"ordinary","type":"tcp","localPort":8080,"remotePort":18080}]}`),
		ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON,
	})
	require.NoError(t, err)
	frptest.RequireClientNotification(t, stream, "a1", ordinary.Proxy.FrpClientId, 1)
	created, err := frpproxy.CreateFRPClientProxy(ctx, &pb.CreateFRPClientProxyRequest{
		AgentId: "a1", FrpServerId: "entry", WorkerId: proto.String(worker.ID),
		PublicUrl:    "https://public.example.test:443/api",
		RawConfig:    []byte(`{"proxies":[{"name":"worker-http","type":"http","customDomains":["api.example.test"],"locations":["/api"],"annotations":{"team":"tools"},"plugin":{"type":"unix_domain_socket","unixPath":"@forged"}}]}`),
		ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON,
	})
	require.NoError(t, err)
	require.Equal(t, worker.ID, created.Proxy.GetWorkerId())
	require.Equal(t, ordinary.Proxy.FrpClientId, created.Proxy.FrpClientId)
	require.Equal(t, "https://public.example.test:443/api", created.Proxy.PublicUrl)
	require.EqualValues(t, 2, created.Version)
	frptest.RequireClientNotification(t, stream, "a1", created.Proxy.FrpClientId, 2)
	got := pullWorkerServiceConfig(t, ctx, created.Proxy.FrpClientId).(*v1.HTTPProxyConfig)
	require.Equal(t, []string{"api.example.test"}, got.CustomDomains)
	require.Equal(t, []string{"/api"}, got.Locations)
	require.Equal(t, "tools", got.Annotations["team"])
	require.Equal(t, "@worker", got.Plugin.ClientPluginOptions.(*v1.UnixDomainSocketPluginOptions).UnixPath)
	services, err := frpproxy.ListFRPClientProxies(ctx, &pb.ListFRPClientProxiesRequest{ServiceOnly: true})
	require.NoError(t, err)
	require.EqualValues(t, 2, services.Total)
	require.Len(t, services.Proxies, 2)
	workerServices, err := frpproxy.ListFRPClientProxies(ctx, &pb.ListFRPClientProxiesRequest{ServiceOnly: true, ProxyType: "http", Keyword: "worker", AgentIds: []string{"a1"}, FrpServerId: "entry"})
	require.NoError(t, err)
	require.Len(t, workerServices.Proxies, 1)
	require.Equal(t, created.Proxy.FrpClientProxyId, workerServices.Proxies[0].FrpClientProxyId)
	listed, err := dao.NewQuery(ctx).ListWorkerIngresses(owner, worker.ID)
	require.NoError(t, err)
	require.Len(t, listed, 1)
	stored, err := dao.NewQuery(ctx).GetFRPClientProxy(owner, created.Proxy.FrpClientId, created.Proxy.FrpClientProxyId)
	require.NoError(t, err)
	require.Equal(t, created.Proxy.PublicUrl, stored.PublicURL)
	read, err := frpproxy.GetFRPClientProxy(ctx, &pb.GetFRPClientProxyRequest{FrpClientProxyId: created.Proxy.FrpClientProxyId})
	require.NoError(t, err)
	require.Equal(t, worker.ID, read.Proxy.GetWorkerId())
	ingresses, err := frpproxy.ListWorkerIngresses(ctx, &pb.ListWorkerIngressesRequest{WorkerId: worker.ID})
	require.NoError(t, err)
	require.Len(t, ingresses.Proxies, 1)
	require.NotEmpty(t, ingresses.Proxies[0].RawConfig)
	require.True(t, proto.Equal(read.Proxy, ingresses.Proxies[0]), "原文入口的结构化投影要和服务详情一致，否则控制台读不出访问地址")
	updated, err := frpproxy.UpdateFRPClientProxy(ctx, &pb.UpdateFRPClientProxyRequest{
		FrpClientId: created.Proxy.FrpClientId, FrpClientProxyId: created.Proxy.FrpClientProxyId, ExpectedVersion: created.Version,
		RawConfig:    []byte(`{"proxies":[{"name":"worker-port","type":"tcp","remotePort":4090,"plugin":{"type":"unix_domain_socket","unixPath":"@forged"}}]}`),
		ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON,
		PublicUrl:    proto.String("tcp://public.example.test:4090"),
	})
	require.NoError(t, err)
	require.Equal(t, worker.ID, updated.Proxy.GetWorkerId())
	require.Equal(t, "tcp", updated.Proxy.ProxyType)
	workerServices, err = frpproxy.ListFRPClientProxies(ctx, &pb.ListFRPClientProxiesRequest{ServiceOnly: true, ProxyType: "tcp", Keyword: "worker", PageSize: 1})
	require.NoError(t, err)
	require.EqualValues(t, 1, workerServices.Total)
	require.Len(t, workerServices.Proxies, 1)
	require.Equal(t, worker.ID, workerServices.Proxies[0].GetWorkerId())
	config := pullWorkerServiceConfig(t, ctx, updated.Proxy.FrpClientId).(*v1.TCPProxyConfig)
	require.Equal(t, 4090, config.RemotePort)
	require.Equal(t, "@worker", config.Plugin.ClientPluginOptions.(*v1.UnixDomainSocketPluginOptions).UnixPath)
	exported, err := frpclient.BuildFRPClientConfig(ctx, &pb.BuildFRPClientConfigRequest{FrpClientId: updated.Proxy.FrpClientId})
	require.NoError(t, err)
	require.Contains(t, string(exported.Config), `"unixPath":"@worker"`)
	require.NotContains(t, string(exported.Config), "@forged")
	frptest.RequireClientNotification(t, stream, "a1", updated.Proxy.FrpClientId, updated.Version)
	_, err = frpproxy.DeleteFRPClientProxy(ctx, &pb.DeleteFRPClientProxyRequest{
		FrpClientId: updated.Proxy.FrpClientId, FrpClientProxyId: updated.Proxy.FrpClientProxyId, ExpectedVersion: updated.Version,
	})
	require.NoError(t, err)
	frptest.RequireClientNotification(t, stream, "a1", updated.Proxy.FrpClientId, updated.Version+1)
	_, err = dao.NewQuery(ctx).GetFRPClientProxy(owner, ordinary.Proxy.FrpClientId, ordinary.Proxy.FrpClientProxyId)
	require.NoError(t, err, "删除 Worker 服务不能删除同连接器的普通服务")
}

func TestWorkerServiceRetainsNodeTemplateAndUpdatesTarget(t *testing.T) {
	stream := &frptest.NotificationStream{Sent: make(chan *pb.MasterMessage, 16)}
	ctx, owner := frptest.NewContext(t, stream)
	mutation := dao.NewMutation(ctx)
	require.NoError(t, mutation.CreateFRPServer(owner, &models.FRPServer{
		FRPServerID: "entry", Name: "entry", ConnectURLs: []string{"tcp://127.0.0.1:7000"},
		ConfigMode: models.FRPConfigModeStructured, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON,
		DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING,
	}))
	worker := &models.Worker{
		WorkerEntity: &models.WorkerEntity{ID: "worker", Name: "worker", Socket: models.JSON[*pb.Socket]{Data: &pb.Socket{Address: proto.String("unix-abstract:worker")}}},
		Agents:       []models.Agent{{AgentID: "a1"}},
	}
	require.NoError(t, mutation.CreateWorkerForAgents(owner, worker))
	created, err := frpproxy.CreateFRPClientProxy(ctx, &pb.CreateFRPClientProxyRequest{
		AgentId: "a1", FrpServerId: "entry", WorkerId: proto.String(worker.ID),
		RawConfig:    []byte("[[proxies]]\nname='worker-template'\ntype='tcp'\nremotePort={{ .Envs.WORKER_PORT }}\nlocalPort=8080\nfutureOption=9007199254740993.0\n[proxies.annotations]\nteam='tools'\n"),
		ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_TOML,
	})
	require.NoError(t, err)
	require.Equal(t, pb.FRPConfigFormat_FRP_CONFIG_FORMAT_TOML, created.Proxy.ConfigFormat)
	require.Contains(t, string(created.Proxy.RawConfig), "{{ .Envs.WORKER_PORT }}")
	require.Contains(t, string(created.Proxy.RawConfig), "9007199254740993.0")
	require.Contains(t, string(created.Proxy.RawConfig), "localPort=8080")
	frptest.RequireClientNotification(t, stream, "a1", created.Proxy.FrpClientId, created.Version)
	worker.Socket.Data.Address = proto.String("unix-abstract:worker-updated")
	clients, err := mutation.UpdateWorkerForAgents(owner, worker.Version, worker)
	require.NoError(t, err)
	require.Len(t, clients, 1)
	require.Equal(t, created.Version+1, clients[0].Version)
	saved, err := dao.NewQuery(ctx).GetFRPClientProxy(owner, created.Proxy.FrpClientId, created.Proxy.FrpClientProxyId)
	require.NoError(t, err)
	require.Equal(t, created.Proxy.RawConfig, saved.RawConfig)
	assigned, err := dao.NewQuery(ctx).GetAgent(owner, "a1")
	require.NoError(t, err)
	_, targets, _, err := dao.NewQuery(ctx).GetFRPClientTargetSnapshot(assigned, saved.FRPClientID)
	require.NoError(t, err)
	require.Equal(t, "unix-abstract:worker-updated", targets[0].WorkerTarget.Socket.Data.GetAddress())
	clients, err = mutation.UpdateWorkerForAgents(owner, worker.Version, worker)
	require.NoError(t, err)
	require.Empty(t, clients, "相同socket不重启连接器")
}

func pullWorkerServiceConfig(t *testing.T, ctx *app.Context, clientID string) v1.ProxyConfigurer {
	t.Helper()
	pulled, err := frpclient.PullFRPClientConfig(ctx, &pb.PullFRPClientConfigRequest{Base: &pb.AgentBase{AgentId: "a1", Secret: "secret"}, FrpClientId: clientID})
	require.NoError(t, err)
	config, err := frpagent.PrepareFRPClientTarget(pulled.Client)
	require.NoError(t, err)
	for _, proxy := range config.Proxies {
		if proxy.GetBaseConfig().Annotations[defs.FrpProxyAnnotationsKey_WorkerId] != "" {
			return proxy
		}
	}
	t.Fatal("missing worker service")
	return nil
}

func TestWorkerServiceInvalidTargetRollsBackAutomaticConnector(t *testing.T) {
	for _, scenario := range []string{"missing", "foreign owner", "unassigned node"} {
		t.Run(scenario, func(t *testing.T) {
			stream := &frptest.NotificationStream{Sent: make(chan *pb.MasterMessage, 16)}
			ctx, owner := frptest.NewContext(t, stream)
			mutation := dao.NewMutation(ctx)
			require.NoError(t, mutation.CreateFRPServer(owner, &models.FRPServer{
				FRPServerID: "entry", Name: "entry", ConnectURLs: []string{"tcp://127.0.0.1:7000"},
				ConfigMode: models.FRPConfigModeStructured, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON,
				DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING,
			}))
			if scenario != "missing" {
				worker := &models.Worker{
					WorkerEntity: &models.WorkerEntity{ID: "worker", Name: "worker", Socket: models.JSON[*pb.Socket]{Data: &pb.Socket{Address: proto.String("unix-abstract:worker")}}},
					Agents:       []models.Agent{{AgentID: "a1"}},
				}
				require.NoError(t, mutation.CreateWorkerForAgents(owner, worker))
				db := ctx.GetApp().GetDBManager().GetDefaultDB()
				if scenario == "foreign owner" {
					require.NoError(t, db.Model(worker).Update("user_id", owner.UserID+1).Error)
				} else {
					require.NoError(t, db.Model(worker).Association("Agents").Clear())
				}
			}
			_, err := frpproxy.CreateFRPClientProxy(ctx, &pb.CreateFRPClientProxyRequest{
				AgentId: "a1", FrpServerId: "entry", WorkerId: proto.String("worker"),
				RawConfig:    []byte(`{"proxies":[{"name":"worker-http","type":"http","customDomains":["api.example.test"],"localPort":8080}]}`),
				ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON,
			})
			require.Error(t, err)
			clients, total, err := dao.NewQuery(ctx).ListFRPClients(owner, 1, 20, "", nil, nil, nil)
			require.NoError(t, err)
			require.Zero(t, total)
			require.Empty(t, clients)
			frptest.RequireNoNotification(t, stream)
		})
	}
}
