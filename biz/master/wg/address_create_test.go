package wg

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/glebarez/sqlite"
	"github.com/go-sql-driver/mysql"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/samber/lo"
	"github.com/sourcegraph/conc/pool"
	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"
	"gorm.io/gorm"
)

type sqliteConstraintError struct {
	message string
	code    int
}

func (e *sqliteConstraintError) Error() string { return e.message }
func (e *sqliteConstraintError) Code() int     { return e.code }

func newAddressCreateModel(t *testing.T, networkID uint, agentID, displayName string) *models.WireGuard {
	t.Helper()
	key, err := wgtypes.GeneratePrivateKey()
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	return &models.WireGuard{WireGuardEntity: &models.WireGuardEntity{
		Name: "wg-" + agentID, DisplayName: displayName, AgentID: lo.ToPtr(agentID), NetworkID: networkID,
		MemberKind: defs.WGMemberManaged, PrivateKey: key.String(),
	}}
}

func TestCreateWireGuardWithAddress_AutoAndManual(t *testing.T) {
	tests := []struct {
		name, desired, occupied, want string
		wantErr                       string
	}{
		{name: "auto first address", want: "10.0.48.1/24"},
		{name: "manual free", desired: "10.0.48.9", want: "10.0.48.9/24"},
		{name: "manual occupied never falls back", desired: "10.0.48.5", occupied: "10.0.48.5/24", wantErr: "address already in use"},
		{name: "manual out of range", desired: "10.1.48.5", wantErr: "out of range"},
		{name: "manual invalid", desired: "not-an-ip", wantErr: "invalid address"},
	}
	for i, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, userInfo := newLinkQueryTestCtx(t)
			network := createTestNetworkForAddress(t, ctx, userInfo, fmt.Sprintf("create-%d", i), "10.0.48.0/24")
			if tt.occupied != "" {
				createTestWireGuardWithAddress(t, ctx, userInfo, network.ID, "occupied", tt.occupied)
			}
			agentID := fmt.Sprintf("address-client-%d", i)
			if err := dao.NewMutation(ctx).CreateAgent(userInfo, &models.Agent{AgentID: agentID, Secret: "secret"}); err != nil {
				t.Fatalf("create client: %v", err)
			}
			member := newAddressCreateModel(t, network.ID, agentID, "address-member-"+fmt.Sprint(i))
			err := createWireGuardWithAddress(ctx, userInfo, member, tt.desired)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("expected %q, got %v", tt.wantErr, err)
				}
				if tt.name == "manual out of range" && strings.Contains(err.Error(), "already in use") {
					t.Fatalf("out-of-range address was reported as occupied: %v", err)
				}
				var count int64
				ctx.GetApp().GetDBManager().GetDefaultDB().Model(&models.WireGuard{}).Where("display_name = ?", member.DisplayName).Count(&count)
				if count != 0 {
					t.Fatalf("failed create persisted %d rows", count)
				}
				return
			}
			if err != nil {
				t.Fatalf("create: %v", err)
			}
			if member.ID == 0 || member.LocalAddress != tt.want {
				t.Fatalf("got id=%d address=%q, want persisted id and %q", member.ID, member.LocalAddress, tt.want)
			}
			reloaded, err := dao.NewQuery(ctx).GetWireGuardByID(userInfo, member.ID)
			if err != nil || reloaded.LocalAddress != tt.want {
				t.Fatalf("reload got address=%q err=%v", reloaded.LocalAddress, err)
			}
		})
	}
}

