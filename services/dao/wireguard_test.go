package dao

import (
	"slices"
	"strings"
	"testing"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/samber/lo"
)

func TestCreateWireGuard_ValidatesFieldsByMemberKind(t *testing.T) {
	tests := []struct {
		name    string
		entity  *models.WireGuardEntity
		wantErr bool
	}{
		{name: "managed valid", entity: &models.WireGuardEntity{Name: "wg0", DisplayName: "managed", MemberKind: defs.WGMemberManaged, AgentID: lo.ToPtr("client-a"), NetworkID: 1, LocalAddress: "10.0.0.1/24", PrivateKey: "private"}},
		{name: "managed name required", entity: &models.WireGuardEntity{DisplayName: "managed", MemberKind: defs.WGMemberManaged, NetworkID: 1, LocalAddress: "10.0.0.1/24", PrivateKey: "private"}, wantErr: true},
		{name: "external name may be empty", entity: &models.WireGuardEntity{DisplayName: "external", MemberKind: defs.WGMemberExternal, NetworkID: 1, LocalAddress: "10.0.0.2/24", PublicKey: "public"}},
		{name: "external display name required", entity: &models.WireGuardEntity{MemberKind: defs.WGMemberExternal, NetworkID: 1, LocalAddress: "10.0.0.2/24", PublicKey: "public"}, wantErr: true},
		{name: "local address required", entity: &models.WireGuardEntity{Name: "wg0", DisplayName: "managed", MemberKind: defs.WGMemberManaged, NetworkID: 1, PrivateKey: "private"}, wantErr: true},
		{name: "one key required", entity: &models.WireGuardEntity{Name: "wg0", DisplayName: "managed", MemberKind: defs.WGMemberManaged, NetworkID: 1, LocalAddress: "10.0.0.1/24"}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateWireGuardForCreate(&models.WireGuard{WireGuardEntity: tt.entity})
			if tt.wantErr && (err == nil || !strings.Contains(err.Error(), "invalid wireguard fields")) {
				t.Fatalf("expected validation error, got %v", err)
			}
			if !tt.wantErr && err != nil {
				t.Fatalf("expected valid, got %v", err)
			}
		})
	}
}

func TestGetWireGuardDisplayNamesByIDs_ScopesRequestedCurrentRows(t *testing.T) {
	ctx, userInfo := newDaoTestCtx(t)
	db := ctx.GetApp().GetDBManager().GetDefaultDB()
	seed := func(name, displayName string, networkID uint, userID, tenantID uint32) *models.WireGuard {
		t.Helper()
		member := &models.WireGuard{WireGuardEntity: &models.WireGuardEntity{
			Name: name, DisplayName: displayName, NetworkID: networkID, UserId: userID, TenantId: tenantID,
			LocalAddress: "10.90.0." + name + "/32",
		}}
		if err := db.Create(member).Error; err != nil {
			t.Fatalf("seed %s: %v", name, err)
		}
		return member
	}

	requested := seed("1", "requested", 10, 1, 1)
	unrequested := seed("2", "unrequested", 10, 1, 1)
	otherNetwork := seed("3", "other-network", 11, 1, 1)
	foreignUser := seed("4", "foreign-user", 10, 2, 1)
	foreignTenant := seed("5", "foreign-tenant", 10, 1, 2)
	deleted := seed("6", "deleted", 10, 1, 1)
	if err := db.Delete(deleted).Error; err != nil {
		t.Fatalf("soft delete member: %v", err)
	}

	got, err := NewQuery(ctx).GetWireGuardDisplayNamesByIDs(userInfo, 10, []uint{
		requested.ID, otherNetwork.ID, foreignUser.ID, foreignTenant.ID, deleted.ID,
	})
	if err != nil {
		t.Fatalf("get display names: %v", err)
	}
	if len(got) != 1 || got[uint32(requested.ID)] != "requested" {
		t.Fatalf("unexpected scoped names: %+v", got)
	}
	if _, ok := got[uint32(unrequested.ID)]; ok {
		t.Fatalf("unrequested member leaked: %+v", got)
	}
}

func TestGetWireGuardDisplayNamesByIDs_EmptyIDsReturnsInitializedMap(t *testing.T) {
	ctx, userInfo := newDaoTestCtx(t)
	got, err := NewQuery(ctx).GetWireGuardDisplayNamesByIDs(userInfo, 10, nil)
	if err != nil {
		t.Fatalf("empty IDs: %v", err)
	}
	if got == nil || len(got) != 0 {
		t.Fatalf("expected initialized empty map, got %+v", got)
	}
}

func TestWireGuardListPagesFollowID(t *testing.T) {
	ctx, userInfo := newDaoTestCtx(t)
	db := ctx.GetApp().GetDBManager().GetDefaultDB()
	// SQLite 对没有 ORDER BY 的查询按存储顺序返回；打开这个开关后改为反向，缺排序时翻页顺序会暴露出来。
	if err := db.Exec("PRAGMA reverse_unordered_selects = ON").Error; err != nil {
		t.Fatalf("reverse unordered selects: %v", err)
	}
	for _, name := range []string{"1", "2", "3"} {
		member := &models.WireGuard{WireGuardEntity: &models.WireGuardEntity{
			Name: "wg" + name, DisplayName: "member-" + name, NetworkID: 10, UserId: 1, TenantId: 1,
			LocalAddress: "10.90.0." + name + "/32",
		}}
		if err := db.Create(member).Error; err != nil {
			t.Fatalf("seed %s: %v", name, err)
		}
	}
	names := func(page int) []string {
		t.Helper()
		list, err := NewQuery(ctx).ListWireGuardsWithFilters(userInfo, page, 2, nil, "")
		if err != nil {
			t.Fatalf("list page %d: %v", page, err)
		}
		out := make([]string, 0, len(list))
		for _, member := range list {
			out = append(out, member.DisplayName)
		}
		return out
	}
	if got := names(1); !slices.Equal(got, []string{"member-1", "member-2"}) {
		t.Fatalf("first page = %v", got)
	}
	if got := names(2); !slices.Equal(got, []string{"member-3"}) {
		t.Fatalf("second page = %v", got)
	}
}
