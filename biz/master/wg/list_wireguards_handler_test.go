package wg

import (
	"testing"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/samber/lo"
	"github.com/stretchr/testify/require"
)

func TestListAndGetWireGuard_DisplayFields(t *testing.T) {
	ctx, userInfo := newLinkQueryTestCtx(t)
	network := createTestNetworkForAddress(t, ctx, userInfo, "display", "10.1.0.0/24")
	accessPoint := createTestAccessPoint(t, ctx, userInfo, network.ID, "display-ap", defs.TransportUDP)
	external, err := CreateWireGuard(ctx, newExternalCreateReq(uint32(network.ID), uint32(accessPoint.ID), "branch-office"))
	require.NoError(t, err)

	got, err := GetWireGuard(ctx, &pb.GetWireGuardRequest{Id: lo.ToPtr(external.GetWireguardConfig().GetId())})
	require.NoError(t, err)
	require.Equal(t, "branch-office", got.GetWireguardConfig().GetDisplayName())
	require.Equal(t, network.Name, got.GetWireguardConfig().GetNetworkName())
	require.Equal(t, accessPoint.DisplayName, got.GetWireguardConfig().GetAccessPointDisplayName())

	list, err := ListWireGuards(ctx, &pb.ListWireGuardsRequest{Page: lo.ToPtr(int32(1)), PageSize: lo.ToPtr(int32(20))})
	require.NoError(t, err)
	byID := make(map[uint32]*pb.WireGuardConfig, len(list.GetWireguardConfigs()))
	for _, item := range list.GetWireguardConfigs() {
		byID[item.GetId()] = item
	}
	require.Equal(t, network.Name, byID[external.GetWireguardConfig().GetId()].GetNetworkName())
	require.Equal(t, accessPoint.DisplayName, byID[external.GetWireguardConfig().GetId()].GetAccessPointDisplayName())

	first := createTestWireGuardForLink(t, ctx, userInfo, "", network.ID, "same-iface-a")
	second := createTestWireGuardForLink(t, ctx, userInfo, "", network.ID, "same-iface-b")
	db := ctx.GetApp().GetDBManager().GetDefaultDB()
	require.NoError(t, db.Model(&models.WireGuard{}).Where("id IN ?", []uint{first.ID, second.ID}).Update("name", "wg0").Error)
	list, err = ListWireGuards(ctx, &pb.ListWireGuardsRequest{Page: lo.ToPtr(int32(1)), PageSize: lo.ToPtr(int32(20)), Keyword: lo.ToPtr("wg0")})
	require.NoError(t, err)
	require.EqualValues(t, 2, list.GetTotal())
	require.ElementsMatch(t, []string{first.DisplayName, second.DisplayName}, []string{
		list.GetWireguardConfigs()[0].GetDisplayName(), list.GetWireguardConfigs()[1].GetDisplayName(),
	})
}

