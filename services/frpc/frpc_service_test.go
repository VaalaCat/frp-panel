package frpc

import (
	"context"
	"testing"
	"time"

	"github.com/VaalaCat/frp-panel/utils"
	v1 "github.com/fatedier/frp/pkg/config/v1"
	"github.com/sourcegraph/conc"
	"github.com/stretchr/testify/require"
)

func TestFRPClientServiceValidationAndCopies(t *testing.T) {
	_, err := NewFRPClientService(nil, nil, nil)
	require.Error(t, err)
	c, p, v, err := utils.LoadClientConfig([]byte(`{"serverAddr":"127.0.0.1","serverPort":1,"loginFailExit":true,"metadatas":{"original":"yes"}}`), true)
	require.NoError(t, err)
	h, err := NewFRPClientService(c, p, v)
	require.NoError(t, err)
	c.Metadatas["original"] = "changed"
	require.Equal(t, "yes", h.GetCommonCfg().Metadatas["original"])
	copied := h.GetCommonCfg()
	copied.Metadatas["original"] = "changed again"
	require.Equal(t, "yes", h.GetCommonCfg().Metadatas["original"])
	require.NoError(t, h.Update(nil, nil))
	invalid := &v1.TCPProxyConfig{}
	invalid.Name = "invalid"
	invalid.Type = "tcp"
	invalid.LocalPort = -1
	require.Error(t, h.Update([]v1.ProxyConfigurer{invalid}, nil))
	require.Empty(t, h.GetProxyCfgs())
}

func TestFRPClientServiceRunFailureAndCancellation(t *testing.T) {
	c, p, v, err := utils.LoadClientConfig([]byte(`{"serverAddr":"127.0.0.1","serverPort":1,"loginFailExit":true}`), true)
	require.NoError(t, err)
	h, err := NewFRPClientService(c, p, v)
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	require.Error(t, h.Run(ctx))
	canceled, stop := context.WithCancel(context.Background())
	stop()
	require.ErrorIs(t, h.Run(canceled), context.Canceled)
}

func TestFRPClientServiceRunUsesCallerContext(t *testing.T) {
	for range 10 {
		c, p, v, err := utils.LoadClientConfig([]byte(`{"serverAddr":"127.0.0.1","serverPort":1,"loginFailExit":false}`), true)
		require.NoError(t, err)
		h, err := NewFRPClientService(c, p, v)
		require.NoError(t, err)
		ctx, cancel := context.WithCancel(context.Background())
		workers := conc.NewWaitGroup()
		workers.Go(func() { _ = h.Run(ctx) })
		cancel()
		workers.Wait()
		require.ErrorIs(t, ctx.Err(), context.Canceled)
	}
}
