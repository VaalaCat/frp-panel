package proxy_test

import (
	"testing"

	frpclient "github.com/VaalaCat/frp-panel/biz/master/frp/client"
	frpproxy "github.com/VaalaCat/frp-panel/biz/master/frp/client/proxy"
	frpvisitor "github.com/VaalaCat/frp-panel/biz/master/frp/client/visitor"
	"github.com/VaalaCat/frp-panel/internal/testutil/frptest"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/VaalaCat/frp-panel/services/frpconfig"
	"github.com/samber/lo"
	"github.com/stretchr/testify/require"
)

func TestProxyStoppedPreservesConfigAndVersionThroughAPI(t *testing.T) {
	ctx, owner := frptest.NewContext(t, &frptest.NotificationStream{Sent: make(chan *pb.MasterMessage, 1)})
	created, err := frpclient.CreateFRPClient(ctx, &pb.CreateFRPClientRequest{Name: "client", ConfigMode: pb.FRPConfigMode_FRP_CONFIG_MODE_STRUCTURED, CommonConfigJson: []byte(`{"serverAddr":"127.0.0.1"}`), ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING})
	require.NoError(t, err)
	clientID := created.Client.FrpClientId
	first, err := frpproxy.CreateFRPClientProxy(ctx, &pb.CreateFRPClientProxyRequest{FrpClientId: clientID, ExpectedVersion: 1, TypedConfigJson: []byte(`{"name":"one","type":"tcp","localPort":8080,"remotePort":18080}`)})
	require.NoError(t, err)
	second, err := frpproxy.CreateFRPClientProxy(ctx, &pb.CreateFRPClientProxyRequest{FrpClientId: clientID, ExpectedVersion: 2, TypedConfigJson: []byte(`{"name":"two","type":"tcp","localPort":8081,"remotePort":18081}`)})
	require.NoError(t, err)
	_, err = frpvisitor.CreateFRPClientVisitor(ctx, &pb.CreateFRPClientVisitorRequest{FrpClientId: clientID, ExpectedVersion: 3, TypedConfigJson: []byte(`{"name":"visitor","type":"stcp","serverName":"server","secretKey":"secret","bindPort":19000}`)})
	require.NoError(t, err)
	_, err = frpclient.UpdateFRPClientCommonConfig(ctx, &pb.UpdateFRPClientCommonConfigRequest{FrpClientId: clientID, ExpectedVersion: 4, CommonConfigJson: []byte(`{"serverAddr":"127.0.0.1","start":["one","visitor"]}`)})
	require.NoError(t, err)
	stopped, err := frpproxy.UpdateFRPClientProxy(ctx, &pb.UpdateFRPClientProxyRequest{FrpClientId: clientID, FrpClientProxyId: first.Proxy.FrpClientProxyId, ExpectedVersion: 5, Stopped: lo.ToPtr(true)})
	require.NoError(t, err)
	require.True(t, stopped.Proxy.Stopped)
	require.Equal(t, first.Proxy.FrpClientProxyId, stopped.Proxy.FrpClientProxyId)
	require.JSONEq(t, string(first.Proxy.TypedConfigJson), string(stopped.Proxy.TypedConfigJson))
	require.EqualValues(t, 6, stopped.Version)
	built, err := frpclient.BuildFRPClientConfig(ctx, &pb.BuildFRPClientConfigRequest{FrpClientId: clientID})
	require.NoError(t, err)
	config, validation := frpconfig.ParseClientRaw(built.Config)
	require.True(t, validation.Valid, validation.Errors)
	require.Empty(t, config.Proxies, "stopping the only whitelisted proxy must not activate other proxies")
	require.Empty(t, config.Common.Start)
	require.Len(t, config.Visitors, 1)

	_, err = frpproxy.UpdateFRPClientProxy(ctx, &pb.UpdateFRPClientProxyRequest{FrpClientId: clientID, FrpClientProxyId: first.Proxy.FrpClientProxyId, ExpectedVersion: 5, Stopped: lo.ToPtr(false)})
	require.ErrorIs(t, err, dao.ErrFRPClientVersionConflict)
	edited, err := frpproxy.UpdateFRPClientProxy(ctx, &pb.UpdateFRPClientProxyRequest{FrpClientId: clientID, FrpClientProxyId: first.Proxy.FrpClientProxyId, ExpectedVersion: 6, TypedConfigJson: first.Proxy.TypedConfigJson})
	require.NoError(t, err)
	require.True(t, edited.Proxy.Stopped, "editing config must preserve stopped")
	_, err = frpclient.PreviewFRPClientConfigConversion(ctx, &pb.PreviewFRPClientConfigConversionRequest{FrpClientId: clientID, ExpectedVersion: 7, TargetMode: pb.FRPConfigMode_FRP_CONFIG_MODE_RAW})
	require.ErrorContains(t, err, "stopped")
	_, err = frpclient.ConvertFRPClientConfigMode(ctx, &pb.ConvertFRPClientConfigModeRequest{FrpClientId: clientID, ExpectedVersion: 7, TargetMode: pb.FRPConfigMode_FRP_CONFIG_MODE_RAW})
	require.ErrorContains(t, err, "stopped")
	started, err := frpproxy.UpdateFRPClientProxy(ctx, &pb.UpdateFRPClientProxyRequest{FrpClientId: clientID, FrpClientProxyId: first.Proxy.FrpClientProxyId, ExpectedVersion: 7, Stopped: lo.ToPtr(false)})
	require.NoError(t, err)
	require.False(t, started.Proxy.Stopped)
	built, err = frpclient.BuildFRPClientConfig(ctx, &pb.BuildFRPClientConfigRequest{FrpClientId: clientID})
	require.NoError(t, err)
	config, validation = frpconfig.ParseClientRaw(built.Config)
	require.True(t, validation.Valid, validation.Errors)
	require.Len(t, config.Proxies, 1)
	require.Equal(t, "one", config.Proxies[0].GetBaseConfig().Name)
	stored, err := dao.NewQuery(ctx).ListFRPClientProxies(owner, clientID)
	require.NoError(t, err)
	require.Len(t, stored, 2)
	require.NotEmpty(t, second.Proxy.FrpClientProxyId)
	_, err = frpproxy.UpdateFRPClientProxy(ctx, &pb.UpdateFRPClientProxyRequest{FrpClientId: clientID, FrpClientProxyId: first.Proxy.FrpClientProxyId, ExpectedVersion: 8})
	require.Error(t, err)
	_, err = frpclient.UpdateFRPClientCommonConfig(ctx, &pb.UpdateFRPClientCommonConfigRequest{FrpClientId: clientID, ExpectedVersion: 8, CommonConfigJson: []byte(`{}`)})
	require.NoError(t, err)
	for i, proxy := range []*pb.FRPClientProxyInfo{first.Proxy, second.Proxy} {
		_, err = frpproxy.UpdateFRPClientProxy(ctx, &pb.UpdateFRPClientProxyRequest{FrpClientId: clientID, FrpClientProxyId: proxy.FrpClientProxyId, ExpectedVersion: int64(9 + i), Stopped: lo.ToPtr(true)})
		require.NoError(t, err)
	}
	built, err = frpclient.BuildFRPClientConfig(ctx, &pb.BuildFRPClientConfigRequest{FrpClientId: clientID})
	require.NoError(t, err)
	config, validation = frpconfig.ParseClientRaw(built.Config)
	require.True(t, validation.Valid, validation.Errors)
	require.Empty(t, config.Proxies, "all proxies can be stopped without a whitelist")
	require.Len(t, config.Visitors, 1)
	// Tenant and owner authorization still apply to stopped-only requests.
	foreign := &models.UserEntity{UserID: owner.GetUserID() + 1, TenantID: owner.GetTenantID()}
	_, err = dao.NewQuery(ctx).GetFRPClientProxy(foreign, clientID, first.Proxy.FrpClientProxyId)
	require.Error(t, err)
}

