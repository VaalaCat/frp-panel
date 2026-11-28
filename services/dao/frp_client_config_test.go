package dao

import (
	"fmt"
	"testing"

	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	v1 "github.com/fatedier/frp/pkg/config/v1"
	"github.com/sourcegraph/conc/pool"
	"github.com/stretchr/testify/require"
	"gorm.io/datatypes"
	"gorm.io/gorm"
)

func newFRPClientConfigTestContext(t *testing.T) (*app.Context, models.UserInfo) {
	t.Helper()
	ctx, owner := newFRPClientTestContext(t)
	require.NoError(t, ctx.GetApp().GetDBManager().GetDefaultDB().AutoMigrate(
		&models.FRPClientProxy{}, &models.FRPClientVisitor{}, &models.FRPServer{},
	))
	return ctx, owner
}

func structuredFRPClient(id string, common v1.ClientCommonConfig) *models.FRPClient {
	return &models.FRPClient{
		FRPClientID: id, Name: id, ConfigMode: models.FRPConfigModeStructured,
		CommonConfig: datatypes.NewJSONType(common), ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON,
		DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED,
	}
}

func structuredFRPProxy(t *testing.T, id, name string) *models.FRPClientProxy {
	t.Helper()
	config, err := models.NewFRPClientProxyConfig(&v1.TCPProxyConfig{
		ProxyBaseConfig: v1.ProxyBaseConfig{
			Name: name, Type: string(v1.ProxyTypeTCP),
			Transport:    v1.ProxyTransport{BandwidthLimitMode: "client"},
			ProxyBackend: v1.ProxyBackend{LocalIP: "127.0.0.1", LocalPort: 8080},
		},
		RemotePort: 18080,
	})
	require.NoError(t, err)
	return &models.FRPClientProxy{
		FRPClientProxyID: id, Name: config.Name(), ProxyType: config.Type(),
		TypedConfig: datatypes.NewJSONType(config),
	}
}

func structuredFRPVisitor(t *testing.T, id, name string) *models.FRPClientVisitor {
	t.Helper()
	config, err := models.NewFRPClientVisitorConfig(&v1.STCPVisitorConfig{VisitorBaseConfig: v1.VisitorBaseConfig{
		Name: name, Type: string(v1.VisitorTypeSTCP), ServerName: "server", SecretKey: "secret", BindPort: 19000,
	}})
	require.NoError(t, err)
	return &models.FRPClientVisitor{
		FRPClientVisitorID: id, Name: config.Name(), VisitorType: config.Type(),
		TypedConfig: datatypes.NewJSONType(config),
	}
}

func TestFRPClientConfigQueriesEnforceParentOwnership(t *testing.T) {
	ctx, owner := newFRPClientConfigTestContext(t)
	foreign := &models.UserEntity{UserID: 2, TenantID: owner.GetTenantID()}
	require.NoError(t, NewMutation(ctx).CreateFRPClient(owner, structuredFRPClient("owned", v1.ClientCommonConfig{})))
	require.NoError(t, NewMutation(ctx).CreateFRPClient(owner, structuredFRPClient("other", v1.ClientCommonConfig{})))
	require.NoError(t, NewMutation(ctx).CreateFRPClient(foreign, structuredFRPClient("foreign", v1.ClientCommonConfig{})))

	proxyB := structuredFRPProxy(t, "b", "proxy-b")
	_, err := NewMutation(ctx).CreateFRPClientProxy(owner, "owned", 1, proxyB)
	require.NoError(t, err)
	proxyA := structuredFRPProxy(t, "a", "proxy-a")
	_, err = NewMutation(ctx).CreateFRPClientProxy(owner, "owned", 2, proxyA)
	require.NoError(t, err)
	visitor := structuredFRPVisitor(t, "visitor", "visitor")
	_, err = NewMutation(ctx).CreateFRPClientVisitor(owner, "owned", 3, visitor)
	require.NoError(t, err)

	proxies, err := NewQuery(ctx).ListFRPClientProxies(owner, "owned")
	require.NoError(t, err)
	require.Equal(t, []string{"a", "b"}, []string{proxies[0].FRPClientProxyID, proxies[1].FRPClientProxyID})
	visitors, err := NewQuery(ctx).ListFRPClientVisitors(owner, "owned")
	require.NoError(t, err)
	require.Len(t, visitors, 1)
	empty, err := NewQuery(ctx).ListFRPClientProxies(owner, "other")
	require.NoError(t, err)
	require.Empty(t, empty)

	for _, lookup := range []func() error{
		func() error {
			_, err := NewQuery(ctx).GetFRPClientProxy(owner, "other", proxyA.FRPClientProxyID)
			return err
		},
		func() error {
			_, err := NewQuery(ctx).GetFRPClientProxy(foreign, "owned", proxyA.FRPClientProxyID)
			return err
		},
		func() error { _, err := NewQuery(ctx).ListFRPClientVisitors(foreign, "owned"); return err },
	} {
		require.ErrorIs(t, lookup(), gorm.ErrRecordNotFound)
	}
}

