package proxy_test

import (
	frpproxy "github.com/VaalaCat/frp-panel/biz/master/frp/client/proxy"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestValidateProxySourceSeparatesWarningsAndBlocking(t *testing.T) {
	for _, port := range []string{"6000", "70000"} {
		response, err := frpproxy.ValidateFRPClientProxyRawConfig(nil, &pb.ValidateFRPClientProxyRawConfigRequest{RawConfig: []byte(`{"proxies":[{"name":"web","type":"tcp","localPort":8080,"remotePort":` + port + `,"futureOption":true}]}`), ConfigFormat: pb.FRPConfigFormat_FRP_CONFIG_FORMAT_JSON})
		require.NoError(t, err)
		require.NotEmpty(t, response.Result.Warnings)
		require.Contains(t, string(response.ProxyConfigJson), "futureOption")
		if port == "6000" {
			require.Empty(t, response.Result.BlockingErrors)
		} else {
			require.NotEmpty(t, response.Result.BlockingErrors)
		}
	}
}