func TestProxyRawSourceRoundTripAndStoppedThroughAPI(t *testing.T) {
	ctx, _ := frptest.NewContext(t, &frptest.NotificationStream{Sent: make(chan *pb.MasterMessage, 16)})
	created, err := frpclient.CreateFRPClient(ctx, &pb.CreateFRPClientRequest{Name: "source-client", ConfigMode: pb.FRPConfigMode_FRP_CONFIG_MODE_STRUCTURED, CommonConfigJson: []byte(`{"serverAddr":"127.0.0.1"}`), ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING})
	require.NoError(t, err)
	clientID := created.Client.FrpClientId
	raw := []byte("# exact comment\n[[proxies]]\nname='web'\ntype='tcp'\nlocalPort=8080\nremotePort=6000\n[proxies.futureOption]\nflag=true\n")
	first, err := frpproxy.CreateFRPClientProxy(ctx, &pb.CreateFRPClientProxyRequest{FrpClientId: clientID, ExpectedVersion: 1, RawConfig: raw, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_TOML})
	require.NoError(t, err)
	require.Equal(t, raw, first.Proxy.RawConfig)
	require.Contains(t, string(first.Proxy.TypedConfigJson), "futureOption")
	got, err := frpproxy.GetFRPClientProxy(ctx, &pb.GetFRPClientProxyRequest{FrpClientId: clientID, FrpClientProxyId: first.Proxy.FrpClientProxyId})
	require.NoError(t, err)
	require.Equal(t, raw, got.Proxy.RawConfig)
	stopped, err := frpproxy.UpdateFRPClientProxy(ctx, &pb.UpdateFRPClientProxyRequest{FrpClientId: clientID, FrpClientProxyId: first.Proxy.FrpClientProxyId, ExpectedVersion: 2, Stopped: lo.ToPtr(true)})
	require.NoError(t, err)
	require.True(t, stopped.Proxy.Stopped)
	require.Equal(t, raw, stopped.Proxy.RawConfig)
	_, err = frpproxy.UpdateFRPClientProxy(ctx, &pb.UpdateFRPClientProxyRequest{FrpClientId: clientID, FrpClientProxyId: first.Proxy.FrpClientProxyId, ExpectedVersion: 3, RawConfig: []byte(`{"proxies":[{"name":"web","type":"tcp","remotePort":70000}]}`), ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON})
	require.Error(t, err)
	got, err = frpproxy.GetFRPClientProxy(ctx, &pb.GetFRPClientProxyRequest{FrpClientId: clientID, FrpClientProxyId: first.Proxy.FrpClientProxyId})
	require.NoError(t, err)
	require.Equal(t, raw, got.Proxy.RawConfig)
}

