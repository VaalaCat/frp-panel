package agent

import (
	"net"
	"testing"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
)

// fakeWG 实现 app.WireGuard 中 runDiagnose 用到的最小方法(GetIfceConfig)，
// 其余方法在被调用时 panic —— runDiagnose 的测试路径不应触达它们。
type fakeWG struct {
	app.WireGuard
	cfg *defs.WireGuardConfig
}

func (f *fakeWG) GetIfceConfig() (*defs.WireGuardConfig, error) {
	return f.cfg, nil
}

// fakeWGWithPeers 按 agentID -> allowedIPs 构造一个只支持 GetIfceConfig 的 fake WireGuard 服务。
func fakeWGWithPeers(t *testing.T, peers map[string][]string) app.WireGuard {
	t.Helper()
	pbPeers := make([]*pb.WireGuardPeerConfig, 0, len(peers))
	for agentID, allowedIPs := range peers {
		pbPeers = append(pbPeers, &pb.WireGuardPeerConfig{
			AgentId:    agentID,
			AllowedIps: allowedIPs,
			VirtualIp:  allowedIPs[0],
		})
	}
	return &fakeWG{
		cfg: &defs.WireGuardConfig{
			WireGuardConfig: &pb.WireGuardConfig{
				Peers: pbPeers,
			},
		},
	}
}

func TestRunDiagnosePath(t *testing.T) {
	svc := fakeWGWithPeers(t, map[string][]string{
		// agentID -> allowed ips
		"peer-a": {"10.0.0.2/32", "192.168.1.0/24"},
		"peer-b": {"10.0.0.3/32"},
	})
	t.Run("target inside peer allowed ips", func(t *testing.T) {
		resp := runDiagnose(svc, &pb.WGDiagnoseRequest{TargetVirtualIp: "192.168.1.50", Kinds: []string{"path"}})
		r := resp.GetResults()[0]
		if !r.GetOk() || r.GetNextHopAgentId() != "peer-a" {
			t.Fatalf("want next hop peer-a, got %+v", r)
		}
	})
	t.Run("target not routed", func(t *testing.T) {
		resp := runDiagnose(svc, &pb.WGDiagnoseRequest{TargetVirtualIp: "172.31.0.1", Kinds: []string{"path"}})
		r := resp.GetResults()[0]
		if r.GetOk() || r.GetError() == "" {
			t.Fatalf("unrouted target must fail with reason, got %+v", r)
		}
	})
	t.Run("malformed target ip", func(t *testing.T) {
		resp := runDiagnose(svc, &pb.WGDiagnoseRequest{TargetVirtualIp: "garbage", Kinds: []string{"path"}})
		if resp.GetResults()[0].GetOk() {
			t.Fatal("garbage ip must fail")
		}
	})
	t.Run("port probe against local listener", func(t *testing.T) {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatalf("failed to start local listener: %v", err)
		}
		addr := ln.Addr().(*net.TCPAddr)

		resp := runDiagnose(svc, &pb.WGDiagnoseRequest{
			TargetVirtualIp: "127.0.0.1",
			Kinds:           []string{"port"},
			Port:            uint32(addr.Port),
		})
		r := resp.GetResults()[0]
		if !r.GetOk() {
			t.Fatalf("want ok probing live listener, got %+v", r)
		}

		ln.Close()

		resp = runDiagnose(svc, &pb.WGDiagnoseRequest{
			TargetVirtualIp: "127.0.0.1",
			Kinds:           []string{"port"},
			Port:            uint32(addr.Port),
		})
		r = resp.GetResults()[0]
		if r.GetOk() {
			t.Fatalf("want failure probing closed listener, got %+v", r)
		}
	})
	t.Run("unknown kind reported as error result", func(t *testing.T) {
		resp := runDiagnose(svc, &pb.WGDiagnoseRequest{Kinds: []string{"bogus"}})
		if resp.GetResults()[0].GetOk() {
			t.Fatal("unknown kind must produce error result, not silent skip")
		}
	})
}
