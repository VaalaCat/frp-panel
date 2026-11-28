package dao

import (
	"errors"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"gorm.io/gorm"
)

func testWireGuardLinkPair() (*models.WireGuardLink, *models.WireGuardLink) {
	forward := &models.WireGuardLink{WireGuardLinkEntity: &models.WireGuardLinkEntity{
		NetworkID:         9,
		FromWireGuardID:   11,
		ToWireGuardID:     12,
		UpBandwidthMbps:   100,
		DownBandwidthMbps: 80,
		LatencyMs:         20,
		Active:            true,
		DialMode:          pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_ACTIVE,
	}}
	reverse := &models.WireGuardLink{WireGuardLinkEntity: &models.WireGuardLinkEntity{
		NetworkID:         9,
		FromWireGuardID:   12,
		ToWireGuardID:     11,
		UpBandwidthMbps:   80,
		DownBandwidthMbps: 100,
		LatencyMs:         20,
		Active:            true,
		DialMode:          pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_PASSIVE,
	}}
	return forward, reverse
}

func TestCreateWireGuardLinkPair_StampsOwnershipAndCreatesBothRows(t *testing.T) {
	ctx, userInfo := newDaoTestCtx(t)
	forward, reverse := testWireGuardLinkPair()

	if err := NewMutation(ctx).CreateWireGuardLinkPair(userInfo, forward, reverse); err != nil {
		t.Fatalf("create link pair: %v", err)
	}
	if forward.ID == 0 || reverse.ID == 0 {
		t.Fatalf("both links must receive IDs, got forward=%d reverse=%d", forward.ID, reverse.ID)
	}
	for name, link := range map[string]*models.WireGuardLink{"forward": forward, "reverse": reverse} {
		if link.UserId != 1 || link.TenantId != 1 {
			t.Fatalf("%s ownership not stamped: user=%d tenant=%d", name, link.UserId, link.TenantId)
		}
	}
	var count int64
	if err := ctx.GetApp().GetDBManager().GetDefaultDB().Model(&models.WireGuardLink{}).Count(&count).Error; err != nil {
		t.Fatalf("count links: %v", err)
	}
	if count != 2 {
		t.Fatalf("expected two link rows, got %d", count)
	}
}

func TestCreateWireGuardLinkPair_ReverseFailureRollsBackBothRows(t *testing.T) {
	ctx, userInfo := newDaoTestCtx(t)
	db := ctx.GetApp().GetDBManager().GetDefaultDB()
	var creates atomic.Int32
	if err := db.Callback().Create().Before("gorm:create").Register("test:fail_second_link_create", func(tx *gorm.DB) {
		if tx.Statement.Schema != nil && tx.Statement.Schema.Table == "wireguard_links" && creates.Add(1) == 2 {
			tx.AddError(errors.New("injected reverse create failure"))
		}
	}); err != nil {
		t.Fatalf("register create callback: %v", err)
	}
	forward, reverse := testWireGuardLinkPair()

	err := NewMutation(ctx).CreateWireGuardLinkPair(userInfo, forward, reverse)
	if err == nil {
		t.Fatal("expected reverse create failure")
	}
	var count int64
	if err := db.Model(&models.WireGuardLink{}).Count(&count).Error; err != nil {
		t.Fatalf("count links: %v", err)
	}
	if count != 0 {
		t.Fatalf("pair transaction must roll back the forward row, got %d rows", count)
	}
}

func TestCreateWireGuardLinkPair_DuplicateDirectionsAreRejected(t *testing.T) {
	ctx, userInfo := newDaoTestCtx(t)
	mutation := NewMutation(ctx)
	forward, reverse := testWireGuardLinkPair()
	if err := mutation.CreateWireGuardLinkPair(userInfo, forward, reverse); err != nil {
		t.Fatalf("create original link pair: %v", err)
	}

	duplicateForward, duplicateReverse := testWireGuardLinkPair()
	if err := mutation.CreateWireGuardLinkPair(userInfo, duplicateForward, duplicateReverse); err == nil {
		t.Fatal("expected duplicate owned directions to be rejected")
	}

	var count int64
	db := ctx.GetApp().GetDBManager().GetDefaultDB()
	if err := db.Model(&models.WireGuardLink{}).Count(&count).Error; err != nil {
		t.Fatalf("count links: %v", err)
	}
	if count != 2 {
		t.Fatalf("duplicate pair attempt must keep only the original pair, got %d rows", count)
	}
}