func TestCreateWireGuard_ManualAddressStrictHostBounds(t *testing.T) {
	tests := []struct {
		name, desired, want string
		wantErr             string
	}{
		{name: "network address", desired: "10.0.62.0", wantErr: "out of range"},
		{name: "first host", desired: "10.0.62.1", want: "10.0.62.1/30"},
		{name: "last host", desired: "10.0.62.2", want: "10.0.62.2/30"},
		{name: "broadcast", desired: "10.0.62.3", wantErr: "out of range"},
		{name: "broadcast plus one", desired: "10.0.62.4", wantErr: "out of range"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, userInfo := newLinkQueryTestCtx(t)
			network := createTestNetworkForAddress(t, ctx, userInfo, "strict-"+tt.name, "10.0.62.0/30")
			agentID := "strict-" + tt.name
			createOwnedManagedAgent(t, ctx, userInfo, agentID)
			resp, err := CreateWireGuard(ctx, &pb.CreateWireGuardRequest{WireguardConfig: &pb.WireGuardConfig{
				AgentId: agentID, InterfaceName: "wg0", NetworkId: uint32(network.ID), LocalAddress: tt.desired, MemberKind: defs.WGMemberManaged,
			}})
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("expected %q, got response=%+v err=%v", tt.wantErr, resp, err)
				}
				var count int64
				ctx.GetApp().GetDBManager().GetDefaultDB().Model(&models.WireGuard{}).Count(&count)
				if count != 0 {
					t.Fatalf("failed create persisted %d members", count)
				}
				return
			}
			if err != nil || resp.GetWireguardConfig().GetLocalAddress() != tt.want {
				t.Fatalf("got response=%+v err=%v, want address %q", resp, err, tt.want)
			}
		})
	}
}

func TestCreateWireGuard_AutoAddressExhaustedDoesNotPersist(t *testing.T) {
	ctx, userInfo := newLinkQueryTestCtx(t)
	network := createTestNetworkForAddress(t, ctx, userInfo, "strict-exhausted", "10.0.63.0/30")
	createTestWireGuardWithAddress(t, ctx, userInfo, network.ID, "strict-exhausted-a", "10.0.63.1/30")
	createTestWireGuardWithAddress(t, ctx, userInfo, network.ID, "strict-exhausted-b", "10.0.63.2/30")
	createOwnedManagedAgent(t, ctx, userInfo, "strict-exhausted-new")
	_, err := CreateWireGuard(ctx, &pb.CreateWireGuardRequest{WireguardConfig: &pb.WireGuardConfig{
		AgentId: "strict-exhausted-new", InterfaceName: "wg0", NetworkId: uint32(network.ID), MemberKind: defs.WGMemberManaged,
	}})
	if err == nil || !strings.Contains(err.Error(), "exhausted") {
		t.Fatalf("expected exhaustion error, got %v", err)
	}
	var count int64
	ctx.GetApp().GetDBManager().GetDefaultDB().Model(&models.WireGuard{}).Where("agent_id = ?", "strict-exhausted-new").Count(&count)
	if count != 0 {
		t.Fatalf("exhausted create persisted %d rows", count)
	}
}

func TestWireGuardUniqueConflictClassifiers(t *testing.T) {
	tests := []struct {
		name        string
		err         error
		wantDisplay bool
		wantAddress bool
	}{
		{name: "sqlite display columns", err: &sqliteConstraintError{message: "constraint failed: UNIQUE constraint failed: wireguards.network_id, wireguards.display_name (2067)", code: 2067}, wantDisplay: true},
		{name: "sqlite address columns", err: &sqliteConstraintError{message: "constraint failed: UNIQUE constraint failed: wireguards.network_id, wireguards.local_address (2067)", code: 2067}, wantAddress: true},
		{name: "postgres display", err: &pgconn.PgError{Code: "23505", ConstraintName: "idx_network_display_name"}, wantDisplay: true},
		{name: "postgres address", err: &pgconn.PgError{Code: "23505", ConstraintName: "idx_network_local_address"}, wantAddress: true},
		{name: "mysql display", err: &mysql.MySQLError{Number: 1062, Message: "Duplicate entry '1-edge' for key 'idx_network_display_name'"}, wantDisplay: true},
		{name: "mysql address", err: &mysql.MySQLError{Number: 1062, Message: "Duplicate entry '1-10.0.0.1/24' for key 'idx_network_local_address'"}, wantAddress: true},
		{name: "index name in connection error", err: errors.New("connection reset while reading idx_network_display_name")},
		{name: "index name in ddl error", err: errors.New("cannot create index idx_network_local_address")},
		{name: "ordinary index mention", err: errors.New("idx_network_display_name is unavailable")},
		{name: "unique constraint inspection connection error", err: errors.New("cannot inspect unique constraint idx_network_display_name: connection reset")},
		{name: "unique constraint ddl error", err: errors.New("cannot create unique constraint idx_network_local_address")},
		{name: "other sqlite unique", err: &sqliteConstraintError{message: "UNIQUE constraint failed: wireguards.listen_port, wireguards.agent_id", code: 2067}},
		{name: "postgres non unique", err: &pgconn.PgError{Code: "42P07", ConstraintName: "idx_network_display_name"}},
		{name: "mysql non duplicate", err: &mysql.MySQLError{Number: 2013, Message: "lost connection for idx_network_local_address"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := isDisplayNameUniqueConflict(tt.err); got != tt.wantDisplay {
				t.Fatalf("display classifier=%v, want %v for %T: %v", got, tt.wantDisplay, tt.err, tt.err)
			}
			if got := isLocalAddressUniqueConflict(tt.err); got != tt.wantAddress {
				t.Fatalf("address classifier=%v, want %v for %T: %v", got, tt.wantAddress, tt.err, tt.err)
			}
		})
	}
}