func TestServiceStableIdentityAndPlacementThroughAPI(t *testing.T) {
	stream := &frptest.NotificationStream{Sent: make(chan *pb.MasterMessage, 16)}
	ctx, owner := frptest.NewContext(t, stream)
	require.NoError(t, dao.NewMutation(ctx).CreateFRPServer(owner, &models.FRPServer{FRPServerID: "entry", Name: "entry", ConnectURLs: []string{"tcp://127.0.0.1:7000"}, ConfigMode: models.FRPConfigModeStructured, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING}))
	secondStream := &frptest.NotificationStream{Sent: make(chan *pb.MasterMessage, 16)}
	frptest.AddAgent(t, ctx, owner, "a2", secondStream)
	raw := []byte("[[proxies]]\nname='one'\ntype='tcp'\nlocalPort=8080\nremotePort=18080\n")
	created, err := frpproxy.CreateFRPClientProxy(ctx, &pb.CreateFRPClientProxyRequest{AgentId: "a1", FrpServerId: "entry", RawConfig: raw, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_TOML})
	require.NoError(t, err)
	id, oldParent := created.Proxy.FrpClientProxyId, created.Proxy.FrpClientId
	frptest.RequireClientNotification(t, stream, "a1", oldParent, 1)
	got, err := frpproxy.GetFRPClientProxy(ctx, &pb.GetFRPClientProxyRequest{FrpClientProxyId: id})
	require.NoError(t, err)
	require.Equal(t, oldParent, got.Client.FrpClientId)
	require.EqualValues(t, 1, got.Version)
	moved, err := frpproxy.UpdateFRPClientProxy(ctx, &pb.UpdateFRPClientProxyRequest{FrpClientId: oldParent, FrpClientProxyId: id, ExpectedVersion: 1, AgentId: lo.ToPtr("a2"), FrpServerId: lo.ToPtr("entry")})
	require.NoError(t, err)
	require.Equal(t, id, moved.Proxy.FrpClientProxyId)
	require.NotEqual(t, oldParent, moved.Proxy.FrpClientId)
	require.Equal(t, raw, moved.Proxy.RawConfig)
	frptest.RequireClientNotification(t, stream, "a1", oldParent, 2)
	frptest.RequireClientNotification(t, secondStream, "a2", moved.Proxy.FrpClientId, 1)
	_, err = frpproxy.UpdateFRPClientProxy(ctx, &pb.UpdateFRPClientProxyRequest{FrpClientId: oldParent, FrpClientProxyId: id, ExpectedVersion: 1, Stopped: lo.ToPtr(true)})
	require.ErrorIs(t, err, dao.ErrFRPClientVersionConflict)
	_, err = frpproxy.DeleteFRPClientProxy(ctx, &pb.DeleteFRPClientProxyRequest{FrpClientId: oldParent, FrpClientProxyId: id, ExpectedVersion: 1})
	require.ErrorIs(t, err, dao.ErrFRPClientVersionConflict)
	_, err = frpproxy.UpdateFRPClientProxy(ctx, &pb.UpdateFRPClientProxyRequest{FrpClientId: moved.Proxy.FrpClientId, FrpClientProxyId: id, ExpectedVersion: 1, AgentId: lo.ToPtr("a1")})
	require.Error(t, err, "partial placement must fail")
	_, err = frpproxy.DeleteFRPClientProxy(ctx, &pb.DeleteFRPClientProxyRequest{FrpClientId: moved.Proxy.FrpClientId, FrpClientProxyId: id, ExpectedVersion: 1})
	require.NoError(t, err)
	frptest.RequireClientNotification(t, secondStream, "a2", moved.Proxy.FrpClientId, 2)
	_, err = dao.NewQuery(ctx).GetFRPClient(owner, moved.Proxy.FrpClientId)
	require.Error(t, err, "last service reclaims automatic parent")
}

