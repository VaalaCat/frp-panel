package models

import (
	"strings"
	"testing"

	"github.com/VaalaCat/frp-panel/pb"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestWireGuardLinkDialMode_RoundTrip(t *testing.T) {
	for _, dialMode := range []pb.WireGuardLinkDialMode{
		pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_ACTIVE,
		pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_PASSIVE,
	} {
		t.Run(dialMode.String(), func(t *testing.T) {
			in := &pb.WireGuardLink{Id: 9, DialMode: dialMode}
			link := &WireGuardLink{}
			link.FromPB(in)

			if got := link.ToPB().GetDialMode(); got != dialMode {
				t.Fatalf("dial mode must round-trip unchanged, got %s want %s", got, dialMode)
			}
		})
	}
}

func TestWireGuardLinkDialMode_UnspecifiedAndNil(t *testing.T) {
	link := &WireGuardLink{}
	link.FromPB(&pb.WireGuardLink{})
	if got := link.ToPB().GetDialMode(); got != pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_UNSPECIFIED {
		t.Fatalf("zero dial mode must remain unspecified, got %s", got)
	}

	var nilLink *WireGuardLink
	if got := nilLink.ToPB(); got != nil {
		t.Fatalf("nil model must serialize to nil, got %+v", got)
	}
}

func TestWireGuardLinkDialMode_MigrateLegacyTable(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}

	// The fixture mirrors the released table before dial_mode existed.
	if err := db.Exec(`CREATE TABLE wireguard_links (
		id integer PRIMARY KEY,
		created_at datetime,
		updated_at datetime,
		deleted_at datetime,
		user_id integer,
		tenant_id integer,
		network_id integer,
		from_wire_guard_id integer,
		to_wire_guard_id integer,
		to_endpoint_id integer,
		up_bandwidth_mbps integer,
		down_bandwidth_mbps integer,
		latency_ms integer,
		active numeric
	)`).Error; err != nil {
		t.Fatalf("create legacy wireguard_links: %v", err)
	}
	if err := db.Exec(`INSERT INTO wireguard_links (id, from_wire_guard_id, to_wire_guard_id, up_bandwidth_mbps, active)
		VALUES (7, 11, 12, 100, 1)`).Error; err != nil {
		t.Fatalf("seed legacy link: %v", err)
	}

	if err := db.AutoMigrate(&WireGuardLink{}); err != nil {
		t.Fatalf("migrate legacy wireguard_links: %v", err)
	}
	if !db.Migrator().HasColumn(&WireGuardLink{}, "dial_mode") {
		t.Fatal("AutoMigrate must add dial_mode to the legacy table")
	}
	if !db.Migrator().HasIndex(&WireGuardLink{}, "idx_wireguard_links_dial_mode") {
		t.Fatal("AutoMigrate must add an index for dial_mode")
	}

	var migrated struct {
		ID       uint
		FromID   uint `gorm:"column:from_wire_guard_id"`
		DialMode int  `gorm:"column:dial_mode"`
	}
	if err := db.Raw(`SELECT id, from_wire_guard_id, dial_mode FROM wireguard_links WHERE id = 7`).Scan(&migrated).Error; err != nil {
		t.Fatalf("read migrated link: %v", err)
	}
	if migrated.ID != 7 || migrated.FromID != 11 {
		t.Fatalf("legacy row must survive migration, got %+v", migrated)
	}
	if migrated.DialMode != int(pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_UNSPECIFIED) {
		t.Fatalf("legacy row dial_mode must default to unspecified, got %d", migrated.DialMode)
	}

	if err := db.AutoMigrate(&WireGuardLink{}); err != nil {
		t.Fatalf("second migration must be idempotent: %v", err)
	}
	var count int64
	if err := db.Table("wireguard_links").Count(&count).Error; err != nil {
		t.Fatalf("count migrated links: %v", err)
	}
	if count != 1 {
		t.Fatalf("second migration must keep the legacy row, got %d rows", count)
	}
}

const wireGuardLinkOwnedDirectionIndex = "idx_wireguard_links_owned_direction"

