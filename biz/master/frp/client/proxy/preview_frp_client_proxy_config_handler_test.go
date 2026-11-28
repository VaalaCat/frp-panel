package proxy_test

import (
	frpproxy "github.com/VaalaCat/frp-panel/biz/master/frp/client/proxy"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestPreviewProxySourcePreservesAdvancedFields(t *testing.T) {
	raw := []byte("# keep\n[[proxies]]\nname='web'\ntype='tcp'\nlocalPort=8080\nremotePort=6000\n[proxies.plugin]\ntype='http2https'\nlocalAddr='127.0.0.1:443'\n[proxies.futureOption]\nflag=true\n")
	response, err := frpproxy.PreviewFRPClientProxyConfig(nil, &pb.PreviewFRPClientProxyConfigRequest{RawConfig: raw, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_TOML, TargetFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, FormPatchJson: []byte(`{"plugin":null,"localPort":8081}`)})
	require.NoError(t, err)
	require.True(t, response.RequiresConfirmation)
	require.Contains(t, string(response.ProxyConfigJson), "futureOption")
	require.NotContains(t, string(response.ProxyConfigJson), `"plugin"`)
	require.Contains(t, string(response.ProxyConfigJson), `"localPort":8081`)
	untouched, err := frpproxy.PreviewFRPClientProxyConfig(nil, &pb.PreviewFRPClientProxyConfigRequest{RawConfig: raw, ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_TOML, TargetFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_TOML})
	require.NoError(t, err)
	require.False(t, untouched.RequiresConfirmation)
	require.Equal(t, raw, untouched.RawConfig)
}

func TestPreviewProxySourceGeneratedJSONIsReadableAndExact(t *testing.T) {

	for _, source := range []struct {
		raw    string
		format pb.FRPConfigFormat
		patch  []byte
	}{
		{"[[proxies]]\nname='web'\ntype='tcp'\nlocalPort=8080\nremotePort=6777\n[proxies.futureOption]\ncount=9007199254740993\n", pb.FRPConfigFormat_FRP_CONFIG_FORMAT_TOML, nil},
		{`{"proxies":[{"name":"web","type":"tcp","localPort":8080,"remotePort":6000,"futureOption":{"count":9007199254740993}}]}`, pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, []byte(`{"remotePort":6777}`)},
	} {
		response, err := frpproxy.PreviewFRPClientProxyConfig(nil, &pb.PreviewFRPClientProxyConfigRequest{
			RawConfig: []byte(source.raw), ConfigFormat: source.format, TargetFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON, FormPatchJson: source.patch,
		})
		require.NoError(t, err)
		require.Contains(t, string(response.RawConfig), "\n  \"proxies\": [", "生成的配置文件应能直接阅读")
		require.Contains(t, string(response.RawConfig), "9007199254740993", "排版不改变高级配置的数字精度")
		require.Contains(t, string(response.RawConfig), `"remotePort": 6777`)
	}
}
