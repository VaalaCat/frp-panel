//go:build !windows

package wg

import (
	"testing"
	"time"

	"github.com/VaalaCat/frp-panel/models"
)

func TestApplyPolicyOverride_ZeroFieldsKeepDefaults(t *testing.T) {
	pol := DefaultRoutingPolicy(nil, nil, nil)
	ApplyPolicyOverride(&pol, models.RoutingPolicyParams{}) // 全零
	if pol.PinnedEdgeDiscount != 0.8 || pol.RouteSwitchCooldown != 180*time.Second {
		t.Fatalf("zero override must keep defaults: %+v", pol)
	}
}

func TestApplyPolicyOverride_SetFieldsWin(t *testing.T) {
	pol := DefaultRoutingPolicy(nil, nil, nil)
	ApplyPolicyOverride(&pol, models.RoutingPolicyParams{
		PinnedEdgeDiscount:     0.9,
		RouteSwitchCooldownSec: 60,
		LatencyBucketMs:        10,
	})
	if pol.PinnedEdgeDiscount != 0.9 || pol.RouteSwitchCooldown != 60*time.Second || pol.LatencyBucketMs != 10 {
		t.Fatalf("override not applied: %+v", pol)
	}
}

func TestApplyPolicyOverride_InvalidDiscountIgnored(t *testing.T) {
	pol := DefaultRoutingPolicy(nil, nil, nil)
	ApplyPolicyOverride(&pol, models.RoutingPolicyParams{PinnedEdgeDiscount: 1.5}) // 越界
	if pol.PinnedEdgeDiscount != 0.8 {
		t.Fatalf("invalid discount must be ignored, got %v", pol.PinnedEdgeDiscount)
	}
}