func TestWireGuardLinkOwnedDirectionUniqueIndex_AutoMigrateCreatesIndex(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}

	if err := db.AutoMigrate(&WireGuardLink{}); err != nil {
		t.Fatalf("migrate wireguard links: %v", err)
	}
	if !db.Migrator().HasIndex(&WireGuardLink{}, wireGuardLinkOwnedDirectionIndex) {
		t.Fatalf("AutoMigrate must create unique owned-direction index %q", wireGuardLinkOwnedDirectionIndex)
	}
}

func TestValidateWireGuardLinkDirectionUniqueness(t *testing.T) {
	t.Run("missing table is a no-op", func(t *testing.T) {
		db := openWireGuardLinkMigrationTestDB(t)

		if err := validateWireGuardLinkDirectionUniqueness(db); err != nil {
			t.Fatalf("validate missing table: %v", err)
		}
	})

	t.Run("clean direction is accepted", func(t *testing.T) {
		db := openWireGuardLinkMigrationTestDB(t)
		createLegacyWireGuardLinkDirectionTable(t, db)
		seedLegacyWireGuardLinkDirection(t, db, 1)

		if err := validateWireGuardLinkDirectionUniqueness(db); err != nil {
			t.Fatalf("validate clean direction: %v", err)
		}
	})

	t.Run("duplicate direction reports ownership and endpoints", func(t *testing.T) {
		db := openWireGuardLinkMigrationTestDB(t)
		createLegacyWireGuardLinkDirectionTable(t, db)
		seedLegacyWireGuardLinkDirection(t, db, 1)
		seedLegacyWireGuardLinkDirection(t, db, 2)

		err := validateWireGuardLinkDirectionUniqueness(db)
		if err == nil {
			t.Fatal("expected duplicate direction validation failure")
		}
		for _, want := range []string{
			"duplicate wireguard link direction",
			"user_id=7",
			"tenant_id=8",
			"network_id=9",
			"from_wire_guard_id=11",
			"to_wire_guard_id=12",
			"count=2",
		} {
			if !strings.Contains(err.Error(), want) {
				t.Fatalf("duplicate diagnostic %q must contain %q", err, want)
			}
		}
	})
}

func TestWireGuardLinkOwnedDirectionUniqueIndex_AutoMigrateRejectsLegacyDuplicates(t *testing.T) {
	db := openWireGuardLinkMigrationTestDB(t)
	createLegacyWireGuardLinkDirectionTable(t, db)
	seedLegacyWireGuardLinkDirection(t, db, 1)
	seedLegacyWireGuardLinkDirection(t, db, 2)

	if err := db.AutoMigrate(&WireGuardLink{}); err == nil {
		t.Fatal("AutoMigrate must reject duplicate owned directions")
	}
	var count int64
	if err := db.Table((&WireGuardLink{}).TableName()).Count(&count).Error; err != nil {
		t.Fatalf("count legacy rows after rejected migration: %v", err)
	}
	if count != 2 {
		t.Fatalf("rejected migration must not discard duplicates, got %d rows", count)
	}
}

func openWireGuardLinkMigrationTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	return db
}

func createLegacyWireGuardLinkDirectionTable(t *testing.T, db *gorm.DB) {
	t.Helper()
	if err := db.Exec(`CREATE TABLE wireguard_links (
		id integer PRIMARY KEY,
		user_id integer,
		tenant_id integer,
		network_id integer,
		from_wire_guard_id integer,
		to_wire_guard_id integer
	)`).Error; err != nil {
		t.Fatalf("create legacy wireguard_links: %v", err)
	}
}

func seedLegacyWireGuardLinkDirection(t *testing.T, db *gorm.DB, id uint) {
	t.Helper()
	if err := db.Exec(`INSERT INTO wireguard_links (
		id, user_id, tenant_id, network_id, from_wire_guard_id, to_wire_guard_id
	) VALUES (?, 7, 8, 9, 11, 12)`, id).Error; err != nil {
		t.Fatalf("seed legacy wireguard link %d: %v", id, err)
	}
}