func TestListAndGetLinkAndEndpoint_DisplayFields(t *testing.T) {
	ctx, userInfo := newLinkQueryTestCtx(t)
	network := createTestNetworkForAddress(t, ctx, userInfo, "linked", "10.2.0.0/24")
	from := createTestWireGuardForLink(t, ctx, userInfo, "", network.ID, "linked-from")
	to := createTestWireGuardForLink(t, ctx, userInfo, "", network.ID, "linked-to")
	endpoint := createTestEndpointForLink(t, ctx, userInfo, to.ID, defs.TransportUDP)
	link := &models.WireGuardLink{WireGuardLinkEntity: &models.WireGuardLinkEntity{
		NetworkID: from.NetworkID, FromWireGuardID: from.ID, ToWireGuardID: to.ID, ToEndpointID: lo.ToPtr(endpoint.ID), Active: true,
	}}
	require.NoError(t, dao.NewMutation(ctx).CreateWireGuardLink(userInfo, link))

	getLink, err := GetWireGuardLink(ctx, &pb.GetWireGuardLinkRequest{Id: lo.ToPtr(uint32(link.ID))})
	require.NoError(t, err)
	require.Equal(t, from.DisplayName, getLink.GetWireguardLink().GetFromDisplayName())
	require.Equal(t, to.DisplayName, getLink.GetWireguardLink().GetToDisplayName())
	require.True(t, getLink.GetWireguardLink().GetFromMemberExists())
	require.True(t, getLink.GetWireguardLink().GetToMemberExists())

	listLinks, err := ListWireGuardLinks(ctx, &pb.ListWireGuardLinksRequest{Page: lo.ToPtr(int32(1)), PageSize: lo.ToPtr(int32(10))})
	require.NoError(t, err)
	require.EqualValues(t, 1, listLinks.GetTotal())
	require.Equal(t, from.DisplayName, listLinks.GetWireguardLinks()[0].GetFromDisplayName())
	require.Equal(t, to.DisplayName, listLinks.GetWireguardLinks()[0].GetToDisplayName())
	require.True(t, listLinks.GetWireguardLinks()[0].GetFromMemberExists())
	require.True(t, listLinks.GetWireguardLinks()[0].GetToMemberExists())

	getEndpoint, err := GetEndpoint(ctx, &pb.GetEndpointRequest{Id: lo.ToPtr(uint32(endpoint.ID))})
	require.NoError(t, err)
	require.Equal(t, to.DisplayName, getEndpoint.GetEndpoint().GetWireguardDisplayName())
	listEndpoints, err := ListEndpoints(ctx, &pb.ListEndpointsRequest{Page: lo.ToPtr(int32(1)), PageSize: lo.ToPtr(int32(10))})
	require.NoError(t, err)
	require.NotEmpty(t, listEndpoints.GetEndpoints())
	require.Equal(t, to.DisplayName, listEndpoints.GetEndpoints()[0].GetWireguardDisplayName())
}

func TestKeywordDisplayName_ListAndCountMatch(t *testing.T) {
	ctx, userInfo := newLinkQueryTestCtx(t)
	network := createTestNetworkForAddress(t, ctx, userInfo, "searchable-network", "10.3.0.0/24")
	from := createTestWireGuardForLink(t, ctx, userInfo, "", network.ID, "searchable-source")
	to := createTestWireGuardForLink(t, ctx, userInfo, "", network.ID, "searchable-target")
	endpoint := createTestEndpointForLink(t, ctx, userInfo, to.ID, defs.TransportUDP)
	require.NoError(t, dao.NewMutation(ctx).CreateWireGuardLink(userInfo, &models.WireGuardLink{WireGuardLinkEntity: &models.WireGuardLinkEntity{
		NetworkID: network.ID, FromWireGuardID: from.ID, ToWireGuardID: to.ID,
	}}))

	for name, keyword := range map[string]string{
		"wireguard display": from.DisplayName,
		"network name":      network.Name,
	} {
		t.Run(name, func(t *testing.T) {
			resp, err := ListWireGuards(ctx, &pb.ListWireGuardsRequest{Page: lo.ToPtr(int32(1)), PageSize: lo.ToPtr(int32(10)), Keyword: lo.ToPtr(keyword)})
			require.NoError(t, err)
			require.NotEmpty(t, resp.GetWireguardConfigs())
			require.Equal(t, int32(len(resp.GetWireguardConfigs())), resp.GetTotal())
		})
	}

	links, err := ListWireGuardLinks(ctx, &pb.ListWireGuardLinksRequest{Page: lo.ToPtr(int32(1)), PageSize: lo.ToPtr(int32(10)), Keyword: lo.ToPtr(to.DisplayName)})
	require.NoError(t, err)
	require.Len(t, links.GetWireguardLinks(), 1)
	require.EqualValues(t, 1, links.GetTotal())

	endpoints, err := ListEndpoints(ctx, &pb.ListEndpointsRequest{Page: lo.ToPtr(int32(1)), PageSize: lo.ToPtr(int32(10)), Keyword: lo.ToPtr(to.DisplayName)})
	require.NoError(t, err)
	require.Len(t, endpoints.GetEndpoints(), 1)
	require.EqualValues(t, 1, endpoints.GetTotal())
	require.Equal(t, uint32(endpoint.ID), endpoints.GetEndpoints()[0].GetId())

	missing := "name-that-does-not-exist"
	wgs, err := ListWireGuards(ctx, &pb.ListWireGuardsRequest{Page: lo.ToPtr(int32(1)), PageSize: lo.ToPtr(int32(10)), Keyword: &missing})
	require.NoError(t, err)
	require.Empty(t, wgs.GetWireguardConfigs())
	require.Zero(t, wgs.GetTotal())
	links, err = ListWireGuardLinks(ctx, &pb.ListWireGuardLinksRequest{Page: lo.ToPtr(int32(1)), PageSize: lo.ToPtr(int32(10)), Keyword: &missing})
	require.NoError(t, err)
	require.Empty(t, links.GetWireguardLinks())
	require.Zero(t, links.GetTotal())
	endpoints, err = ListEndpoints(ctx, &pb.ListEndpointsRequest{Page: lo.ToPtr(int32(1)), PageSize: lo.ToPtr(int32(10)), Keyword: &missing})
	require.NoError(t, err)
	require.Empty(t, endpoints.GetEndpoints())
	require.Zero(t, endpoints.GetTotal())
}