func TestServicePublicURLIsIndependentOfRuntimeConfig(t *testing.T) {
	stream := &frptest.NotificationStream{Sent: make(chan *pb.MasterMessage, 16)}
	ctx, owner := frptest.NewContext(t, stream)
	require.NoError(t, dao.NewMutation(ctx).CreateFRPServer(owner, &models.FRPServer{
		FRPServerID: "entry", Name: "entry", ConnectURLs: []string{"tcp://127.0.0.1:7000"},
		ConfigMode: models.FRPConfigModeStructured, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON,
		DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING,
	}))
	raw := []byte("[[proxies]]\nname='database'\ntype='tcp'\nlocalIP='127.0.0.1'\nlocalPort=5432\nremotePort=6000\n[proxies.metadatas]\nteam='engineering'\n")
	created, err := frpproxy.CreateFRPClientProxy(ctx, &pb.CreateFRPClientProxyRequest{
		AgentId: "a1", FrpServerId: "entry", RawConfig: raw,
		ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_TOML,
		PublicUrl:    "tcp://public.test:15432",
	})
	require.NoError(t, err)
	id, parent := created.Proxy.FrpClientProxyId, created.Proxy.FrpClientId
	require.Equal(t, "tcp://public.test:15432", created.Proxy.PublicUrl)
	require.Equal(t, raw, created.Proxy.RawConfig)
	frptest.RequireClientNotification(t, stream, "a1", parent, 1)
	before, err := frpclient.BuildFRPClientConfig(ctx, &pb.BuildFRPClientConfigRequest{FrpClientId: parent})
	require.NoError(t, err)
	require.NotContains(t, string(before.Config), "public.test")
	require.Contains(t, string(before.Config), "engineering")

	changed, err := frpproxy.UpdateFRPClientProxy(ctx, &pb.UpdateFRPClientProxyRequest{
		FrpClientId: parent, FrpClientProxyId: id, ExpectedVersion: 1,
		PublicUrl: lo.ToPtr("tcp://203.0.113.10:25432"),
	})
	require.NoError(t, err)
	require.EqualValues(t, 1, changed.Version)
	require.Equal(t, "tcp://203.0.113.10:25432", changed.Proxy.PublicUrl)
	require.Equal(t, raw, changed.Proxy.RawConfig)
	frptest.RequireNoNotification(t, stream)
	after, err := frpclient.BuildFRPClientConfig(ctx, &pb.BuildFRPClientConfigRequest{FrpClientId: parent})
	require.NoError(t, err)
	require.Equal(t, before.Config, after.Config)
	stored, err := dao.NewQuery(ctx).GetFRPClientProxy(owner, parent, id)
	require.NoError(t, err)
	require.Equal(t, changed.Proxy.PublicUrl, stored.PublicURL)
	listed, err := frpproxy.ListFRPClientProxies(ctx, &pb.ListFRPClientProxiesRequest{ServiceOnly: true})
	require.NoError(t, err)
	require.Len(t, listed.Proxies, 1)
	require.Equal(t, changed.Proxy.PublicUrl, listed.Proxies[0].PublicUrl)

	_, err = frpproxy.UpdateFRPClientProxy(ctx, &pb.UpdateFRPClientProxyRequest{
		FrpClientId: parent, FrpClientProxyId: id, ExpectedVersion: 2, PublicUrl: lo.ToPtr("tcp://stale.test:6000"),
	})
	require.ErrorIs(t, err, dao.ErrFRPClientVersionConflict)
	_, err = frpproxy.UpdateFRPClientProxy(ctx, &pb.UpdateFRPClientProxyRequest{
		FrpClientId: parent, FrpClientProxyId: id, ExpectedVersion: 1, PublicUrl: lo.ToPtr("https://wrong-protocol.test"),
	})
	require.Error(t, err)
	for _, foreign := range []*models.UserEntity{
		{UserID: owner.GetUserID() + 1, TenantID: owner.GetTenantID()},
		{UserID: owner.GetUserID(), TenantID: owner.GetTenantID() + 1},
	} {
		_, _, err := dao.NewMutation(ctx).UpdateFRPClientProxyPublicURL(foreign, parent, id, 1, "tcp://foreign.test:6000")
		require.Error(t, err)
	}
	cleared, err := frpproxy.UpdateFRPClientProxy(ctx, &pb.UpdateFRPClientProxyRequest{
		FrpClientId: parent, FrpClientProxyId: id, ExpectedVersion: 1, PublicUrl: lo.ToPtr(""),
	})
	require.NoError(t, err)
	require.Empty(t, cleared.Proxy.PublicUrl)
	require.EqualValues(t, 1, cleared.Version)

	edited, err := frpproxy.UpdateFRPClientProxy(ctx, &pb.UpdateFRPClientProxyRequest{
		FrpClientId: parent, FrpClientProxyId: id, ExpectedVersion: 1,
		RawConfig:    []byte("[[proxies]]\nname='database'\ntype='udp'\nlocalPort=5432\nremotePort=6000\n"),
		ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_TOML,
		PublicUrl:    lo.ToPtr("udp://public.test:15432"),
	})
	require.NoError(t, err)
	require.EqualValues(t, 2, edited.Version)
	require.Equal(t, "udp://public.test:15432", edited.Proxy.PublicUrl)
	frptest.RequireClientNotification(t, stream, "a1", parent, 2)
	_, err = frpproxy.UpdateFRPClientProxy(ctx, &pb.UpdateFRPClientProxyRequest{
		FrpClientId: parent, FrpClientProxyId: id, ExpectedVersion: 2, RawConfig: raw,
		ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_TOML,
	})
	require.Error(t, err, "protocol changes must validate the preserved public address")
	stale, err := dao.NewQuery(ctx).GetFRPClientProxy(owner, parent, id)
	require.NoError(t, err)
	_, err = frpproxy.UpdateFRPClientProxy(ctx, &pb.UpdateFRPClientProxyRequest{
		FrpClientId: parent, FrpClientProxyId: id, ExpectedVersion: 2,
		PublicUrl: lo.ToPtr("udp://latest.test:25432"),
	})
	require.NoError(t, err)
	stale.Stopped = true
	_, err = dao.NewMutation(ctx).UpdateFRPClientProxy(owner, parent, 2, stale, nil)
	require.NoError(t, err)
	current, err := dao.NewQuery(ctx).GetFRPClientProxy(owner, parent, id)
	require.NoError(t, err)
	require.Equal(t, "udp://latest.test:25432", current.PublicURL, "a runtime-only edit must preserve a newer independent address")

}

