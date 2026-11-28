package models

import (
	"encoding/json"
	"testing"

	"github.com/VaalaCat/frp-panel/pb"
	v1 "github.com/fatedier/frp/pkg/config/v1"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"gorm.io/datatypes"
)

func TestWorkerIngressConfigPreservesHTTPOptions(t *testing.T) {
	raw := []byte(`{"name":"worker-http","type":"http","customDomains":["api.example.test"],"subdomain":"api","locations":["/api"],"httpUser":"demo","httpPassword":"secret","hostHeaderRewrite":"worker.internal","requestHeaders":{"set":{"X-Source":"panel"}},"transport":{"useEncryption":true},"healthCheck":{"type":"tcp","intervalSeconds":5},"annotations":{"team":"tools","worker_id":"forged"},"plugin":{"type":"unix_domain_socket","unixPath":"@forged"},"loadBalancer":{"group":"forged","groupKey":"forged"}}`)
	var config FRPClientProxyConfig
	require.NoError(t, json.Unmarshal(raw, &config))
	before, err := json.Marshal(config)
	require.NoError(t, err)
	worker := &Worker{WorkerEntity: &WorkerEntity{
		ID: "worker-one", Socket: JSON[*pb.Socket]{Data: &pb.Socket{Address: proto.String("unix-abstract:worker-one")}},
	}}
	proxy := &FRPClientProxy{TypedConfig: datatypes.NewJSONType(config)}
	require.NoError(t, proxy.SetWorkerIngressConfig(worker))
	after, err := json.Marshal(config)
	require.NoError(t, err)
	require.JSONEq(t, string(before), string(after), "生成配置不能修改调用方的原对象")
	got := proxy.TypedConfig.Data().Configurer().(*v1.HTTPProxyConfig)
	original := config.Configurer().(*v1.HTTPProxyConfig)
	require.Equal(t, original.DomainConfig, got.DomainConfig)
	require.Equal(t, original.Locations, got.Locations)
	require.Equal(t, original.HTTPUser, got.HTTPUser)
	require.Equal(t, original.HTTPPassword, got.HTTPPassword)
	require.Equal(t, original.HostHeaderRewrite, got.HostHeaderRewrite)
	require.Equal(t, original.RequestHeaders, got.RequestHeaders)
	require.Equal(t, original.Transport, got.Transport)
	require.Equal(t, original.HealthCheck, got.HealthCheck)
	require.Equal(t, "tools", got.Annotations["team"])
	require.Equal(t, "true", got.Annotations["ingress"])
	require.Equal(t, "worker-one", got.Annotations["worker_id"])
	require.Equal(t, "@worker-one", got.Plugin.ClientPluginOptions.(*v1.UnixDomainSocketPluginOptions).UnixPath)
	require.NotEqual(t, "forged", got.LoadBalancer.Group)
	require.Equal(t, "worker-one", got.LoadBalancer.GroupKey)
}

func TestWorkerIngressTCPForwardsHTTPToWorkerSocket(t *testing.T) {
	var config FRPClientProxyConfig
	require.NoError(t, json.Unmarshal([]byte(`{"name":"worker-port","type":"tcp","remotePort":4090,"transport":{"useEncryption":true},"annotations":{"team":"tools"},"localIP":"127.0.0.1","localPort":8080}`), &config))
	worker := &Worker{WorkerEntity: &WorkerEntity{
		ID: "worker-one", Socket: JSON[*pb.Socket]{Data: &pb.Socket{Address: proto.String("unix-abstract:worker-one")}},
	}}
	proxy := &FRPClientProxy{TypedConfig: datatypes.NewJSONType(config)}
	require.NoError(t, proxy.SetWorkerIngressConfig(worker))
	got := proxy.TypedConfig.Data().Configurer().(*v1.TCPProxyConfig)
	require.Equal(t, 4090, got.RemotePort)
	require.True(t, got.Transport.UseEncryption)
	require.Equal(t, "tools", got.Annotations["team"])
	require.Equal(t, "@worker-one", got.Plugin.ClientPluginOptions.(*v1.UnixDomainSocketPluginOptions).UnixPath)
	require.Equal(t, "worker-one", got.LoadBalancer.GroupKey)
	require.Equal(t, "lb-group-worker-one-tcp-4090", got.LoadBalancer.Group)
	original := config.Configurer().(*v1.TCPProxyConfig)
	require.Empty(t, original.Plugin.Type)
	require.NotContains(t, original.Annotations, "worker_id")
}
