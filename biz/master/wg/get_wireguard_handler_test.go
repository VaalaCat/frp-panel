package wg

import (
	"strconv"
	"testing"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/samber/lo"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// TestAgentIDNullability 锁定 D-nul 的核心不变式:managed 持久化真实 agent_id,
// external 持久化 NULL(不是空串),AdminListWireGuardsWithAgentID("") 不退化成全表查询。
//
// external 行特意用 createTestExternalAP 直接构造(dao.CreateWireGuard),不经
// CreateWireGuard/createExternalDevice 的影子 client 创建流程——那条生产路径在本 task
// (Task 2)里仍按 brief 显式要求保留原行为,只做最小编译修复(external_device.go:96
// `wgModel.AgentID = &shadowID` 依然把一个非 nil 的影子 ID 写进 AgentID),移除它、
// 让 CreateWireGuard 的 external 分支本身产出 NULL 是 Task 7 的范围。这里直接验证的是
// Task 2 真正交付的不变式:AgentID 为 nil 时,gorm 把它落成 SQL NULL 而不是空串
// (uniqueIndex 在 NULL 上互不冲突),不依赖尚未做的 Task 7 迁移。
func TestAgentIDNullability(t *testing.T) {
	ctx, userInfo := newLinkQueryTestCtx(t)
	network := createTestNetworkForAddress(t, ctx, userInfo, "cidnull", "10.0.40.0/24")

	managed := createTestWireGuardForLink(t, ctx, userInfo, "", network.ID, "cidnull-m")
	ext := createTestExternalAP(t, ctx, userInfo, network.ID, "cidnull-ext")

	reloadedExt, err := dao.NewQuery(ctx).GetWireGuardByID(userInfo, ext.ID)
	if err != nil {
		t.Fatalf("reload external: %v", err)
	}
	if reloadedExt.AgentID != nil {
		t.Fatalf("expected external member's AgentID column to be NULL, got %q", *reloadedExt.AgentID)
	}

	reloadedManaged, err := dao.NewQuery(ctx).GetWireGuardByID(userInfo, managed.ID)
	if err != nil {
		t.Fatalf("reload managed: %v", err)
	}
	if reloadedManaged.AgentID == nil || *reloadedManaged.AgentID != managed.AgentIDOrEmpty() {
		t.Fatalf("expected managed member's AgentID column to be %q, got %+v", managed.AgentIDOrEmpty(), reloadedManaged.AgentID)
	}

	empty, err := dao.NewQuery(ctx).AdminListWireGuardsWithAgentID("")
	if err != nil {
		t.Fatalf("AdminListWireGuardsWithAgentID(\"\") returned error: %v", err)
	}
	if len(empty) != 0 {
		t.Fatalf("expected AdminListWireGuardsWithAgentID(\"\") to return empty, got %d rows", len(empty))
	}
}

func wireGuardResponseIDs(items []*pb.WireGuardConfig) []uint32 {
	return lo.Map(items, func(item *pb.WireGuardConfig, _ int) uint32 { return item.GetId() })
}

func linkResponseIDs(items []*pb.WireGuardLink) []uint32 {
	return lo.Map(items, func(item *pb.WireGuardLink, _ int) uint32 { return item.GetId() })
}

func endpointResponseIDs(items []*pb.Endpoint) []uint32 {
	return lo.Map(items, func(item *pb.Endpoint, _ int) uint32 { return item.GetId() })
}

func TestWireGuardAdvertisedEndpoints_OwnerScopedPreload(t *testing.T) {
	ctx, userInfo := newLinkQueryTestCtx(t)
	network := createTestNetworkForAddress(t, ctx, userInfo, "endpoint-owner", "10.60.0.0/24")
	wg := createTestWireGuardForLink(t, ctx, userInfo, "", network.ID, "endpoint-owner")
	db := ctx.GetApp().GetDBManager().GetDefaultDB()

	owned := &models.Endpoint{EndpointEntity: &models.EndpointEntity{
		Host: "owned-visible", Port: 51001, Type: defs.TransportUDP, AgentID: wg.AgentIDOrEmpty(), WireGuardID: lo.ToPtr(wg.ID), UserID: 1, TenantID: 1,
	}}
	foreign := &models.Endpoint{EndpointEntity: &models.EndpointEntity{
		Host: "foreign-hidden", Port: 51002, Type: defs.TransportUDP, AgentID: wg.AgentIDOrEmpty(), WireGuardID: lo.ToPtr(wg.ID), UserID: 1, TenantID: 2,
	}}
	softDeleted := &models.Endpoint{EndpointEntity: &models.EndpointEntity{
		Host: "deleted-hidden", Port: 51003, Type: defs.TransportUDP, AgentID: wg.AgentIDOrEmpty(), WireGuardID: lo.ToPtr(wg.ID), UserID: 1, TenantID: 1,
	}}
	require.NoError(t, db.Create(owned).Error)
	require.NoError(t, db.Create(foreign).Error)
	require.NoError(t, db.Create(softDeleted).Error)
	require.NoError(t, db.Delete(softDeleted).Error)

	getResp, err := GetWireGuard(ctx, &pb.GetWireGuardRequest{Id: lo.ToPtr(uint32(wg.ID))})
	require.NoError(t, err)
	require.Equal(t, []uint32{uint32(owned.ID)}, endpointResponseIDs(getResp.GetWireguardConfig().GetAdvertisedEndpoints()))

	listResp, err := ListWireGuards(ctx, &pb.ListWireGuardsRequest{Page: lo.ToPtr(int32(1)), PageSize: lo.ToPtr(int32(10))})
	require.NoError(t, err)
	require.Len(t, listResp.GetWireguardConfigs(), 1)
	require.Equal(t, []uint32{uint32(owned.ID)}, endpointResponseIDs(listResp.GetWireguardConfigs()[0].GetAdvertisedEndpoints()))
	members, err := dao.NewQuery(ctx).GetWireGuardsByNetworkID(userInfo, network.ID)
	require.NoError(t, err)
	require.Len(t, members, 1)
	require.Equal(t, []uint32{uint32(owned.ID)}, endpointResponseIDs(members[0].ToPB().GetAdvertisedEndpoints()))
}

func TestWireGuardKeyword_FieldMatrixAndLiteralLike(t *testing.T) {
	ctx, userInfo := newLinkQueryTestCtx(t)
	mainNetwork := createTestNetworkForAddress(t, ctx, userInfo, "keyword-main", "10.61.0.0/24")
	otherNetwork := createTestNetworkForAddress(t, ctx, userInfo, "keyword-other", "10.62.0.0/24")
	main := createTestWireGuardForLink(t, ctx, userInfo, "", mainNetwork.ID, "keyword-main")
	other := createTestWireGuardForLink(t, ctx, userInfo, "", otherNetwork.ID, "keyword-other")
	db := ctx.GetApp().GetDBManager().GetDefaultDB()
	require.NoError(t, db.Model(&models.WireGuard{}).Where("id = ?", main.ID).Updates(map[string]any{
		"display_name": "display%literal", "name": "interface_under", "local_address": "10.61.0.99/32",
	}).Error)
	require.NoError(t, db.Exec("UPDATE wireguards SET tags = ? WHERE id = ?", []byte(`["tag!literal"]`), main.ID).Error)

	tests := []struct {
		name    string
		keyword string
		wantIDs []uint32
	}{
		{name: "display name", keyword: "display%literal", wantIDs: []uint32{uint32(main.ID)}},
		{name: "interface", keyword: "interface_under", wantIDs: []uint32{uint32(main.ID)}},
		{name: "local address", keyword: "10.61.0.99", wantIDs: []uint32{uint32(main.ID)}},
		{name: "client id", keyword: main.AgentIDOrEmpty(), wantIDs: []uint32{uint32(main.ID)}},
		{name: "tags", keyword: "tag!literal", wantIDs: []uint32{uint32(main.ID)}},
		{name: "network name", keyword: mainNetwork.Name, wantIDs: []uint32{uint32(main.ID)}},
		{name: "literal percent", keyword: "%", wantIDs: []uint32{uint32(main.ID)}},
		{name: "literal underscore", keyword: "_", wantIDs: []uint32{uint32(main.ID)}},
		{name: "literal escape", keyword: "!", wantIDs: []uint32{uint32(main.ID)}},
		{name: "missing", keyword: "definitely-missing", wantIDs: nil},
		{name: "empty", keyword: "", wantIDs: []uint32{uint32(main.ID), uint32(other.ID)}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp, err := ListWireGuards(ctx, &pb.ListWireGuardsRequest{
				Page: lo.ToPtr(int32(1)), PageSize: lo.ToPtr(int32(20)), Keyword: lo.ToPtr(tt.keyword),
			})
			require.NoError(t, err)
			require.ElementsMatch(t, tt.wantIDs, wireGuardResponseIDs(resp.GetWireguardConfigs()))
			require.EqualValues(t, len(tt.wantIDs), resp.GetTotal())
		})
	}
}

