package agent

import (
	"context"
	"fmt"
	"time"

	"github.com/VaalaCat/frp-panel/pb"
	"github.com/fatedier/frp/pkg/metrics/mem"
)

func (c *agentControllerImpl) reportFRPTraffic(ctx context.Context, base *pb.AgentBase, sessionID, serverID string) error {
	// ponytail: 沿用 FRP 进程级采集器；同名代理可能混合，实例隔离需升级采集源。
	// 进程标识跨控制连接保持不变，FRPS 重启也继续使用原采集器。
	samples := []*pb.FRPTrafficSample{}
	today := time.Now()
	for _, proxyType := range []string{"tcp", "udp", "tcpmux", "http", "https", "stcp", "xtcp", "sudp"} {
		for _, proxy := range mem.StatsCollector.GetProxiesByType(proxyType) {
			traffic := mem.StatsCollector.GetProxyTraffic(proxy.Name)
			if traffic == nil {
				continue
			}
			for day := 0; day < len(traffic.TrafficIn) && day < len(traffic.TrafficOut); day++ {
				samples = append(samples, &pb.FRPTrafficSample{ProxyName: proxy.Name, ProxyType: proxyType, Day: today.AddDate(0, 0, -day).Format(time.DateOnly), TrafficIn: traffic.TrafficIn[day], TrafficOut: traffic.TrafficOut[day]})
			}
		}
	}
	// 跨日采样直接留给下一轮，避免把新一天的零点计数归到昨天。
	if time.Now().Format(time.DateOnly) != today.Format(time.DateOnly) {
		return nil
	}
	for len(samples) > 0 {
		count := min(len(samples), 1000)
		reportCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		response, err := c.appInstance.GetMasterCli().Call().ReportFRPTraffic(reportCtx, &pb.ReportFRPTrafficRequest{Base: base, SessionId: sessionID, FrpServerId: serverID, ProcessId: c.trafficProcessID, Sequence: c.reportSequence.Add(1), Samples: samples[:count]})
		cancel()
		if err != nil {
			return err
		}
		if response.GetStatus() == nil || response.GetStatus().GetCode() != pb.RespCode_RESP_CODE_SUCCESS {
			return fmt.Errorf("frp traffic report rejected")
		}
		samples = samples[count:]
	}
	return nil
}