// 控制台从服务列表点进详情时只带服务 ID；没有节点、没有网关的连接器上的服务也要能读取、停用、改配置和删除。
func TestServiceOnExternalConnectorIsManagedByIDThroughAPI(t *testing.T) {
	ctx, _ := frptest.NewContext(t, &frptest.NotificationStream{Sent: make(chan *pb.MasterMessage, 8)})
	created, err := frpclient.CreateFRPClient(ctx, &pb.CreateFRPClientRequest{Name: "external", ConfigMode: pb.FRPConfigMode_FRP_CONFIG_MODE_STRUCTURED, CommonConfigJson: []byte(`{"serverAddr":"frps.example.test"}`), ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, DesiredState: pb.FRPDesiredState_FRP_DESIRED_STATE_RUNNING})
	require.NoError(t, err)
	clientID := created.Client.FrpClientId
	proxy, err := frpproxy.CreateFRPClientProxy(ctx, &pb.CreateFRPClientProxyRequest{FrpClientId: clientID, ExpectedVersion: 1, TypedConfigJson: []byte(`{"name":"ext","type":"stcp","secretKey":"k","localIP":"127.0.0.1","localPort":5432}`)})
	require.NoError(t, err)
	proxyID := proxy.Proxy.FrpClientProxyId

	listed, err := frpproxy.ListFRPClientProxies(ctx, &pb.ListFRPClientProxiesRequest{ServiceOnly: true})
	require.NoError(t, err)
	require.EqualValues(t, 1, listed.Total)
	got, err := frpproxy.GetFRPClientProxy(ctx, &pb.GetFRPClientProxyRequest{FrpClientProxyId: proxyID})
	require.NoError(t, err)
	require.Equal(t, clientID, got.Client.FrpClientId)
	require.EqualValues(t, 2, got.Version)

	stopped, err := frpproxy.UpdateFRPClientProxy(ctx, &pb.UpdateFRPClientProxyRequest{FrpClientId: clientID, FrpClientProxyId: proxyID, ExpectedVersion: 2, Stopped: lo.ToPtr(true)})
	require.NoError(t, err)
	require.True(t, stopped.Proxy.Stopped)
	require.EqualValues(t, 3, stopped.Version)
	edited, err := frpproxy.UpdateFRPClientProxy(ctx, &pb.UpdateFRPClientProxyRequest{FrpClientId: clientID, FrpClientProxyId: proxyID, ExpectedVersion: 3, RawConfig: []byte(`{"proxies":[{"name":"ext-renamed","type":"stcp","secretKey":"k","localIP":"127.0.0.1","localPort":5433}]}`), ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON})
	require.NoError(t, err)
	require.Equal(t, "ext-renamed", edited.Proxy.Name)
	require.True(t, edited.Proxy.Stopped)

	deleted, err := frpproxy.DeleteFRPClientProxy(ctx, &pb.DeleteFRPClientProxyRequest{FrpClientId: clientID, FrpClientProxyId: proxyID, ExpectedVersion: edited.Version})
	require.NoError(t, err)
	require.False(t, deleted.ClientReclaimed)
	listed, err = frpproxy.ListFRPClientProxies(ctx, &pb.ListFRPClientProxiesRequest{ServiceOnly: true})
	require.NoError(t, err)
	require.Zero(t, listed.Total)
	_, err = frpclient.GetFRPClient(ctx, &pb.GetFRPClientRequest{FrpClientId: clientID})
	require.NoError(t, err, "an external connector stays after its last service is deleted")
}