func requireUnpersistedWireGuardModel(t *testing.T, member *models.WireGuard) {
	t.Helper()
	if member.ID != 0 || !member.CreatedAt.IsZero() || !member.UpdatedAt.IsZero() || member.DeletedAt.Valid || member.LocalAddress != "" {
		t.Fatalf("failed model retained persistence state: model=%+v local_address=%q", member.Model, member.LocalAddress)
	}
}

func TestCreateWireGuardWithAddress_CleansModelAfterErrors(t *testing.T) {
	t.Run("invalid entity", func(t *testing.T) {
		ctx, userInfo := newLinkQueryTestCtx(t)
		failed := &models.WireGuard{Model: gorm.Model{ID: 99, CreatedAt: time.Now(), UpdatedAt: time.Now()}}
		if err := createWireGuardWithAddress(ctx, userInfo, failed, ""); err == nil {
			t.Fatal("expected invalid entity error")
		}
		if failed.ID != 0 || !failed.CreatedAt.IsZero() || !failed.UpdatedAt.IsZero() || failed.DeletedAt.Valid {
			t.Fatalf("invalid entity retained persistence state: %+v", failed.Model)
		}
	})

	t.Run("manual address conflict", func(t *testing.T) {
		ctx, userInfo := newLinkQueryTestCtx(t)
		network := createTestNetworkForAddress(t, ctx, userInfo, "cleanup-manual", "10.0.68.0/24")
		createTestWireGuardWithAddress(t, ctx, userInfo, network.ID, "cleanup-manual-used", "10.0.68.9/24")
		createOwnedManagedAgent(t, ctx, userInfo, "cleanup-manual-new")
		failed := newAddressCreateModel(t, network.ID, "cleanup-manual-new", "manual-new")
		if err := createWireGuardWithAddress(ctx, userInfo, failed, "10.0.68.9"); err == nil || !strings.Contains(err.Error(), "already in use") {
			t.Fatalf("expected manual conflict, got %v", err)
		}
		requireUnpersistedWireGuardModel(t, failed)
	})

	t.Run("display conflict", func(t *testing.T) {
		ctx, userInfo := newLinkQueryTestCtx(t)
		network := createTestNetworkForAddress(t, ctx, userInfo, "cleanup-display", "10.0.64.0/24")
		for _, agentID := range []string{"cleanup-display-a", "cleanup-display-b"} {
			createOwnedManagedAgent(t, ctx, userInfo, agentID)
		}
		first := newAddressCreateModel(t, network.ID, "cleanup-display-a", "same")
		if err := createWireGuardWithAddress(ctx, userInfo, first, ""); err != nil {
			t.Fatalf("seed: %v", err)
		}
		failed := newAddressCreateModel(t, network.ID, "cleanup-display-b", "same")
		if err := createWireGuardWithAddress(ctx, userInfo, failed, ""); err == nil {
			t.Fatal("expected display conflict")
		}
		requireUnpersistedWireGuardModel(t, failed)
	})

	t.Run("other unique", func(t *testing.T) {
		ctx, userInfo := newLinkQueryTestCtx(t)
		network := createTestNetworkForAddress(t, ctx, userInfo, "cleanup-other-unique", "10.0.65.0/24")
		for _, agentID := range []string{"cleanup-unique-a", "cleanup-unique-b"} {
			createOwnedManagedAgent(t, ctx, userInfo, agentID)
		}
		first := newAddressCreateModel(t, network.ID, "cleanup-unique-a", "unique-a")
		first.ListenPort = 51999
		if err := createWireGuardWithAddress(ctx, userInfo, first, ""); err != nil {
			t.Fatalf("seed: %v", err)
		}
		failed := newAddressCreateModel(t, network.ID, "cleanup-unique-a", "unique-b")
		failed.Name = "wg-other"
		failed.ListenPort = 51999
		if err := createWireGuardWithAddress(ctx, userInfo, failed, ""); err == nil {
			t.Fatal("expected other unique conflict")
		}
		requireUnpersistedWireGuardModel(t, failed)
	})

	t.Run("ordinary trigger error", func(t *testing.T) {
		ctx, userInfo := newLinkQueryTestCtx(t)
		network := createTestNetworkForAddress(t, ctx, userInfo, "cleanup-trigger", "10.0.66.0/24")
		createOwnedManagedAgent(t, ctx, userInfo, "cleanup-trigger")
		db := ctx.GetApp().GetDBManager().GetDefaultDB()
		if err := db.Exec(`CREATE TRIGGER reject_wireguard BEFORE INSERT ON wireguards BEGIN SELECT RAISE(ABORT, 'ordinary insert failure'); END`).Error; err != nil {
			t.Fatalf("create trigger: %v", err)
		}
		failed := newAddressCreateModel(t, network.ID, "cleanup-trigger", "trigger")
		if err := createWireGuardWithAddress(ctx, userInfo, failed, ""); err == nil || !strings.Contains(err.Error(), "ordinary insert failure") {
			t.Fatalf("expected trigger error, got %v", err)
		}
		requireUnpersistedWireGuardModel(t, failed)
	})

	t.Run("local unique retries exhausted", func(t *testing.T) {
		ctx, userInfo := newLinkQueryTestCtx(t)
		network := createTestNetworkForAddress(t, ctx, userInfo, "cleanup-retry", "10.0.67.0/24")
		createOwnedManagedAgent(t, ctx, userInfo, "cleanup-retry")
		db := ctx.GetApp().GetDBManager().GetDefaultDB()
		trigger := `CREATE TRIGGER force_local_conflict BEFORE INSERT ON wireguards BEGIN
			INSERT INTO wireguards (created_at, updated_at, name, user_id, tenant_id, private_key, display_name, local_address, agent_id, network_id, member_kind)
			VALUES (CURRENT_TIMESTAMP, CURRENT_TIMESTAMP, 'forced', NEW.user_id, NEW.tenant_id, 'key', 'forced-' || NEW.display_name, NEW.local_address, NULL, NEW.network_id, 'external');
		END`
		if err := db.Exec(trigger).Error; err != nil {
			t.Fatalf("create trigger: %v", err)
		}
		failed := newAddressCreateModel(t, network.ID, "cleanup-retry", "retry")
		started := time.Now()
		err := createWireGuardWithAddress(ctx, userInfo, failed, "")
		if err == nil || !strings.Contains(err.Error(), "wireguards.network_id, wireguards.local_address") {
			t.Fatalf("expected final local unique error, got %v", err)
		}
		if time.Since(started) < 25*time.Millisecond {
			t.Fatalf("expected retries before exhaustion, elapsed %v", time.Since(started))
		}
		requireUnpersistedWireGuardModel(t, failed)
	})
}