func TestLinkKeyword_FieldMatrixAndLiteralLike(t *testing.T) {
	ctx, userInfo := newLinkQueryTestCtx(t)
	network := createTestNetworkForAddress(t, ctx, userInfo, "link-keyword", "10.63.0.0/24")
	from := createTestWireGuardForLink(t, ctx, userInfo, "", network.ID, "link-percent")
	to := createTestWireGuardForLink(t, ctx, userInfo, "", network.ID, "link-under")
	otherFrom := createTestWireGuardForLink(t, ctx, userInfo, "", network.ID, "link-other-from")
	otherTo := createTestWireGuardForLink(t, ctx, userInfo, "", network.ID, "link-other-to")
	db := ctx.GetApp().GetDBManager().GetDefaultDB()
	require.NoError(t, db.Model(&models.WireGuard{}).Where("id = ?", from.ID).Update("display_name", "from%literal").Error)
	require.NoError(t, db.Model(&models.WireGuard{}).Where("id = ?", to.ID).Update("display_name", "to_under").Error)
	main := &models.WireGuardLink{WireGuardLinkEntity: &models.WireGuardLinkEntity{NetworkID: network.ID, FromWireGuardID: from.ID, ToWireGuardID: to.ID}}
	other := &models.WireGuardLink{WireGuardLinkEntity: &models.WireGuardLinkEntity{NetworkID: network.ID, FromWireGuardID: otherFrom.ID, ToWireGuardID: otherTo.ID}}
	require.NoError(t, dao.NewMutation(ctx).CreateWireGuardLink(userInfo, main))
	require.NoError(t, dao.NewMutation(ctx).CreateWireGuardLink(userInfo, other))

	tests := []struct {
		name    string
		keyword string
		wantIDs []uint32
	}{
		{name: "from display", keyword: "from%literal", wantIDs: []uint32{uint32(main.ID)}},
		{name: "to display", keyword: "to_under", wantIDs: []uint32{uint32(main.ID)}},
		{name: "numeric id", keyword: strconv.FormatUint(uint64(from.ID), 10), wantIDs: []uint32{uint32(main.ID)}},
		{name: "literal percent", keyword: "%", wantIDs: []uint32{uint32(main.ID)}},
		{name: "literal underscore", keyword: "_", wantIDs: []uint32{uint32(main.ID)}},
		{name: "missing", keyword: "definitely-missing", wantIDs: nil},
		{name: "empty", keyword: "", wantIDs: []uint32{uint32(main.ID), uint32(other.ID)}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp, err := ListWireGuardLinks(ctx, &pb.ListWireGuardLinksRequest{
				Page: lo.ToPtr(int32(1)), PageSize: lo.ToPtr(int32(20)), Keyword: lo.ToPtr(tt.keyword),
			})
			require.NoError(t, err)
			require.ElementsMatch(t, tt.wantIDs, linkResponseIDs(resp.GetWireguardLinks()))
			require.EqualValues(t, len(tt.wantIDs), resp.GetTotal())
		})
	}
}

