package utils_test

import (
	"testing"

	"github.com/VaalaCat/frp-panel/utils"
)

func TestAllocateIP(t *testing.T) {
	ip, err := utils.AllocateIP("192.168.1.0/24", []string{"192.168.1.1/24"}, "192.168.1.1")
	if err != nil {
		t.Errorf("AllocateIP() failed: %v", err)
	}
	t.Logf("AllocateIP() = %v", ip)
}

func TestIsIPFree_StrictHostBounds(t *testing.T) {
	tests := []struct {
		name string
		ip   string
		want bool
	}{
		{name: "network address", ip: "10.0.60.0", want: false},
		{name: "first host", ip: "10.0.60.1", want: true},
		{name: "last host", ip: "10.0.60.2", want: true},
		{name: "broadcast", ip: "10.0.60.3", want: false},
		{name: "broadcast plus one", ip: "10.0.60.4", want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := utils.IsIPFree("10.0.60.0/30", nil, tt.ip)
			if err != nil {
				t.Fatalf("IsIPFree: %v", err)
			}
			if got != tt.want {
				t.Fatalf("IsIPFree(%q)=%v, want %v", tt.ip, got, tt.want)
			}
		})
	}
}
