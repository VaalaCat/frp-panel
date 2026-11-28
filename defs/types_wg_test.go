package defs

import (
	"testing"

	"github.com/VaalaCat/frp-panel/pb"
)

func TestWireGuardLinkGetReversePreservesDialMode(t *testing.T) {
	for _, dialMode := range []pb.WireGuardLinkDialMode{
		pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_ACTIVE,
		pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_PASSIVE,
	} {
		t.Run(dialMode.String(), func(t *testing.T) {
			link := &WireGuardLink{WireGuardLink: &pb.WireGuardLink{
				FromWireguardId: 1,
				ToWireguardId:   2,
				DialMode:        dialMode,
			}}

			if got := link.GetReverse().GetDialMode(); got != dialMode {
				t.Fatalf("reverse link must preserve dial mode, got %s want %s", got, dialMode)
			}
		})
	}
}
