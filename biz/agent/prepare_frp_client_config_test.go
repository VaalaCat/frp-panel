package agent

import (
	"bytes"
	"context"
	"testing"

	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/frpc"
	v1 "github.com/fatedier/frp/pkg/config/v1"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
)

func TestPrepareWorkerServiceRetainsSourceAndBindsTrustedTarget(t *testing.T) {
	t.Setenv("WORKER_PORT", "4093")
	t.Setenv("LABEL", "release: current")
	fixtures := []struct {
		format pb.FRPConfigFormat
		raw    string
		label  string
	}{
		{pb.FRPConfigFormat_FRP_CONFIG_FORMAT_TOML, "# original\n[[proxies]]\nname='function'\ntype='tcp'\nremotePort={{ .Envs.WORKER_PORT }}\nlocalPort=8080\n[proxies.metadatas]\nlabel='{{ .Envs.LABEL }}-suffix'\n", "release: current-suffix"},
		{pb.FRPConfigFormat_FRP_CONFIG_FORMAT_YAML, "proxies:\n- name: function\n  type: tcp\n  remotePort: {{ .Envs.WORKER_PORT }}\n  localPort: 8080\n  metadatas:\n    label: '{{ .Envs.LABEL }}-suffix'\n", "release: current-suffix"},
		{pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, `{"proxies":[{"name":"function","type":"tcp","remotePort":{{ .Envs.WORKER_PORT }},"localPort":8080,"metadatas":{"label":"\u007b\u007b .Envs.LABEL \u007d\u007d"},"plugin":{"type":"unix_domain_socket","unixPath":"@forged"}}]}`, "{{ .Envs.LABEL }}"},
	}
	for _, fixture := range fixtures {
		t.Run(fixture.format.String(), func(t *testing.T) {
			target := runningFRPClient("client", 1, `{"serverAddr":"127.0.0.1","loginFailExit":false}`)
			target.ConfigMode = pb.FRPConfigMode_FRP_CONFIG_MODE_STRUCTURED
			source := &pb.FRPClientProxyInfo{Name: "function", ProxyType: "tcp", WorkerId: proto.String("worker"), WorkerSocketAddress: proto.String("unix-abstract:2147479999"), RawConfig: []byte(fixture.raw), ConfigFormat: fixture.format}
			target.ProxyConfigs = []*pb.FRPClientProxyInfo{source}
			config, err := PrepareFRPClientTarget(target)
			require.NoError(t, err)
			proxy := config.Proxies[0].(*v1.TCPProxyConfig)
			require.Equal(t, 4093, proxy.RemotePort)
			require.Zero(t, proxy.LocalPort)
			require.Equal(t, "@2147479999", proxy.Plugin.ClientPluginOptions.(*v1.UnixDomainSocketPluginOptions).UnixPath)
			require.Equal(t, "lb-group-worker-tcp-4093", proxy.LoadBalancer.Group)
			require.Equal(t, fixture.label, proxy.Metadatas["label"])
			require.Equal(t, fixture.raw, string(source.RawConfig))
			source.WorkerSocketAddress = nil
			_, err = PrepareFRPClientTarget(target)
			require.ErrorContains(t, err, "abstract unix socket")
		})
	}
}

func TestPrepareFRPClientTargetUsesAgentEnvironment(t *testing.T) {
	t.Setenv("SERVICE_TARGET", "127.0.0.7")
	t.Setenv("SERVICE_PORT", "8080")
	raw := []byte("[[proxies]]\nname='web'\ntype='tcp'\nlocalIP='{{ .Envs.SERVICE_TARGET }}'\nlocalPort={{ .Envs.SERVICE_PORT | printf \"%s\" }}\nremotePort=6000\n")
	original := bytes.Clone(raw)
	target := runningFRPClient("client", 1, `{"serverAddr":"127.0.0.1","user":"owner","loginFailExit":false}`)
	target.ConfigMode = pb.FRPConfigMode_FRP_CONFIG_MODE_STRUCTURED
	target.ProxyConfigs = []*pb.FRPClientProxyInfo{{Name: "web", ProxyType: "tcp", RawConfig: raw, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_TOML}}
	config, err := PrepareFRPClientTarget(target)
	require.NoError(t, err)
	require.Len(t, config.Proxies, 1)
	require.Equal(t, "owner.web", config.Proxies[0].GetBaseConfig().Name)
	require.Equal(t, "127.0.0.7", config.Proxies[0].GetBaseConfig().LocalIP)
	require.Equal(t, 8080, config.Proxies[0].GetBaseConfig().LocalPort)
	require.Equal(t, original, raw)
	target.ProxyConfigs[0].RawConfig = []byte(`{"proxies":[{"name":"{{ .Envs.SERVICE_TARGET }}","type":"tcp"}]}`)
	target.ProxyConfigs[0].ConfigFormat = pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON
	_, err = PrepareFRPClientTarget(target)
	require.Error(t, err)
	target.ProxyConfigs[0].RawConfig = []byte(`{"proxies":[{"name":"web","type":"udp"}]}`)
	_, err = PrepareFRPClientTarget(target)
	require.Error(t, err)
}