func TestFRPClientConfigMutationsAreAtomic(t *testing.T) {
	ctx, owner := newFRPClientConfigTestContext(t)
	require.NoError(t, NewMutation(ctx).CreateFRPClient(owner, structuredFRPClient("client", v1.ClientCommonConfig{})))

	client, err := NewMutation(ctx).UpdateFRPClientCommonConfig(owner, "client", 1, v1.ClientCommonConfig{ServerAddr: "frps.example.test"})
	require.NoError(t, err)
	require.EqualValues(t, 2, client.Version)

	proxy := structuredFRPProxy(t, "proxy", "proxy")
	proxy.TenantID = 99
	proxy.FRPClientID = "wrong"
	client, err = NewMutation(ctx).CreateFRPClientProxy(owner, "client", 2, proxy)
	require.NoError(t, err)
	require.EqualValues(t, 3, client.Version)
	require.Equal(t, owner.GetTenantID(), proxy.TenantID)
	require.Equal(t, "client", proxy.FRPClientID)

	visitor := structuredFRPVisitor(t, "visitor", "visitor")
	visitor.TenantID = 99
	visitor.FRPClientID = "wrong"
	client, err = NewMutation(ctx).CreateFRPClientVisitor(owner, "client", 3, visitor)
	require.NoError(t, err)
	require.EqualValues(t, 4, client.Version)
	require.Equal(t, owner.GetTenantID(), visitor.TenantID)
	require.Equal(t, "client", visitor.FRPClientID)

	duplicate := structuredFRPProxy(t, "duplicate", "proxy")
	_, err = NewMutation(ctx).CreateFRPClientProxy(owner, "client", 4, duplicate)
	require.Error(t, err)
	saved, loadErr := NewQuery(ctx).GetFRPClient(owner, "client")
	require.NoError(t, loadErr)
	require.EqualValues(t, 4, saved.Version)

	mismatch := structuredFRPProxy(t, "mismatch", "mismatch")
	mismatch.ProxyType = string(v1.ProxyTypeUDP)
	_, err = NewMutation(ctx).CreateFRPClientProxy(owner, "client", 4, mismatch)
	require.ErrorContains(t, err, "does not match")
	saved, loadErr = NewQuery(ctx).GetFRPClient(owner, "client")
	require.NoError(t, loadErr)
	require.EqualValues(t, 4, saved.Version)

	raw := frpClientRecord("raw")
	require.NoError(t, NewMutation(ctx).CreateFRPClient(owner, raw))
	_, err = NewMutation(ctx).UpdateFRPClientCommonConfig(owner, "raw", 1, v1.ClientCommonConfig{})
	require.ErrorContains(t, err, "not structured")
	raw, loadErr = NewQuery(ctx).GetFRPClient(owner, "raw")
	require.NoError(t, loadErr)
	require.EqualValues(t, 1, raw.Version)
}

