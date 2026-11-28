package agent

import (
	"fmt"
	"net"
	"net/netip"
	"time"

	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	probing "github.com/prometheus-community/pro-bing"
)

// WGDiagnoseEvent 处理 master 下发的诊断指令(spec §8)。
// 按 wireguard_id 定位本机接口,逐 kind 执行并汇总;单 kind 失败不影响其余 kind。
func WGDiagnoseEvent(ctx *app.Context, req *pb.WGDiagnoseRequest) (*pb.WGDiagnoseResponse, error) {
	if req.GetWireguardId() == 0 {
		return nil, fmt.Errorf("wireguard id is required")
	}
	mgr := ctx.GetApp().GetWireGuardManager()
	var target app.WireGuard
	for _, svc := range mgr.GetAllServices() {
		if cfg, err := svc.GetIfceConfig(); err == nil && cfg.GetId() == req.GetWireguardId() {
			target = svc
			break
		}
	}
	if target == nil {
		return nil, fmt.Errorf("wireguard %d is not running on this agent", req.GetWireguardId())
	}
	return runDiagnose(target, req), nil
}

// runDiagnose 是可注入 svc 的纯逻辑,供测试直接调用。
func runDiagnose(svc app.WireGuard, req *pb.WGDiagnoseRequest) *pb.WGDiagnoseResponse {
	resp := &pb.WGDiagnoseResponse{}
	for _, kind := range req.GetKinds() {
		r := &pb.WGDiagnoseResult{Kind: kind}
		switch kind {
		case "ping":
			diagnosePing(req.GetTargetVirtualIp(), r)
		case "port":
			diagnosePort(req.GetTargetVirtualIp(), req.GetPort(), r)
		case "path":
			diagnosePath(svc, req.GetTargetVirtualIp(), r)
		default:
			r.Error = fmt.Sprintf("unknown diagnose kind %q", kind)
		}
		resp.Results = append(resp.Results, r)
	}
	return resp
}

func diagnosePing(target string, r *pb.WGDiagnoseResult) {
	pinger, err := probing.NewPinger(target)
	if err != nil {
		r.Error = err.Error()
		return
	}
	pinger.Count = 3
	pinger.Timeout = 3 * time.Second
	// 使用 pro-bing 默认的非特权 UDP 探测模式，Agent 进程无需额外的原始套接字权限。
	if err := pinger.Run(); err != nil {
		r.Error = err.Error()
		return
	}
	stats := pinger.Statistics()
	if stats.PacketsRecv == 0 {
		r.Error = "no icmp reply"
		return
	}
	r.Ok = true
	r.RttMs = uint32(stats.AvgRtt.Milliseconds())
}

func diagnosePort(target string, port uint32, r *pb.WGDiagnoseResult) {
	if port == 0 {
		r.Error = "port is required for kind=port"
		return
	}
	start := time.Now()
	conn, err := net.DialTimeout("tcp", fmt.Sprintf("%s:%d", target, port), 3*time.Second)
	if err != nil {
		r.Error = err.Error()
		return
	}
	_ = conn.Close()
	r.Ok = true
	r.RttMs = uint32(time.Since(start).Milliseconds())
}

// diagnosePath 本机视角下一跳:目标落在哪个 peer 的 AllowedIPs(spec §8:非真 traceroute,
// 端到端路径由 master 逐跳拼接)。
func diagnosePath(svc app.WireGuard, target string, r *pb.WGDiagnoseResult) {
	addr, err := netip.ParseAddr(target)
	if err != nil {
		r.Error = fmt.Sprintf("invalid target ip: %v", err)
		return
	}
	cfg, err := svc.GetIfceConfig()
	if err != nil {
		r.Error = err.Error()
		return
	}
	bestBits := -1
	for _, p := range cfg.GetPeers() {
		for _, cidr := range p.GetAllowedIps() {
			prefix, err := netip.ParsePrefix(cidr)
			if err != nil || !prefix.Contains(addr) {
				continue
			}
			if prefix.Bits() > bestBits { // 最长前缀匹配,与内核路由决策一致
				bestBits = prefix.Bits()
				r.NextHopVirtualIp = p.GetVirtualIp()
				r.NextHopAgentId = p.GetAgentId()
			}
		}
	}
	if bestBits < 0 {
		r.Error = "target is not covered by any peer allowed ips"
		return
	}
	r.Ok = true
}