func TestUpdateWireGuardLinkPair_WritesNullEndpointAndAllMutableColumns(t *testing.T) {
	ctx, userInfo := newDaoTestCtx(t)
	mutation := NewMutation(ctx)
	forward, reverse := testWireGuardLinkPair()
	endpointID := uint(77)
	forward.ToEndpointID = &endpointID
	if err := mutation.CreateWireGuardLinkPair(userInfo, forward, reverse); err != nil {
		t.Fatalf("create link pair: %v", err)
	}

	forward.ToEndpointID = nil
	forward.UpBandwidthMbps = 25
	forward.DownBandwidthMbps = 35
	forward.LatencyMs = 45
	forward.Active = false
	forward.DialMode = pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_PASSIVE
	reverse.UpBandwidthMbps = 35
	reverse.DownBandwidthMbps = 25
	reverse.LatencyMs = 45
	reverse.Active = false
	reverse.DialMode = pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_ACTIVE

	if err := mutation.UpdateWireGuardLinkPair(userInfo, forward, reverse); err != nil {
		t.Fatalf("update link pair: %v", err)
	}
	var got []*models.WireGuardLink
	if err := ctx.GetApp().GetDBManager().GetDefaultDB().Order("id").Find(&got).Error; err != nil {
		t.Fatalf("reload links: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("expected two rows, got %d", len(got))
	}
	if got[0].ToEndpointID != nil || got[0].UpBandwidthMbps != 25 || got[0].DownBandwidthMbps != 35 || got[0].LatencyMs != 45 || got[0].Active || got[0].DialMode != pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_PASSIVE {
		t.Fatalf("forward mutable columns not fully updated: %+v", got[0].WireGuardLinkEntity)
	}
	if got[1].UpBandwidthMbps != 35 || got[1].DownBandwidthMbps != 25 || got[1].LatencyMs != 45 || got[1].Active || got[1].DialMode != pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_ACTIVE {
		t.Fatalf("reverse mutable columns not fully updated: %+v", got[1].WireGuardLinkEntity)
	}
}

func TestUpdateWireGuardLinkPair_UnchangedRowsAffectedZeroSucceeds(t *testing.T) {
	ctx, userInfo := newDaoTestCtx(t)
	mutation := NewMutation(ctx)
	forward, reverse := testWireGuardLinkPair()
	if err := mutation.CreateWireGuardLinkPair(userInfo, forward, reverse); err != nil {
		t.Fatalf("create link pair: %v", err)
	}

	db := ctx.GetApp().GetDBManager().GetDefaultDB()
	if err := db.Callback().Update().After("gorm:update").Register("test:report_zero_affected_link_updates", func(tx *gorm.DB) {
		if tx.Statement.Schema != nil && tx.Statement.Schema.Table == "wireguard_links" {
			tx.RowsAffected = 0
		}
	}); err != nil {
		t.Fatalf("register update callback: %v", err)
	}

	if err := mutation.UpdateWireGuardLinkPair(userInfo, forward, reverse); err != nil {
		t.Fatalf("unchanged update with zero affected-row report must succeed: %v", err)
	}
}

func TestUpdateWireGuardLinkPair_ReverseFailureRollsBackForward(t *testing.T) {
	ctx, userInfo := newDaoTestCtx(t)
	mutation := NewMutation(ctx)
	forward, reverse := testWireGuardLinkPair()
	if err := mutation.CreateWireGuardLinkPair(userInfo, forward, reverse); err != nil {
		t.Fatalf("create link pair: %v", err)
	}
	originalForwardLatency := forward.LatencyMs
	forward.LatencyMs = 91
	reverse.LatencyMs = 92

	db := ctx.GetApp().GetDBManager().GetDefaultDB()
	var updates atomic.Int32
	if err := db.Callback().Update().Before("gorm:update").Register("test:fail_second_link_update", func(tx *gorm.DB) {
		if tx.Statement.Schema != nil && tx.Statement.Schema.Table == "wireguard_links" && updates.Add(1) == 2 {
			tx.AddError(errors.New("injected reverse update failure"))
		}
	}); err != nil {
		t.Fatalf("register update callback: %v", err)
	}

	if err := mutation.UpdateWireGuardLinkPair(userInfo, forward, reverse); err == nil {
		t.Fatal("expected reverse update failure")
	}
	got := loadWireGuardLink(t, db, forward.ID)
	if got.LatencyMs != originalForwardLatency {
		t.Fatalf("pair transaction must roll back forward update, got latency %d want %d", got.LatencyMs, originalForwardLatency)
	}
}

func TestUpdateWireGuardLinkPair_MissingReverseIsRejectedBeforeWrites(t *testing.T) {
	ctx, userInfo := newDaoTestCtx(t)
	mutation := NewMutation(ctx)
	forward, reverse := testWireGuardLinkPair()
	if err := mutation.CreateWireGuardLinkPair(userInfo, forward, reverse); err != nil {
		t.Fatalf("create link pair: %v", err)
	}
	originalForwardLatency := forward.LatencyMs
	forward.LatencyMs = 91
	reverse.ID += 1000

	db := ctx.GetApp().GetDBManager().GetDefaultDB()
	var updates atomic.Int32
	registerWireGuardLinkUpdateCounter(t, db, "test:count_missing_pair_updates", &updates)

	if err := mutation.UpdateWireGuardLinkPair(userInfo, forward, reverse); err == nil {
		t.Fatal("expected missing reverse row to be rejected")
	}
	if got := updates.Load(); got != 0 {
		t.Fatalf("missing reverse row must be rejected before writes, got %d update callbacks", got)
	}
	got := loadWireGuardLink(t, db, forward.ID)
	if got.LatencyMs != originalForwardLatency {
		t.Fatalf("forward row changed before pair validation, got latency %d want %d", got.LatencyMs, originalForwardLatency)
	}
}

func TestUpdateWireGuardLinkPair_ForeignReverseIsRejectedBeforeWrites(t *testing.T) {
	ctx, userInfo := newDaoTestCtx(t)
	mutation := NewMutation(ctx)
	forward, reverse := testWireGuardLinkPair()
	if err := mutation.CreateWireGuardLinkPair(userInfo, forward, reverse); err != nil {
		t.Fatalf("create link pair: %v", err)
	}
	foreignReverse := createForeignReverseWireGuardLink(t, ctx.GetApp().GetDBManager().GetDefaultDB())
	originalForwardLatency := forward.LatencyMs
	forward.LatencyMs = 91

	db := ctx.GetApp().GetDBManager().GetDefaultDB()
	var updates atomic.Int32
	registerWireGuardLinkUpdateCounter(t, db, "test:count_foreign_pair_updates", &updates)

	if err := mutation.UpdateWireGuardLinkPair(userInfo, forward, foreignReverse); err == nil {
		t.Fatal("expected foreign reverse row to be rejected")
	}
	if got := updates.Load(); got != 0 {
		t.Fatalf("foreign reverse row must be rejected before writes, got %d update callbacks", got)
	}
	got := loadWireGuardLink(t, db, forward.ID)
	if got.LatencyMs != originalForwardLatency {
		t.Fatalf("forward row changed before pair ownership validation, got latency %d want %d", got.LatencyMs, originalForwardLatency)
	}
}

func TestDeleteWireGuardLinkPair_ReverseFailureRollsBackBothRows(t *testing.T) {
	ctx, userInfo := newDaoTestCtx(t)
	mutation := NewMutation(ctx)
	forward, reverse := testWireGuardLinkPair()
	if err := mutation.CreateWireGuardLinkPair(userInfo, forward, reverse); err != nil {
		t.Fatalf("create link pair: %v", err)
	}
	db := ctx.GetApp().GetDBManager().GetDefaultDB()
	var deletes atomic.Int32
	if err := db.Callback().Delete().Before("gorm:delete").Register("test:fail_second_link_delete", func(tx *gorm.DB) {
		if tx.Statement.Schema != nil && tx.Statement.Schema.Table == "wireguard_links" && deletes.Add(1) == 2 {
			tx.AddError(errors.New("injected reverse delete failure"))
		}
	}); err != nil {
		t.Fatalf("register delete callback: %v", err)
	}

	err := mutation.DeleteWireGuardLinkPair(userInfo, forward.ID, reverse.ID)
	if err == nil {
		t.Fatal("expected reverse delete failure")
	}
	var count int64
	if err := db.Model(&models.WireGuardLink{}).Count(&count).Error; err != nil {
		t.Fatalf("count links: %v", err)
	}
	if count != 2 {
		t.Fatalf("pair transaction must restore the forward row, got %d rows", count)
	}
}

func TestDeleteWireGuardLinkPair_MissingReverseIsRejectedBeforeDeletes(t *testing.T) {
	ctx, userInfo := newDaoTestCtx(t)
	mutation := NewMutation(ctx)
	forward, reverse := testWireGuardLinkPair()
	if err := mutation.CreateWireGuardLinkPair(userInfo, forward, reverse); err != nil {
		t.Fatalf("create link pair: %v", err)
	}

	db := ctx.GetApp().GetDBManager().GetDefaultDB()
	var deletes atomic.Int32
	registerWireGuardLinkDeleteCounter(t, db, "test:count_missing_pair_deletes", &deletes)

	if err := mutation.DeleteWireGuardLinkPair(userInfo, forward.ID, reverse.ID+1000); err == nil {
		t.Fatal("expected missing reverse row to be rejected")
	}
	if got := deletes.Load(); got != 0 {
		t.Fatalf("missing reverse row must be rejected before deletes, got %d delete callbacks", got)
	}
	assertWireGuardLinkCount(t, db, 2)
}

func TestDeleteWireGuardLinkPair_ForeignReverseIsRejectedBeforeDeletes(t *testing.T) {
	ctx, userInfo := newDaoTestCtx(t)
	mutation := NewMutation(ctx)
	forward, reverse := testWireGuardLinkPair()
	if err := mutation.CreateWireGuardLinkPair(userInfo, forward, reverse); err != nil {
		t.Fatalf("create link pair: %v", err)
	}
	foreignReverse := createForeignReverseWireGuardLink(t, ctx.GetApp().GetDBManager().GetDefaultDB())

	db := ctx.GetApp().GetDBManager().GetDefaultDB()
	var deletes atomic.Int32
	registerWireGuardLinkDeleteCounter(t, db, "test:count_foreign_pair_deletes", &deletes)

	if err := mutation.DeleteWireGuardLinkPair(userInfo, forward.ID, foreignReverse.ID); err == nil {
		t.Fatal("expected foreign reverse row to be rejected")
	}
	if got := deletes.Load(); got != 0 {
		t.Fatalf("foreign reverse row must be rejected before deletes, got %d delete callbacks", got)
	}
	assertWireGuardLinkCount(t, db, 3)
}

func registerWireGuardLinkUpdateCounter(
	t *testing.T,
	db *gorm.DB,
	name string,
	counter *atomic.Int32,
) {
	t.Helper()
	if err := db.Callback().Update().Before("gorm:update").Register(name, func(tx *gorm.DB) {
		if tx.Statement.Schema != nil && tx.Statement.Schema.Table == "wireguard_links" {
			counter.Add(1)
		}
	}); err != nil {
		t.Fatalf("register wireguard link callback: %v", err)
	}
}

func registerWireGuardLinkDeleteCounter(
	t *testing.T,
	db *gorm.DB,
	name string,
	counter *atomic.Int32,
) {
	t.Helper()
	if err := db.Callback().Delete().Before("gorm:delete").Register(name, func(tx *gorm.DB) {
		if tx.Statement.Schema != nil && tx.Statement.Schema.Table == "wireguard_links" {
			counter.Add(1)
		}
	}); err != nil {
		t.Fatalf("register wireguard link callback: %v", err)
	}
}

func createForeignReverseWireGuardLink(t *testing.T, db *gorm.DB) *models.WireGuardLink {
	t.Helper()
	_, foreignReverse := testWireGuardLinkPair()
	foreignReverse.UserId = 2
	foreignReverse.TenantId = 2
	if err := db.Create(foreignReverse).Error; err != nil {
		t.Fatalf("create foreign reverse link: %v", err)
	}
	return foreignReverse
}

func loadWireGuardLink(t *testing.T, db *gorm.DB, id uint) *models.WireGuardLink {
	t.Helper()
	var link models.WireGuardLink
	if err := db.First(&link, id).Error; err != nil {
		t.Fatalf("load wireguard link %d: %v", id, err)
	}
	return &link
}

func assertWireGuardLinkCount(t *testing.T, db *gorm.DB, want int64) {
	t.Helper()
	var count int64
	if err := db.Model(&models.WireGuardLink{}).Count(&count).Error; err != nil {
		t.Fatalf("count wireguard links: %v", err)
	}
	if count != want {
		t.Fatalf("unexpected wireguard link count: got %d want %d", count, want)
	}
}

func TestWireGuardLinkListPagesFollowID(t *testing.T) {
	ctx, userInfo := newDaoTestCtx(t)
	db := ctx.GetApp().GetDBManager().GetDefaultDB()
	// SQLite 对没有 ORDER BY 的查询按存储顺序返回；打开这个开关后改为反向，缺排序时翻页顺序会暴露出来。
	if err := db.Exec("PRAGMA reverse_unordered_selects = ON").Error; err != nil {
		t.Fatalf("reverse unordered selects: %v", err)
	}
	for _, from := range []uint{11, 12, 13} {
		link := &models.WireGuardLink{WireGuardLinkEntity: &models.WireGuardLinkEntity{
			UserId: 1, TenantId: 1, NetworkID: 9, FromWireGuardID: from, ToWireGuardID: 20, Active: true,
		}}
		if err := db.Create(link).Error; err != nil {
			t.Fatalf("seed link from %d: %v", from, err)
		}
	}
	froms := func(page int) []uint {
		t.Helper()
		list, err := NewQuery(ctx).ListWireGuardLinksWithFilters(userInfo, page, 2, 9, "")
		if err != nil {
			t.Fatalf("list page %d: %v", page, err)
		}
		out := make([]uint, 0, len(list))
		for _, link := range list {
			out = append(out, link.FromWireGuardID)
		}
		return out
	}
	if got := froms(1); !slices.Equal(got, []uint{11, 12}) {
		t.Fatalf("first page = %v", got)
	}
	if got := froms(2); !slices.Equal(got, []uint{13}) {
		t.Fatalf("second page = %v", got)
	}
}