func TestCreateWireGuardWithAddress_DisplayNameNetworkScope(t *testing.T) {
	ctx, userInfo := newLinkQueryTestCtx(t)
	firstNetwork := createTestNetworkForAddress(t, ctx, userInfo, "display-scope-a", "10.0.49.0/24")
	if err := dao.NewMutation(ctx).CreateNetwork(userInfo, &models.NetworkEntity{Name: "net-addr-display-scope-b", CIDR: "10.0.50.0/24"}); err != nil {
		t.Fatalf("create second network: %v", err)
	}
	networks, err := dao.NewQuery(ctx).ListNetworks(userInfo, 1, 10, nil)
	if err != nil {
		t.Fatalf("list networks: %v", err)
	}
	var secondNetworkID uint
	for _, network := range networks {
		if network.ID != firstNetwork.ID {
			secondNetworkID = network.ID
		}
	}
	for _, agentID := range []string{"scope-a", "scope-b", "scope-c"} {
		if err := dao.NewMutation(ctx).CreateAgent(userInfo, &models.Agent{AgentID: agentID, Secret: "secret"}); err != nil {
			t.Fatalf("create client: %v", err)
		}
	}
	first := newAddressCreateModel(t, firstNetwork.ID, "scope-a", "shared-name")
	if err := createWireGuardWithAddress(ctx, userInfo, first, ""); err != nil {
		t.Fatalf("first create: %v", err)
	}
	duplicate := newAddressCreateModel(t, firstNetwork.ID, "scope-b", "shared-name")
	if err := createWireGuardWithAddress(ctx, userInfo, duplicate, ""); err == nil || !strings.Contains(err.Error(), "already contains member") {
		t.Fatalf("expected same-network conflict, got %v", err)
	}
	otherNetwork := newAddressCreateModel(t, secondNetworkID, "scope-c", "shared-name")
	if err := createWireGuardWithAddress(ctx, userInfo, otherNetwork, ""); err != nil {
		t.Fatalf("same display name in another network: %v", err)
	}
}

