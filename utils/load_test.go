package utils

import (
	"path/filepath"
	"testing"

	v1 "github.com/fatedier/frp/pkg/config/v1"
	"github.com/sourcegraph/conc/pool"
	"github.com/stretchr/testify/require"
)

func TestLoadConfigureFromContent(t *testing.T) {
	content := []byte(`[[proxies]]
name = "ssh"
type = "tcp"
localIP = "127.0.0.1"
localPort = 22
remotePort = 6000`)

	allCfg := &v1.ClientConfig{}

	if err := LoadConfigureFromContent(content, allCfg, true); err != nil {
		t.Error(err)
	}
	t.Logf("%+v", allCfg)
}

func TestLoadServerConfigReturnsTokenSourceError(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing-token")
	config := []byte(`{"auth":{"method":"token","tokenSource":{"type":"file","file":{"path":"` + missing + `"}}}}`)

	loaded, err := LoadServerConfig(config, true)
	require.Error(t, err)
	require.Nil(t, loaded)
}

func TestCloneClientConfigCompletedTypes(t *testing.T) {
	c, p, v, err := LoadClientConfig([]byte(`{"user":"alice","metadatas":{"x":"original"},"proxies":[{"type":"tcp","name":"p","localPort":8000,"annotations":{"x":"original"},"transport":{"bandwidthLimit":"1MB"}}],"visitors":[{"type":"stcp","name":"v","serverName":"p","secretKey":"key","bindPort":8001}]}`), true)
	require.NoError(t, err)
	cc, pp, vv, err := CloneClientConfig(c, p, v)
	require.NoError(t, err)
	require.Equal(t, "alice.p", pp[0].GetBaseConfig().Name)
	require.Equal(t, "alice.v", vv[0].GetBaseConfig().Name)
	require.IsType(t, &v1.TCPProxyConfig{}, pp[0])
	require.IsType(t, &v1.STCPVisitorConfig{}, vv[0])
	require.Equal(t, p[0].GetBaseConfig().Transport.BandwidthLimit, pp[0].GetBaseConfig().Transport.BandwidthLimit)
	cc.Metadatas["x"] = "changed"
	pp[0].GetBaseConfig().Annotations["x"] = "changed"
	vv[0].GetBaseConfig().SecretKey = "changed"
	require.Equal(t, "original", c.Metadatas["x"])
	require.Equal(t, "original", p[0].GetBaseConfig().Annotations["x"])
	require.Equal(t, "key", v[0].GetBaseConfig().SecretKey)
}

func TestCloneClientConfigConcurrentParsing(t *testing.T) {
	content := []byte(`{"proxies":[{"type":"tcp","name":"p","localPort":8000}],"visitors":[{"type":"stcp","name":"v","serverName":"p","secretKey":"key","bindPort":8001}]}`)
	common, proxies, visitors, err := LoadClientConfig(content, true)
	require.NoError(t, err)
	workers := pool.New().WithMaxGoroutines(4).WithErrors()
	for index := range 100 {
		workers.Go(func() error {
			_, _, _, err := LoadClientConfig(content, index%2 == 0)
			return err
		})
		workers.Go(func() error {
			_, _, _, err := CloneClientConfig(common, proxies, visitors)
			return err
		})
	}
	require.NoError(t, workers.Wait())
}
