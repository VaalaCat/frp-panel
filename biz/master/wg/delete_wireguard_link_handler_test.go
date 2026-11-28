package wg

import (
	"testing"

	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/samber/lo"
)

func TestDeleteWireGuardLink_DeletesBothDirections(t *testing.T) {
	ctx, userInfo := newLinkQueryTestCtx(t)
	from := createTestWireGuardForLink(t, ctx, userInfo, "", 1, "delete-from")
	to := createTestWireGuardForLink(t, ctx, userInfo, "", 1, "delete-to")
	created, err := CreateWireGuardLink(ctx, &pb.CreateWireGuardLinkRequest{WireguardLink: &pb.WireGuardLink{
		FromWireguardId: uint32(from.ID),
		ToWireguardId:   uint32(to.ID),
		Active:          true,
		DialMode:        pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_AUTO,
	}})
	if err != nil {
		t.Fatalf("create link: %v", err)
	}

	if _, err := DeleteWireGuardLink(ctx, &pb.DeleteWireGuardLinkRequest{Id: lo.ToPtr(created.GetWireguardLink().GetId())}); err != nil {
		t.Fatalf("delete link: %v", err)
	}
	var count int64
	if err := ctx.GetApp().GetDBManager().GetDefaultDB().Model(&models.WireGuardLink{}).Count(&count).Error; err != nil {
		t.Fatalf("count links: %v", err)
	}
	if count != 0 {
		t.Fatalf("expected both link directions deleted, got %d rows", count)
	}
}
