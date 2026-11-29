package app

import (
	"sync"
	"testing"

	"github.com/VaalaCat/frp-panel/models"
	"github.com/stretchr/testify/require"
)

func TestRuntimeConfigConcurrentReadAndWrite(t *testing.T) {
	// 1. 调用方修改传入和读出的列表时，应用中的配置保持独立。
	instance := NewApp()
	require.Zero(t, instance.GetRuntimeConfig())
	input := models.RuntimeConfig{ClientIPHeaders: []string{"X-Real-IP"}}
	instance.SetRuntimeConfig(input)
	input.ClientIPHeaders[0] = "changed"
	output := instance.GetRuntimeConfig()
	output.ClientIPHeaders[0] = "changed"
	require.Equal(t, []string{"X-Real-IP"}, instance.GetRuntimeConfig().ClientIPHeaders)

	// 2. 并发发布和读取配置时，每位读者都持有自己的完整副本。
	var readers sync.WaitGroup
	for range 8 {
		readers.Go(func() {
			for range 50 {
				instance.SetRuntimeConfig(models.RuntimeConfig{ClientIPHeaders: []string{"X-Real-IP"}})
				cfg := instance.GetRuntimeConfig()
				if len(cfg.ClientIPHeaders) != 1 || cfg.ClientIPHeaders[0] != "X-Real-IP" {
					t.Errorf("unexpected runtime config: %+v", cfg)
					return
				}
				cfg.ClientIPHeaders[0] = "changed"
			}
		})
	}
	readers.Wait()
}