func TestEndpointKeyword_FieldMatrixAndLiteralLike(t *testing.T) {
	ctx, userInfo := newLinkQueryTestCtx(t)
	network := createTestNetworkForAddress(t, ctx, userInfo, "endpoint-keyword", "10.64.0.0/24")
	owner := createTestWireGuardForLink(t, ctx, userInfo, "", network.ID, "endpoint-owner")
	db := ctx.GetApp().GetDBManager().GetDefaultDB()
	require.NoError(t, db.Model(&models.WireGuard{}).Where("id = ?", owner.ID).Update("display_name", "owner-display").Error)
	main := &models.Endpoint{EndpointEntity: &models.EndpointEntity{
		Host: "host%literal", Port: 52001, Uri: "scheme://uri_under", Type: "special-type", AgentID: owner.AgentIDOrEmpty(), WireGuardID: lo.ToPtr(owner.ID), UserID: 1, TenantID: 1,
	}}
	other := &models.Endpoint{EndpointEntity: &models.EndpointEntity{
		Host: "ordinary-host", Port: 52002, Uri: "scheme://ordinary", Type: defs.TransportUDP, AgentID: owner.AgentIDOrEmpty(), WireGuardID: nil, UserID: 1, TenantID: 1,
	}}
	require.NoError(t, db.Create(main).Error)
	require.NoError(t, db.Create(other).Error)

	tests := []struct {
		name    string
		keyword string
		wantIDs []uint32
	}{
		{name: "host", keyword: "host%literal", wantIDs: []uint32{uint32(main.ID)}},
		{name: "uri", keyword: "uri_under", wantIDs: []uint32{uint32(main.ID)}},
		{name: "type", keyword: "special-type", wantIDs: []uint32{uint32(main.ID)}},
		{name: "client id", keyword: owner.AgentIDOrEmpty(), wantIDs: []uint32{uint32(main.ID), uint32(other.ID)}},
		{name: "owner display", keyword: "owner-display", wantIDs: []uint32{uint32(main.ID)}},
		{name: "literal percent", keyword: "%", wantIDs: []uint32{uint32(main.ID)}},
		{name: "literal underscore", keyword: "_", wantIDs: []uint32{uint32(main.ID)}},
		{name: "missing", keyword: "definitely-missing", wantIDs: nil},
		{name: "empty", keyword: "", wantIDs: []uint32{uint32(main.ID), uint32(other.ID)}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp, err := ListEndpoints(ctx, &pb.ListEndpointsRequest{
				Page: lo.ToPtr(int32(1)), PageSize: lo.ToPtr(int32(20)), Keyword: lo.ToPtr(tt.keyword),
			})
			require.NoError(t, err)
			require.ElementsMatch(t, tt.wantIDs, endpointResponseIDs(resp.GetEndpoints()))
			require.EqualValues(t, len(tt.wantIDs), resp.GetTotal())
		})
	}
}

