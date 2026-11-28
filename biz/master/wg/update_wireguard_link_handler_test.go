package wg

import (
	"testing"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/dao"
)

func TestUpdateWireGuardLink_SwitchesDirectionAndClearsEndpoint(t *testing.T) {
	ctx, userInfo := newLinkQueryTestCtx(t)
	from := createTestWireGuardForLink(t, ctx, userInfo, "", 1, "update-from")
	to := createTestWireGuardForLink(t, ctx, userInfo, "", 1, "update-to")
	toEndpoint := createTestEndpointForLink(t, ctx, userInfo, to.ID, defs.TransportUDP)

	created, err := CreateWireGuardLink(ctx, &pb.CreateWireGuardLinkRequest{WireguardLink: &pb.WireGuardLink{
		FromWireguardId:   uint32(from.ID),
		ToWireguardId:     uint32(to.ID),
		UpBandwidthMbps:   100,
		DownBandwidthMbps: 80,
		LatencyMs:         20,
		Active:            true,
		DialMode:          pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_ACTIVE,
		ToEndpoint:        &pb.Endpoint{Id: uint32(toEndpoint.ID)},
	}})
	if err != nil {
		t.Fatalf("create link: %v", err)
	}

	_, err = UpdateWireGuardLink(ctx, &pb.UpdateWireGuardLinkRequest{WireguardLink: &pb.WireGuardLink{
		Id:                created.GetWireguardLink().GetId(),
		FromWireguardId:   uint32(from.ID),
		ToWireguardId:     uint32(to.ID),
		UpBandwidthMbps:   55,
		DownBandwidthMbps: 65,
		LatencyMs:         30,
		Active:            true,
		DialMode:          pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_PASSIVE,
		ToEndpoint:        &pb.Endpoint{Id: 0},
	}})
	if err != nil {
		t.Fatalf("update link: %v", err)
	}

	forward, err := dao.NewQuery(ctx).GetWireGuardLinkByID(userInfo, uint(created.GetWireguardLink().GetId()))
	if err != nil {
		t.Fatalf("reload forward: %v", err)
	}
	reverse, err := dao.NewQuery(ctx).GetWireGuardLinkByWireGuardIDs(userInfo, to.ID, from.ID)
	if err != nil {
		t.Fatalf("reload reverse: %v", err)
	}
	if forward.DialMode != pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_PASSIVE || forward.ToEndpointID != nil {
		t.Fatalf("forward must be PASSIVE with SQL NULL endpoint, got %+v", forward.WireGuardLinkEntity)
	}
	if reverse.DialMode != pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_ACTIVE || reverse.ToEndpointID != nil {
		t.Fatalf("reverse must be ACTIVE without stale endpoint, got %+v", reverse.WireGuardLinkEntity)
	}
	if reverse.UpBandwidthMbps != 65 || reverse.DownBandwidthMbps != 55 || reverse.LatencyMs != 30 {
		t.Fatalf("reverse metrics must mirror the request, got %+v", reverse.WireGuardLinkEntity)
	}
}
