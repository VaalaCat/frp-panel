package wg

import (
	"context"
	"testing"
	"time"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/datatypes"
	"gorm.io/gorm"
)

func TestRouteEventToPB(t *testing.T) {
	ev := &models.WGRouteEvent{
		Model:    gorm.Model{ID: 7, CreatedAt: time.Unix(1234, 0)},
		PlanHash: "abc",
		ChangeSummary: datatypes.NewJSONType(models.RouteChangeSummary{
			Added: []models.EdgeRef{{From: 1, To: 2}},
		}),
	}
	p := routeEventToPB(ev)
	if p.GetId() != 7 || p.GetCreatedAtUnix() != 1234 || p.GetPlanHash() != "abc" {
		t.Fatalf("basic fields wrong: %+v", p)
	}
	if p.GetChangeSummaryJson() == "" || p.GetChangeSummaryJson() == "null" {
		t.Fatalf("summary json empty")
	}
}

func TestRouteEventToPB_NilSafe(t *testing.T) {
	if p := routeEventToPB(nil); p != nil {
		t.Fatalf("nil event must give nil pb")
	}
}

func prepareRouteEventTest(t *testing.T) (*app.Context, models.UserInfo, *models.Network) {
	t.Helper()
	ctx, userInfo := newLinkQueryTestCtx(t)
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	pool, err := db.DB()
	require.NoError(t, err)
	pool.SetMaxOpenConns(1)
	t.Cleanup(func() { require.NoError(t, pool.Close()) })
	require.NoError(t, db.AutoMigrate(&models.WGRouteEvent{}))
	ctx.GetApp().GetDBManager().SetDB(defs.DBTypeSQLite3, defs.DBRoleLogDB, db)
	network := createTestNetworkForAddress(t, ctx, userInfo, "route-events", "10.0.70.0/24")
	return ctx, userInfo, network
}

func createRouteEvent(t *testing.T, ctx *app.Context, networkID uint, summary models.RouteChangeSummary) {
	t.Helper()
	if err := ctx.GetApp().GetDBManager().GetLogDB().Create(&models.WGRouteEvent{
		NetworkID: networkID, PlanHash: "plan", ChangeSummary: datatypes.NewJSONType(summary),
	}).Error; err != nil {
		t.Fatalf("create route event: %v", err)
	}
}

func TestListRouteEvents_ResolvesCurrentNamesForInvolvedExistingMembers(t *testing.T) {
	ctx, userInfo, network := prepareRouteEventTest(t)
	first := createTestWireGuardForLink(t, ctx, userInfo, "embedded", network.ID, "event-first")
	second := createTestWireGuardForLink(t, ctx, userInfo, "embedded", network.ID, "event-second")
	deleted := createTestWireGuardForLink(t, ctx, userInfo, "embedded", network.ID, "event-deleted")
	unrelated := createTestWireGuardForLink(t, ctx, userInfo, "embedded", network.ID, "event-unrelated")

	otherNetwork := createTestNetworkForAddress(t, ctx, userInfo, "route-events-other", "10.0.71.0/24")
	otherNetworkMember := createTestWireGuardForLink(t, ctx, userInfo, "embedded", otherNetwork.ID, "event-other-network")

	foreign := testWireGuardWithDisplayName(t, 0, "foreign-event-client", "foreign event")
	foreign.NetworkID = network.ID
	foreign.UserId = 2
	foreign.TenantId = 2
	foreign.Name = "foreign-event"
	foreign.LocalAddress = "10.0.70.99/32"
	foreign.ListenPort = 51999
	foreign.WsListenPort = 52999
	if err := ctx.GetApp().GetDBManager().GetDefaultDB().Create(foreign).Error; err != nil {
		t.Fatalf("seed foreign member: %v", err)
	}

	createRouteEvent(t, ctx, network.ID, models.RouteChangeSummary{
		Added: []models.EdgeRef{
			{From: uint32(first.ID), To: uint32(second.ID)},
			{From: uint32(first.ID), To: uint32(second.ID)},
			{From: uint32(otherNetworkMember.ID), To: uint32(foreign.ID)},
		},
		Removed: []models.EdgeRef{{From: uint32(second.ID), To: uint32(deleted.ID)}},
	})

	if err := ctx.GetApp().GetDBManager().GetDefaultDB().Model(first).Updates(map[string]any{
		"display_name": "renamed first",
		"private_key":  "",
	}).Error; err != nil {
		t.Fatalf("rename first member: %v", err)
	}
	if err := dao.NewMutation(ctx).DeleteWireGuard(userInfo, deleted.ID); err != nil {
		t.Fatalf("delete member: %v", err)
	}

	networkID := uint32(network.ID)
	resp, err := ListRouteEvents(ctx, &pb.ListRouteEventsRequest{NetworkId: &networkID})
	if err != nil {
		t.Fatalf("list route events: %v", err)
	}
	got := resp.GetWireguardDisplayNames()
	if len(got) != 2 || got[uint32(first.ID)] != "renamed first" || got[uint32(second.ID)] != second.DisplayName {
		t.Fatalf("unexpected current display names: %+v", got)
	}
	for _, absentID := range []uint32{uint32(deleted.ID), uint32(unrelated.ID), uint32(otherNetworkMember.ID), uint32(foreign.ID)} {
		if _, ok := got[absentID]; ok {
			t.Fatalf("WG %d must not be included in display names: %+v", absentID, got)
		}
	}
}

func TestListRouteEvents_EmptyEventsAndSummaryReturnEmptyMap(t *testing.T) {
	ctx, _, network := prepareRouteEventTest(t)
	networkID := uint32(network.ID)
	resp, err := ListRouteEvents(ctx, &pb.ListRouteEventsRequest{NetworkId: &networkID})
	if err != nil {
		t.Fatalf("list empty route events: %v", err)
	}
	if resp.WireguardDisplayNames == nil || len(resp.WireguardDisplayNames) != 0 {
		t.Fatalf("expected initialized empty display-name map, got %+v", resp.WireguardDisplayNames)
	}

	createRouteEvent(t, ctx, network.ID, models.RouteChangeSummary{})
	resp, err = ListRouteEvents(ctx, &pb.ListRouteEventsRequest{NetworkId: &networkID})
	if err != nil {
		t.Fatalf("list empty-summary route event: %v", err)
	}
	if resp.WireguardDisplayNames == nil || len(resp.WireguardDisplayNames) != 0 {
		t.Fatalf("expected empty map for empty summary, got %+v", resp.WireguardDisplayNames)
	}
}

func TestListRouteEvents_RejectsForeignNetworkOwner(t *testing.T) {
	ctx, _, network := prepareRouteEventTest(t)
	foreignUser := &models.UserEntity{UserID: 2, TenantID: 2}
	foreignCtx := app.NewContext(context.WithValue(context.Background(), defs.UserInfoKey, foreignUser), ctx.GetApp())
	networkID := uint32(network.ID)
	if _, err := ListRouteEvents(foreignCtx, &pb.ListRouteEventsRequest{NetworkId: &networkID}); err == nil {
		t.Fatal("expected foreign network owner to be rejected")
	}
}