func TestWireGuardToPB_NilAndMissingAssociation(t *testing.T) {
	var nilWireGuard *models.WireGuard
	require.Nil(t, nilWireGuard.ToPB())
	require.Nil(t, (&models.WireGuard{}).ToPB())

	model := &models.WireGuard{WireGuardEntity: &models.WireGuardEntity{DisplayName: "standalone"}}
	require.NotPanics(t, func() {
		got := model.ToPB()
		require.Equal(t, "standalone", got.GetDisplayName())
		require.Empty(t, got.GetNetworkName())
		require.Empty(t, got.GetAccessPointDisplayName())
	})
}

func TestWireGuardLinkToPB_NilAndMissingAssociation(t *testing.T) {
	var nilLink *models.WireGuardLink
	require.Nil(t, nilLink.ToPB())
	require.Nil(t, (&models.WireGuardLink{}).ToPB())

	model := &models.WireGuardLink{WireGuardLinkEntity: &models.WireGuardLinkEntity{FromWireGuardID: 1, ToWireGuardID: 2}}
	require.NotPanics(t, func() {
		got := model.ToPB()
		require.False(t, got.GetFromMemberExists())
		require.False(t, got.GetToMemberExists())
		require.Empty(t, got.GetFromDisplayName())
		require.Empty(t, got.GetToDisplayName())
		require.Nil(t, got.GetToEndpoint())
	})

	fromOnly := &models.WireGuardLink{
		WireGuardLinkEntity: &models.WireGuardLinkEntity{FromWireGuardID: 1, ToWireGuardID: 2},
		FromWireGuard:       &models.WireGuard{WireGuardEntity: &models.WireGuardEntity{}},
	}
	fromOnlyPB := fromOnly.ToPB()
	require.True(t, fromOnlyPB.GetFromMemberExists())
	require.False(t, fromOnlyPB.GetToMemberExists())
	require.Empty(t, fromOnlyPB.GetFromDisplayName())

	endpoint := &models.Endpoint{Model: gorm.Model{ID: 9}, EndpointEntity: &models.EndpointEntity{Host: "edge.example", Port: 51820, Type: defs.TransportUDP}}
	complete := &models.WireGuardLink{
		Model: gorm.Model{ID: 8},
		WireGuardLinkEntity: &models.WireGuardLinkEntity{
			FromWireGuardID: 1, ToWireGuardID: 2, UpBandwidthMbps: 100, DownBandwidthMbps: 80, LatencyMs: 12, Active: true,
		},
		FromWireGuard: &models.WireGuard{WireGuardEntity: &models.WireGuardEntity{DisplayName: "from-name"}},
		ToWireGuard:   &models.WireGuard{WireGuardEntity: &models.WireGuardEntity{DisplayName: "to-name"}},
		ToEndpoint:    endpoint,
	}
	got := complete.ToPB()
	require.Equal(t, uint32(8), got.GetId())
	require.Equal(t, uint32(1), got.GetFromWireguardId())
	require.Equal(t, uint32(2), got.GetToWireguardId())
	require.Equal(t, uint32(100), got.GetUpBandwidthMbps())
	require.Equal(t, uint32(80), got.GetDownBandwidthMbps())
	require.Equal(t, uint32(12), got.GetLatencyMs())
	require.True(t, got.GetActive())
	require.Equal(t, endpoint.ToPB(), got.GetToEndpoint())
	require.Equal(t, "from-name", got.GetFromDisplayName())
	require.Equal(t, "to-name", got.GetToDisplayName())
	require.True(t, got.GetFromMemberExists())
	require.True(t, got.GetToMemberExists())
}

