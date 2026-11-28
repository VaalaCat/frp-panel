package agent

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/shirou/gopsutil/v4/common"
	"github.com/stretchr/testify/require"
)

// TestHostMetricsLoadAverage 检查 Agent 按原始单位上报 Linux 的一分钟负载。
func TestHostMetricsLoadAverage(t *testing.T) {
	// 1. 三个窗口分别取不同值，一分钟负载可高于逻辑核数。
	proc := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(proc, "loadavg"), []byte("10546.19 23.40 8.75 2/22522 101\n"), 0600))
	ctx := context.WithValue(t.Context(), common.EnvKey, common.EnvMap{common.HostProcEnvKey: proc})

	// 2. 经真实采样入口读取，验证一分钟窗口和小数精度。
	metrics := newHostMetricsSampler(ctx).Sample(ctx)
	require.NotNil(t, metrics.Load_1M)
	require.Equal(t, 10546.19, metrics.GetLoad_1M())
}