// 用例4 ListWireGuards:同一 network 过滤场景下,external 行的 conf_stale 按同批成员的
// UpdatedAt 正确分组计算,且不同 external 行互不干扰,managed 行恒为 false。
func TestListWireGuards_ExternalConfStaleGroupedByNetwork(t *testing.T) {
	ctx, userInfo := newLinkQueryTestCtx(t)
	network := createTestNetworkForAddress(t, ctx, userInfo, "qs4", "10.0.63.0/24")
	ap := createTestAccessPoint(t, ctx, userInfo, network.ID, "qs4ap", defs.TransportUDP)
	member := createTestWireGuardForLink(t, ctx, userInfo, "", network.ID, "qs4member")

	// devA:从未导出 -> stale=true
	createRespA, err := CreateWireGuard(ctx, newExternalCreateReq(uint32(network.ID), uint32(ap.ID), "qs4devA"))
	if err != nil {
		t.Fatalf("create external device A failed: %v", err)
	}
	devA := createRespA.GetWireguardConfig()

	// devB:导出后 member 未再变更 -> stale=false
	createRespB, err := CreateWireGuard(ctx, newExternalCreateReq(uint32(network.ID), uint32(ap.ID), "qs4devB"))
	if err != nil {
		t.Fatalf("create external device B failed: %v", err)
	}
	devB := createRespB.GetWireguardConfig()
	if _, _, err := GenExternalDeviceConf(ctx, userInfo, uint(devB.GetId())); err != nil {
		t.Fatalf("export devB conf failed: %v", err)
	}

	listResp, err := ListWireGuards(ctx, &pb.ListWireGuardsRequest{
		Page: lo32(int32(1)), PageSize: lo32(int32(50)), NetworkId: lo32(uint32(network.ID)),
	})
	if err != nil {
		t.Fatalf("list wireguards failed: %v", err)
	}

	var gotA, gotB, gotManaged bool
	for _, cfg := range listResp.GetWireguardConfigs() {
		switch cfg.GetId() {
		case devA.GetId():
			gotA = true
			if !cfg.GetConfStale() {
				t.Fatalf("expected devA (never exported) conf_stale=true")
			}
		case devB.GetId():
			gotB = true
			if cfg.GetConfStale() {
				t.Fatalf("expected devB (freshly exported) conf_stale=false")
			}
		case uint32(member.ID):
			gotManaged = true
			if cfg.GetConfStale() {
				t.Fatalf("expected managed member conf_stale=false")
			}
		}
	}
	if !gotA || !gotB || !gotManaged {
		t.Fatalf("expected list to contain devA/devB/managed member, got %d rows", len(listResp.GetWireguardConfigs()))
	}
}