func TestEndpointToPB_NilAndMissingAssociation(t *testing.T) {
	var nilEndpoint *models.Endpoint
	require.Nil(t, nilEndpoint.ToPB())
	require.Nil(t, (&models.Endpoint{}).ToPB())

	model := &models.Endpoint{EndpointEntity: &models.EndpointEntity{Host: "unbound", Port: 1}}
	require.NotPanics(t, func() {
		got := model.ToPB()
		require.Empty(t, got.GetWireguardDisplayName())
	})
}

func TestCrossTenantAssociationNamesAreNotPreloaded(t *testing.T) {
	ctx, userInfo := newLinkQueryTestCtx(t)
	db := ctx.GetApp().GetDBManager().GetDefaultDB()
	foreignNetwork := &models.Network{NetworkEntity: &models.NetworkEntity{Name: "foreign-network", CIDR: "10.4.0.0/24", UserId: 1, TenantId: 2}}
	require.NoError(t, db.Create(foreignNetwork).Error)
	foreignWG := &models.WireGuard{WireGuardEntity: &models.WireGuardEntity{
		Name: "wg0", DisplayName: "foreign-secret", PrivateKey: "key", LocalAddress: "10.4.0.1/32", NetworkID: foreignNetwork.ID, UserId: 1, TenantId: 2,
	}}
	require.NoError(t, db.Create(foreignWG).Error)
	ownedNetwork := createTestNetworkForAddress(t, ctx, userInfo, "owned", "10.5.0.0/24")
	ownedWG := createTestWireGuardForLink(t, ctx, userInfo, "", ownedNetwork.ID, "owned")

	malformedEndpoint := &models.Endpoint{EndpointEntity: &models.EndpointEntity{
		Host: "owned-host", Port: 1234, Type: defs.TransportUDP, AgentID: ownedWG.AgentIDOrEmpty(), WireGuardID: lo.ToPtr(foreignWG.ID), UserID: 1, TenantID: 1,
	}}
	require.NoError(t, db.Create(malformedEndpoint).Error)
	malformedLink := &models.WireGuardLink{WireGuardLinkEntity: &models.WireGuardLinkEntity{
		UserId: 1, TenantId: 1, NetworkID: ownedNetwork.ID, FromWireGuardID: ownedWG.ID, ToWireGuardID: foreignWG.ID,
	}}
	require.NoError(t, db.Create(malformedLink).Error)

	endpoint, err := dao.NewQuery(ctx).GetEndpointByID(userInfo, malformedEndpoint.ID)
	require.NoError(t, err)
	require.Empty(t, endpoint.ToPB().GetWireguardDisplayName())
	link, err := dao.NewQuery(ctx).GetWireGuardLinkByID(userInfo, malformedLink.ID)
	require.NoError(t, err)
	require.Equal(t, ownedWG.DisplayName, link.ToPB().GetFromDisplayName())
	require.True(t, link.ToPB().GetFromMemberExists())
	require.Empty(t, link.ToPB().GetToDisplayName())
	require.False(t, link.ToPB().GetToMemberExists())

	endpointList, err := dao.NewQuery(ctx).ListEndpointsWithFilters(userInfo, 1, 10, "", 0, foreignWG.DisplayName)
	require.NoError(t, err)
	require.Empty(t, endpointList)
	linkList, err := dao.NewQuery(ctx).ListWireGuardLinksWithFilters(userInfo, 1, 10, 0, foreignWG.DisplayName)
	require.NoError(t, err)
	require.Empty(t, linkList)
	wgList, err := dao.NewQuery(ctx).ListWireGuardsWithFilters(userInfo, 1, 10, nil, foreignNetwork.Name)
	require.NoError(t, err)
	require.Empty(t, wgList)
}