func TestFRPClientConfigConcurrentVersionAndDependentDelete(t *testing.T) {
	ctx, owner := newFRPClientConfigTestContext(t)
	require.NoError(t, NewMutation(ctx).CreateFRPClient(owner, structuredFRPClient("race", v1.ClientCommonConfig{})))
	workers := pool.NewWithResults[error]().WithMaxGoroutines(4)
	for i := range 4 {
		workers.Go(func() error {
			_, err := NewMutation(ctx).UpdateFRPClientCommonConfig(owner, "race", 1, v1.ClientCommonConfig{ServerAddr: fmt.Sprintf("frps-%d.example.test", i)})
			return err
		})
	}
	successes := 0
	for _, err := range workers.Wait() {
		if err == nil {
			successes++
		} else {
			require.ErrorIs(t, err, ErrFRPClientVersionConflict)
		}
	}
	require.Equal(t, 1, successes)

	require.NoError(t, NewMutation(ctx).CreateFRPClient(owner, structuredFRPClient("dependent", v1.ClientCommonConfig{Start: []string{"proxy"}})))
	proxy := structuredFRPProxy(t, "dep-proxy", "proxy")
	client, err := NewMutation(ctx).CreateFRPClientProxy(owner, "dependent", 1, proxy)
	require.NoError(t, err)
	require.EqualValues(t, 2, client.Version)
	_, err = NewMutation(ctx).DeleteFRPClientProxy(owner, "dependent", proxy.FRPClientProxyID, 2)
	require.NoError(t, err)
	client, loadErr := NewQuery(ctx).GetFRPClient(owner, "dependent")
	require.NoError(t, loadErr)
	require.EqualValues(t, 3, client.Version)
	require.Equal(t, []string{"proxy"}, client.CommonConfig.Data().Start)
	_, loadErr = NewQuery(ctx).GetFRPClientProxy(owner, "dependent", proxy.FRPClientProxyID)
	require.ErrorIs(t, loadErr, gorm.ErrRecordNotFound)
}

func TestFRPServerStructuredConfigMutation(t *testing.T) {
	ctx, owner := newFRPClientConfigTestContext(t)
	server := &models.FRPServer{
		FRPServerID: "server", Name: "server", ConfigMode: models.FRPConfigModeStructured,
		ServerConfig: datatypes.NewJSONType(v1.ServerConfig{BindPort: 7000}),
		ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_STOPPED,
	}
	require.NoError(t, NewMutation(ctx).CreateFRPServer(owner, server))
	updated, err := NewMutation(ctx).UpdateFRPServerStructuredConfig(owner, "server", 1, v1.ServerConfig{BindPort: 7001})
	require.NoError(t, err)
	require.EqualValues(t, 2, updated.Version)
	require.Equal(t, 7001, updated.ServerConfig.Data().BindPort)

	_, err = NewMutation(ctx).UpdateFRPServerStructuredConfig(owner, "server", 1, v1.ServerConfig{BindPort: 7002})
	require.ErrorIs(t, err, ErrFRPServerVersionConflict)
	_, err = NewMutation(ctx).UpdateFRPServerStructuredConfig(owner, "server", 2, v1.ServerConfig{BindPort: -1})
	require.Error(t, err)
	reloaded, loadErr := NewQuery(ctx).GetFRPServer(owner, "server")
	require.NoError(t, loadErr)
	require.EqualValues(t, 2, reloaded.Version)
	require.Equal(t, 7001, reloaded.ServerConfig.Data().BindPort)
}