func newConcurrentAddressCreateContext(t *testing.T) (*app.Context, models.UserInfo) {
	t.Helper()
	dsn := filepath.Join(t.TempDir(), "concurrent.db") + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite file: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("sql db: %v", err)
	}
	sqlDB.SetMaxOpenConns(4)
	if err := db.AutoMigrate(&models.Agent{}, &models.Network{}, &models.WireGuard{}, &models.Endpoint{}, &models.WireGuardLink{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	dbm := models.NewDBManager(defs.DBTypeSQLite3)
	dbm.SetDB(defs.DBTypeSQLite3, defs.DBRoleDefault, db)
	application := app.NewApp()
	application.SetDBManager(dbm)
	userInfo := &models.UserEntity{UserID: 1, TenantID: 1}
	return app.NewContext(context.WithValue(context.Background(), defs.UserInfoKey, userInfo), application), userInfo
}

func TestCreateWireGuard_ConcurrentAutoAddressesAreDistinct(t *testing.T) {
	ctx, userInfo := newConcurrentAddressCreateContext(t)
	if err := dao.NewMutation(ctx).CreateNetwork(userInfo, &models.NetworkEntity{Name: "concurrent", CIDR: "10.0.51.0/24"}); err != nil {
		t.Fatalf("create network: %v", err)
	}
	networks, err := dao.NewQuery(ctx).ListNetworks(userInfo, 1, 10, nil)
	if err != nil || len(networks) != 1 {
		t.Fatalf("load network: %v %+v", err, networks)
	}
	for _, agentID := range []string{"concurrent-a", "concurrent-b"} {
		if err := dao.NewMutation(ctx).CreateAgent(userInfo, &models.Agent{AgentID: agentID, Secret: "secret"}); err != nil {
			t.Fatalf("create owned client: %v", err)
		}
	}
	members := []*models.WireGuard{
		newAddressCreateModel(t, networks[0].ID, "concurrent-a", "concurrent-a"),
		newAddressCreateModel(t, networks[0].ID, "concurrent-b", "concurrent-b"),
	}
	p := pool.New().WithMaxGoroutines(2).WithErrors()
	for _, member := range members {
		member := member
		p.Go(func() error { return createWireGuardWithAddress(ctx, userInfo, member, "") })
	}
	if err := p.Wait(); err != nil {
		t.Fatalf("concurrent creates: %v", err)
	}
	addresses := []string{members[0].LocalAddress, members[1].LocalAddress}
	sort.Strings(addresses)
	if addresses[0] == addresses[1] || addresses[0] != "10.0.51.1/24" || addresses[1] != "10.0.51.2/24" {
		t.Fatalf("expected distinct first addresses, got %v", addresses)
	}
}