func TestWireGuardToPB_PreservesReadableAssociations(t *testing.T) {
	model := &models.WireGuard{
		Model:           gorm.Model{ID: 7},
		WireGuardEntity: &models.WireGuardEntity{DisplayName: "device"},
		Network:         &models.Network{NetworkEntity: &models.NetworkEntity{Name: "office"}},
		AccessPoint:     &models.WireGuard{WireGuardEntity: &models.WireGuardEntity{DisplayName: "gateway"}},
	}
	got := model.ToPB()
	require.Equal(t, "office", got.GetNetworkName())
	require.Equal(t, "gateway", got.GetAccessPointDisplayName())
}

// 用例1 GetWireGuard:external 成员从未导出过 conf(ConfGeneratedAt==nil)时 conf_stale=true。
func TestGetWireGuard_ExternalNeverExported_ConfStaleTrue(t *testing.T) {
	ctx, userInfo := newLinkQueryTestCtx(t)
	network := createTestNetworkForAddress(t, ctx, userInfo, "qs1", "10.0.60.0/24")
	ap := createTestAccessPoint(t, ctx, userInfo, network.ID, "qs1ap", defs.TransportUDP)

	createResp, err := CreateWireGuard(ctx, newExternalCreateReq(uint32(network.ID), uint32(ap.ID), "qs1dev"))
	if err != nil {
		t.Fatalf("create external device failed: %v", err)
	}
	dev := createResp.GetWireguardConfig()

	getResp, err := GetWireGuard(ctx, &pb.GetWireGuardRequest{Id: lo32(dev.GetId())})
	if err != nil {
		t.Fatalf("get wireguard failed: %v", err)
	}
	if !getResp.GetWireguardConfig().GetConfStale() {
		t.Fatalf("expected conf_stale=true for never-exported external device")
	}
}

// 用例2 GetWireGuard:导出后立刻查询,conf_stale=false(不能自我误报,回归 externalConfStale
// 排除自身的逻辑)。
func TestGetWireGuard_ExternalFreshlyExported_ConfStaleFalse(t *testing.T) {
	ctx, userInfo := newLinkQueryTestCtx(t)
	network := createTestNetworkForAddress(t, ctx, userInfo, "qs2", "10.0.61.0/24")
	ap := createTestAccessPoint(t, ctx, userInfo, network.ID, "qs2ap", defs.TransportUDP)

	createResp, err := CreateWireGuard(ctx, newExternalCreateReq(uint32(network.ID), uint32(ap.ID), "qs2dev"))
	if err != nil {
		t.Fatalf("create external device failed: %v", err)
	}
	dev := createResp.GetWireguardConfig()

	if _, _, err := GenExternalDeviceConf(ctx, userInfo, uint(dev.GetId())); err != nil {
		t.Fatalf("export conf failed: %v", err)
	}

	getResp, err := GetWireGuard(ctx, &pb.GetWireGuardRequest{Id: lo32(dev.GetId())})
	if err != nil {
		t.Fatalf("get wireguard failed: %v", err)
	}
	if getResp.GetWireguardConfig().GetConfStale() {
		t.Fatalf("expected conf_stale=false immediately after export")
	}
}

// 用例3 GetWireGuard:managed 成员 conf_stale 恒为 false(该字段只对 external 有意义)。
func TestGetWireGuard_Managed_ConfStaleAlwaysFalse(t *testing.T) {
	ctx, userInfo := newLinkQueryTestCtx(t)
	network := createTestNetworkForAddress(t, ctx, userInfo, "qs3", "10.0.62.0/24")
	managed := createTestWireGuardForLink(t, ctx, userInfo, "", network.ID, "qs3managed")

	getResp, err := GetWireGuard(ctx, &pb.GetWireGuardRequest{Id: lo32(uint32(managed.ID))})
	if err != nil {
		t.Fatalf("get wireguard failed: %v", err)
	}
	if getResp.GetWireguardConfig().GetConfStale() {
		t.Fatalf("expected conf_stale=false for managed member, got true")
	}
}

// lo32 是个小内联帮助函数,把值转换为对应的指针,避免在测试里重复写 lo.ToPtr。
func lo32[T any](v T) *T { return &v }