func TestFRPBindingsRejectAgentDeletionAtDatabaseBoundary(t *testing.T) {
	for _, kind := range []string{"client", "server"} {
		t.Run(kind, func(t *testing.T) {
			ctx, owner := newFRPClientConfigTestContext(t)
			db := ctx.GetApp().GetDBManager().GetDefaultDB()
			require.NoError(t, db.Exec("PRAGMA foreign_keys = ON").Error)
			agentID := "a1"
			if kind == "client" {
				client := structuredFRPClient("bound", v1.ClientCommonConfig{})
				client.AgentID = &agentID
				require.NoError(t, NewMutation(ctx).CreateFRPClient(owner, client))
			} else {
				server := rawFRPServer("bound", []byte(`{}`))
				server.AgentID = &agentID
				require.NoError(t, NewMutation(ctx).CreateFRPServer(owner, server))
			}
			require.Error(t, db.Where("agent_id = ?", agentID).Delete(&models.Agent{}).Error, "foreign key must reject deletes even if a concurrent binding evades the earlier count")
			var agent models.Agent
			require.NoError(t, db.First(&agent, "agent_id = ?", agentID).Error)
			if kind == "client" {
				require.NoError(t, db.Model(&models.FRPClient{}).Where("frp_client_id = ?", "bound").Update("agent_id", nil).Error)
			} else {
				require.NoError(t, db.Model(&models.FRPServer{}).Where("frp_server_id = ?", "bound").Update("agent_id", nil).Error)
			}
			require.NoError(t, db.Where("agent_id = ?", agentID).Delete(&models.Agent{}).Error)
		})
	}
}

func TestFRPClientProxyStoppedMutationsRespectOwnerTenantAndVersion(t *testing.T) {
	ctx, owner := newFRPClientConfigTestContext(t)
	require.NoError(t, NewMutation(ctx).CreateFRPClient(owner, structuredFRPClient("client", v1.ClientCommonConfig{})))
	proxy := structuredFRPProxy(t, "proxy", "proxy")
	_, err := NewMutation(ctx).CreateFRPClientProxy(owner, "client", 1, proxy)
	require.NoError(t, err)
	proxy.Stopped = true
	for _, other := range []models.UserInfo{&models.UserEntity{UserID: owner.GetUserID() + 1, TenantID: owner.GetTenantID()}, &models.UserEntity{UserID: owner.GetUserID(), TenantID: owner.GetTenantID() + 1}} {
		_, err = NewMutation(ctx).UpdateFRPClientProxy(other, "client", 2, proxy, nil)
		require.ErrorIs(t, err, gorm.ErrRecordNotFound)
	}
	stopped, err := NewMutation(ctx).UpdateFRPClientProxy(owner, "client", 2, proxy, nil)
	require.NoError(t, err)
	require.EqualValues(t, 3, stopped.Version)
	saved, err := NewQuery(ctx).GetFRPClientProxy(owner, "client", "proxy")
	require.NoError(t, err)
	require.True(t, saved.Stopped)
	proxy.Stopped = false
	_, err = NewMutation(ctx).UpdateFRPClientProxy(owner, "client", 2, proxy, nil)
	require.ErrorIs(t, err, ErrFRPClientVersionConflict)
	saved, err = NewQuery(ctx).GetFRPClientProxy(owner, "client", "proxy")
	require.NoError(t, err)
	require.True(t, saved.Stopped)
	started, err := NewMutation(ctx).UpdateFRPClientProxy(owner, "client", 3, proxy, nil)
	require.NoError(t, err)
	require.EqualValues(t, 4, started.Version)
	require.False(t, proxy.Stopped)
	raw := rawFRPClient("raw", convertibleClientJSON)
	require.NoError(t, NewMutation(ctx).CreateFRPClient(owner, raw))
	_, err = NewMutation(ctx).UpdateFRPClientProxy(owner, "raw", 1, proxy, nil)
	require.ErrorContains(t, err, "not structured")
}

