package wg

import (
	"testing"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/models"
	"gorm.io/gorm"
)

func wgNode(id uint, backend, member string, eps ...*models.Endpoint) *models.WireGuard {
	return &models.WireGuard{
		Model: gorm.Model{ID: id},
		WireGuardEntity: &models.WireGuardEntity{
			Name:        "n",
			BackendType: backend,
			MemberKind:  member,
		},
		AdvertisedEndpoints: eps,
	}
}

func udpEP(host string) *models.Endpoint {
	return &models.Endpoint{EndpointEntity: &models.EndpointEntity{Host: host, Port: 51820, Type: "udp"}}
}

func wsEP(host string) *models.Endpoint {
	return &models.Endpoint{EndpointEntity: &models.EndpointEntity{Host: host, Port: 443, Type: "ws", Uri: "ws://" + host + ":443/x"}}
}

func TestNodeCapabilityOf(t *testing.T) {
	embedded := NodeCapabilityOf(wgNode(1, "", defs.WGMemberManaged))
	if _, ok := embedded.Transports[defs.TransportWS]; !ok {
		t.Fatal("embedded (default backend) must support ws")
	}
	if !embedded.CanRelay || !embedded.Dynamic {
		t.Fatal("managed embedded must be relay-capable and dynamic")
	}

	kernel := NodeCapabilityOf(wgNode(2, defs.WGBackendKernel, defs.WGMemberManaged))
	if _, ok := kernel.Transports[defs.TransportWS]; ok {
		t.Fatal("kernel backend must not support ws")
	}
	if _, ok := kernel.Transports[defs.TransportUDP]; !ok {
		t.Fatal("kernel backend must support udp")
	}

	ext := NodeCapabilityOf(wgNode(3, "", defs.WGMemberExternal))
	if ext.CanRelay || ext.Dynamic {
		t.Fatal("external must be leaf: CanRelay=false Dynamic=false")
	}
}

func TestUsableEndpoints(t *testing.T) {
	embA := wgNode(1, "", defs.WGMemberManaged)
	embB := wgNode(2, "", defs.WGMemberManaged, wsEP("b"), udpEP("b"))
	kernC := wgNode(3, defs.WGBackendKernel, defs.WGMemberManaged)
	wsOnlyD := wgNode(4, "", defs.WGMemberManaged, wsEP("d"))

	if got := usableEndpoints(embA, embB); len(got) != 2 {
		t.Fatalf("embedded->embedded: want both endpoints usable, got %d", len(got))
	}
	// kernel 端连 ws+udp 混合节点:只剩 udp
	if got := usableEndpoints(kernC, embB); len(got) != 1 || got[0].Type != "udp" {
		t.Fatalf("kernel->mixed: want only udp endpoint, got %+v", got)
	}
	// kernel 端连 ws-only 节点:无可用 endpoint(spec §4.3 "传输能力不交")
	if got := usableEndpoints(kernC, wsOnlyD); len(got) != 0 {
		t.Fatalf("kernel->ws-only: want no usable endpoint, got %d", len(got))
	}
}

func TestPickPeerEndpoint(t *testing.T) {
	embA := wgNode(1, "", defs.WGMemberManaged)
	kernC := wgNode(3, defs.WGBackendKernel, defs.WGMemberManaged)
	mixed := wgNode(2, "", defs.WGMemberManaged, wsEP("b"), udpEP("b"))

	// preferred 可用则用之
	if got := pickPeerEndpoint(embA, mixed, mixed.AdvertisedEndpoints[0]); got == nil || got.Type != "ws" {
		t.Fatalf("preferred ws should be kept for embedded pair, got %+v", got)
	}
	// preferred(ws) 对 kernel 端不可用:降级到首个可用(udp)
	if got := pickPeerEndpoint(kernC, mixed, mixed.AdvertisedEndpoints[0]); got == nil || got.Type != "udp" {
		t.Fatalf("kernel must fall back to udp endpoint, got %+v", got)
	}
	// 完全无可用:nil
	wsOnly := wgNode(4, "", defs.WGMemberManaged, wsEP("d"))
	if got := pickPeerEndpoint(kernC, wsOnly, wsOnly.AdvertisedEndpoints[0]); got != nil {
		t.Fatalf("want nil endpoint when capability sets disjoint, got %+v", got)
	}
}
