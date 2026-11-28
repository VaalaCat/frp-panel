package agent

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/VaalaCat/frp-panel/pb"
	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/load"
	"github.com/shirou/gopsutil/v4/mem"
	"github.com/shirou/gopsutil/v4/net"
	"google.golang.org/protobuf/proto"
)

type hostMetricsSampler struct {
	diskRoot string
	netAt    time.Time
	netIO    net.IOCountersStat
}

// newHostMetricsSampler 确定系统盘根目录并建立 CPU 使用率基线。
func newHostMetricsSampler(ctx context.Context) *hostMetricsSampler {
	// 1. Unix 使用根文件系统，Windows 使用系统目录所在的卷。
	root := "/"
	if runtime.GOOS == "windows" {
		root = filepath.VolumeName(os.Getenv("SystemRoot"))
		if root != "" {
			root += string(filepath.Separator)
		}
	}

	// 2. 在首个周期之前记录 CPU 时间。
	_, _ = cpu.PercentWithContext(ctx, 0, false)
	return &hostMetricsSampler{diskRoot: root}
}

// Sample 采集整机资源，保留各项成功读取的值。
func (s *hostMetricsSampler) Sample(ctx context.Context) *pb.AgentMetrics {
	// 1. 记录采样时刻并读取 CPU、内存和系统盘。
	metrics := &pb.AgentMetrics{SampledAtMs: time.Now().UnixMilli()}
	if percent, err := cpu.PercentWithContext(ctx, 0, false); err == nil && len(percent) > 0 {
		metrics.CpuPercent = &percent[0]
	}
	if count, err := cpu.CountsWithContext(ctx, true); err == nil && count > 0 {
		metrics.LogicalCpuCount = proto.Uint32(uint32(count))
	}
	if memory, err := mem.VirtualMemoryWithContext(ctx); err == nil {
		metrics.MemoryUsedBytes = &memory.Used
		metrics.MemoryTotalBytes = &memory.Total
	}
	if s.diskRoot != "" {
		if filesystem, err := disk.UsageWithContext(ctx, s.diskRoot); err == nil {
			metrics.DiskUsedBytes = &filesystem.Used
			metrics.DiskTotalBytes = &filesystem.Total
		}
	}

	// 2. 按整机网卡计数的实际采样间隔分别计算两个方向的速率。
	if counters, err := net.IOCountersWithContext(ctx, false); err == nil && len(counters) > 0 {
		now := time.Now()
		current := counters[0]
		metrics.NetRxBytesPerSecond = hostMetricsRate(s.netIO.BytesRecv, current.BytesRecv, s.netAt, now)
		metrics.NetTxBytesPerSecond = hostMetricsRate(s.netIO.BytesSent, current.BytesSent, s.netAt, now)
		s.netIO, s.netAt = current, now
	}

	// 3. 用节点生命周期读取负载，随后补上主机开机时长。
	if average, err := load.AvgWithContext(ctx); err == nil {
		metrics.Load_1M = &average.Load1
	}
	if uptime, err := host.UptimeWithContext(ctx); err == nil {
		metrics.UptimeSeconds = &uptime
	}
	return metrics
}

// hostMetricsRate 将同一计数器的相邻读数换算成每秒速率。
func hostMetricsRate(previous, current uint64, previousAt, currentAt time.Time) *float64 {
	// 1. 无基线、计数器回退或间隔无效时留空。
	elapsed := currentAt.Sub(previousAt)
	if previousAt.IsZero() || current < previous || elapsed <= 0 {
		return nil
	}
	// 2. 保留成功计算的零速率。
	return proto.Float64(float64(current-previous) / elapsed.Seconds())
}