func TestStoppedInvalidProxyDoesNotBlockPeers(t *testing.T) {
	target := runningFRPClient("client", 1, `{"serverAddr":"127.0.0.1","loginFailExit":false,"start":["good","visitor"],"visitors":[{"name":"visitor","type":"stcp","serverName":"upstream","secretKey":"secret","bindPort":19000}]}`)
	target.ConfigMode = pb.FRPConfigMode_FRP_CONFIG_MODE_STRUCTURED
	target.ProxyConfigs = []*pb.FRPClientProxyInfo{
		{Name: "good", ProxyType: "tcp", RawConfig: []byte(`{"proxies":[{"name":"good","type":"tcp","localPort":80,"remotePort":6000}]}`), ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON},
		{Name: "stopped", ProxyType: "tcp", RawConfig: []byte("invalid source"), Stopped: true},
		{Name: "unselected", ProxyType: "tcp", RawConfig: []byte("invalid source")},
	}
	config, err := PrepareFRPClientTarget(target)
	require.NoError(t, err)
	require.Len(t, config.Proxies, 1)
	require.Len(t, config.Visitors, 1)
	require.Empty(t, config.Common.Start)
	target.ProxyConfigs[0].Stopped = true
	config, err = PrepareFRPClientTarget(target)
	require.NoError(t, err)
	require.Empty(t, config.Proxies)
	require.Len(t, config.Visitors, 1)
	target.ProxyConfigs = nil
	config, err = PrepareFRPClientTarget(target)
	require.NoError(t, err)
	require.Empty(t, config.Common.Start, "empty structured targets retain the same runtime common config")
	require.Len(t, config.Visitors, 1)
}

func TestSourceApplyFailureKeepsPreviousConfig(t *testing.T) {
	ctrl := frpc.NewFRPClientManager()
	defer ctrl.DeleteAll()
	target := runningFRPClient("client", 1, `{"serverAddr":"127.0.0.1","serverPort":1,"loginFailExit":false}`)
	require.NoError(t, ApplyFRPClient(context.Background(), ctrl, target))
	previous := ctrl.Get("client")
	target.ConfigMode = pb.FRPConfigMode_FRP_CONFIG_MODE_STRUCTURED
	target.Version = 2
	target.ProxyConfigs = []*pb.FRPClientProxyInfo{{Name: "web", ProxyType: "tcp", RawConfig: []byte(`{"proxies":[{"name":"web","type":"tcp","futureOption":true}]}`), ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON}}
	require.Error(t, ApplyFRPClient(context.Background(), ctrl, target))
	require.Same(t, previous, ctrl.Get("client"))
	state, _ := ctrl.GetRuntimeInfo("client")
	require.EqualValues(t, 1, state.AppliedVersion)
	require.EqualValues(t, 2, state.AttemptedVersion)
	require.NotEmpty(t, state.ApplyError)
	target.Version = 3
	target.ProxyConfigs[0].Stopped = true
	require.NoError(t, ApplyFRPClient(context.Background(), ctrl, target))
	state, _ = ctrl.GetRuntimeInfo("client")
	require.EqualValues(t, 3, state.AppliedVersion)
	require.Empty(t, state.ApplyError)
	require.Same(t, previous, ctrl.Get("client"))
}