func TestFRPBindingDoesNotSaveEmbeddedAgent(t *testing.T) {
	ctx, owner := newFRPClientConfigTestContext(t)
	agentID := "a1"
	injected := &models.Agent{AgentID: "unvalidated", Name: "unvalidated", Secret: "not-authorized"}
	client := structuredFRPClient("client", v1.ClientCommonConfig{})
	client.AgentID, client.Agent = &agentID, injected
	require.NoError(t, NewMutation(ctx).CreateFRPClient(owner, client))
	server := rawFRPServer("server", []byte(`{}`))
	server.AgentID, server.Agent = &agentID, injected
	require.NoError(t, NewMutation(ctx).CreateFRPServer(owner, server))
	savedClient, err := NewQuery(ctx).GetFRPClient(owner, "client")
	require.NoError(t, err)
	require.Equal(t, agentID, *savedClient.AgentID)
	savedServer, err := NewQuery(ctx).GetFRPServer(owner, "server")
	require.NoError(t, err)
	require.Equal(t, agentID, *savedServer.AgentID)
	_, err = NewQuery(ctx).GetAgentForAuthentication("unvalidated")
	require.ErrorIs(t, err, gorm.ErrRecordNotFound)
}

func TestFRPProxySourcePersistsWithoutProjection(t *testing.T) {
	ctx, owner := newFRPClientConfigTestContext(t)
	require.NoError(t, NewMutation(ctx).CreateFRPClient(owner, structuredFRPClient("source-client", v1.ClientCommonConfig{Start: []string{"web"}})))
	raw := []byte("# keep exactly\n[[proxies]]\nname = 'web'\ntype = 'tcp'\nlocalIP = '{{ .Envs.SERVICE_TARGET }}'\nlocalPort = 8080\nremotePort = 6000\n[proxies.futureOption]\nflag = true\n")
	proxy := &models.FRPClientProxy{FRPClientProxyID: "source-proxy", Name: "web", ProxyType: "tcp", RawConfig: raw, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_TOML}
	client, err := NewMutation(ctx).CreateFRPClientProxy(owner, "source-client", 1, proxy)
	require.NoError(t, err)
	require.EqualValues(t, 2, client.Version)
	restored, err := NewQuery(ctx).GetFRPClientProxy(owner, "source-client", "source-proxy")
	require.NoError(t, err)
	require.Equal(t, raw, restored.RawConfig)
	require.Nil(t, restored.TypedConfig.Data().Configurer())
	restored.Stopped = true
	client, err = NewMutation(ctx).UpdateFRPClientProxy(owner, "source-client", 2, restored, nil)
	require.NoError(t, err)
	require.EqualValues(t, 3, client.Version)
	restored, err = NewQuery(ctx).GetFRPClientProxy(owner, "source-client", "source-proxy")
	require.NoError(t, err)
	require.True(t, restored.Stopped)
	require.Equal(t, raw, restored.RawConfig)
	restored.Name = "mismatch"
	_, err = NewMutation(ctx).UpdateFRPClientProxy(owner, "source-client", 3, restored, nil)
	require.ErrorContains(t, err, "does not match")
}

func TestProxySnapshotKeepsSourceAndParentVersionTogether(t *testing.T) {
	ctx, owner := newFRPClientConfigTestContext(t)
	require.NoError(t, NewMutation(ctx).CreateFRPClient(owner, structuredFRPClient("snapshot", v1.ClientCommonConfig{})))
	_, err := NewMutation(ctx).CreateFRPClientProxy(owner, "snapshot", 1, structuredFRPProxy(t, "proxy", "proxy"))
	require.NoError(t, err)
	proxy, parent, err := NewQuery(ctx).GetFRPClientProxySnapshot(owner, "snapshot", "proxy")
	require.NoError(t, err)
	require.Equal(t, "snapshot", proxy.FRPClientID)
	require.EqualValues(t, 2, parent.Version)
	_, _, err = NewQuery(ctx).GetFRPClientProxySnapshot(owner, "other", "proxy")
	require.ErrorIs(t, err, gorm.ErrRecordNotFound)
}
