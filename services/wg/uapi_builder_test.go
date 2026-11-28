package wg

import (
	"net/netip"
	"testing"

	"github.com/VaalaCat/frp-panel/pb"
	"golang.zx2c4.com/wireguard/conn"
)

func TestNormalizeEndpoint(t *testing.T) {
	tests := []struct {
		name     string
		endpoint *pb.Endpoint
		want     string
	}{
		{
			name:     "UDP IPv6 URI",
			endpoint: &pb.Endpoint{Uri: "udp://[2001:db8::1]:51820"},
			want:     "[2001:db8::1]:51820",
		},
		{
			name:     "uppercase UDP scheme",
			endpoint: &pb.Endpoint{Uri: "UDP://192.0.2.1:51820"},
			want:     "192.0.2.1:51820",
		},
		{
			name:     "websocket URI unchanged",
			endpoint: &pb.Endpoint{Uri: "ws://data-service.vaala.tech:61820/wireguard"},
			want:     "ws://data-service.vaala.tech:61820/wireguard",
		},
		{
			name:     "secure websocket URI unchanged",
			endpoint: &pb.Endpoint{Uri: "wss://data-service.vaala.tech/wireguard"},
			want:     "wss://data-service.vaala.tech/wireguard",
		},
		{
			name:     "raw authority unchanged",
			endpoint: &pb.Endpoint{Uri: "data-service.vaala.tech:61820"},
			want:     "data-service.vaala.tech:61820",
		},
		{
			name:     "UDP path preserved for downstream rejection",
			endpoint: &pb.Endpoint{Uri: "udp://example.com:51820/path"},
			want:     "udp://example.com:51820/path",
		},
		{
			name:     "UDP query preserved for downstream rejection",
			endpoint: &pb.Endpoint{Uri: "udp://example.com:51820?mode=test"},
			want:     "udp://example.com:51820?mode=test",
		},
		{
			name:     "UDP empty query preserved for downstream rejection",
			endpoint: &pb.Endpoint{Uri: "udp://example.com:51820?"},
			want:     "udp://example.com:51820?",
		},
		{
			name:     "UDP fragment preserved for downstream rejection",
			endpoint: &pb.Endpoint{Uri: "udp://example.com:51820#fragment"},
			want:     "udp://example.com:51820#fragment",
		},
		{
			name:     "UDP userinfo preserved for downstream rejection",
			endpoint: &pb.Endpoint{Uri: "udp://user@example.com:51820"},
			want:     "udp://user@example.com:51820",
		},
		{
			name:     "opaque UDP URI preserved for downstream rejection",
			endpoint: &pb.Endpoint{Uri: "udp:example.com:51820"},
			want:     "udp:example.com:51820",
		},
		{
			name:     "ambiguous unbracketed UDP IPv6 preserved",
			endpoint: &pb.Endpoint{Uri: "udp://2001:db8::1:80"},
			want:     "udp://2001:db8::1:80",
		},
		{
			name:     "UDP missing host preserved",
			endpoint: &pb.Endpoint{Uri: "udp://:51820"},
			want:     "udp://:51820",
		},
		{
			name:     "UDP missing port preserved",
			endpoint: &pb.Endpoint{Uri: "udp://example.com"},
			want:     "udp://example.com",
		},
		{
			name:     "UDP invalid port preserved",
			endpoint: &pb.Endpoint{Uri: "udp://example.com:not-a-port"},
			want:     "udp://example.com:not-a-port",
		},
		{
			name:     "UDP out of range port preserved",
			endpoint: &pb.Endpoint{Uri: "udp://example.com:65536"},
			want:     "udp://example.com:65536",
		},
		{
			name:     "UDP zero port preserved",
			endpoint: &pb.Endpoint{Uri: "udp://example.com:0"},
			want:     "udp://example.com:0",
		},
		{
			name:     "legacy host port fallback",
			endpoint: &pb.Endpoint{Host: "127.0.0.1", Port: 51820},
			want:     "127.0.0.1:51820",
		},
		{
			name:     "nil endpoint boundary",
			endpoint: nil,
			want:     "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := normalizeEndpoint(tt.endpoint); got != tt.want {
				t.Fatalf("normalizeEndpoint() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestNormalizeEndpoint_UDPDomainPassesDefaultParser(t *testing.T) {
	const wantPort = 61820
	normalized := normalizeEndpoint(&pb.Endpoint{Uri: "udp://localhost:61820"})

	endpoint, err := conn.NewDefaultBind().ParseEndpoint(normalized)
	if err != nil {
		t.Fatalf("default UDP parser rejected normalizeEndpoint() = %q: %v", normalized, err)
	}
	address, err := netip.ParseAddrPort(endpoint.DstToString())
	if err != nil {
		t.Fatalf("parsed endpoint destination %q is not numeric: %v", endpoint.DstToString(), err)
	}
	if address.Port() != wantPort {
		t.Fatalf("parsed endpoint port = %d, want %d", address.Port(), wantPort)
	}
}
