package wg

import (
	"strings"
	"testing"
)

func TestValidateAdvertisedRoutes(t *testing.T) {
	tests := []struct {
		name    string
		routes  []string
		network string
		others  map[uint][]string
		wantErr string
	}{
		{name: "valid single route", routes: []string{"192.168.1.0/24"}, network: "10.0.0.0/24"},
		{name: "empty routes ok", routes: nil, network: "10.0.0.0/24"},
		{name: "malformed cidr", routes: []string{"not-a-cidr"}, network: "10.0.0.0/24", wantErr: "invalid advertised route"},
		{name: "overlaps network cidr", routes: []string{"10.0.0.128/25"}, network: "10.0.0.0/24", wantErr: "overlaps network"},
		{name: "overlaps other member", routes: []string{"192.168.1.0/24"}, network: "10.0.0.0/24",
			others: map[uint][]string{7: {"192.168.1.128/25"}}, wantErr: "overlaps route advertised by member 7"},
		{name: "self excluded from overlap check", routes: []string{"192.168.1.0/24"}, network: "10.0.0.0/24",
			others: map[uint][]string{5: {"192.168.1.0/24"}}}, // selfID=5
		{name: "ipv6 rejected", routes: []string{"fd00::/64"}, network: "10.0.0.0/24", wantErr: "only ipv4"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateAdvertisedRoutes(tt.routes, tt.network, tt.others, 5)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("want error containing %q, got %v", tt.wantErr, err)
			}
		})
	}
}
