package dao

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

// newNetworkTestDeps 构造背靠内存 sqlite 的 networkQuery/networkMutation，供 dao 层测试使用。
func newNetworkTestDeps(t *testing.T) (*networkQuery, *networkMutation) {
	t.Helper()

	memDB, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite memory db failed: %v", err)
	}
	if err := memDB.AutoMigrate(&models.Network{}); err != nil {
		t.Fatalf("automigrate Network failed: %v", err)
	}

	dbManager := models.NewDBManager(defs.DBTypeSQLite3)
	dbManager.SetDB(defs.DBTypeSQLite3, defs.DBRoleDefault, memDB)

	appInstance := app.NewApp()
	appInstance.SetDBManager(dbManager)

	ctx := app.NewContext(context.Background(), appInstance)
	return &networkQuery{&queryImpl{ctx: ctx}}, &networkMutation{&mutationImpl{ctx: ctx}}
}

func TestNetwork_RoutingPolicyOverrideRoundTrip(t *testing.T) {
	q, m := newNetworkTestDeps(t)
	userInfo := &models.UserEntity{UserID: 1, TenantID: 1}

	override := models.ParseRoutingPolicyOverride(`{"pinned_edge_discount":0.9,"route_switch_cooldown_sec":60}`)
	if err := m.CreateNetwork(userInfo, &models.NetworkEntity{
		Name:                  "net-a",
		CIDR:                  "10.10.0.0/24",
		RoutingPolicyOverride: override,
	}); err != nil {
		t.Fatalf("create network failed: %v", err)
	}

	got, err := q.GetNetworkByID(userInfo, 1)
	if err != nil {
		t.Fatalf("get network failed: %v", err)
	}
	params := got.RoutingPolicyOverride.Data()
	if params.PinnedEdgeDiscount != 0.9 || params.RouteSwitchCooldownSec != 60 {
		t.Fatalf("override not persisted, got %+v", params)
	}
}

func TestNetwork_UpdatePersistsOverrideFromRequest(t *testing.T) {
	// 语义说明：UpdateNetwork 是全量覆盖（dao 层 .Save 整行），请求携带完整表单状态；
	// override 随请求一同下发即被保留——修复点在于 biz 层真正把请求里的 override 写进 entity。
	q, m := newNetworkTestDeps(t)
	userInfo := &models.UserEntity{UserID: 1, TenantID: 1}

	if err := m.CreateNetwork(userInfo, &models.NetworkEntity{
		Name:                  "net-a",
		CIDR:                  "10.10.0.0/24",
		RoutingPolicyOverride: models.ParseRoutingPolicyOverride(`{"latency_bucket_ms":10}`),
	}); err != nil {
		t.Fatalf("create network failed: %v", err)
	}

	// 模拟「只改名」的编辑：表单仍带着原有 override 一起提交
	if err := m.UpdateNetwork(userInfo, 1, &models.NetworkEntity{
		Name:                  "net-b",
		CIDR:                  "10.10.0.0/24",
		RoutingPolicyOverride: models.ParseRoutingPolicyOverride(`{"latency_bucket_ms":10}`),
	}); err != nil {
		t.Fatalf("update network failed: %v", err)
	}

	got, err := q.GetNetworkByID(userInfo, 1)
	if err != nil {
		t.Fatalf("get network failed: %v", err)
	}
	if got.Name != "net-b" {
		t.Fatalf("name not updated, got %q", got.Name)
	}
	if got.RoutingPolicyOverride.Data().LatencyBucketMs != 10 {
		t.Fatalf("override lost on update, got %+v", got.RoutingPolicyOverride.Data())
	}
}

func TestNetwork_UpdateWithEmptyOverrideResets(t *testing.T) {
	// 边界：请求不带 override（空串解析为零值）时全量覆盖会清空已存的 override —— 这是预期语义。
	q, m := newNetworkTestDeps(t)
	userInfo := &models.UserEntity{UserID: 1, TenantID: 1}

	if err := m.CreateNetwork(userInfo, &models.NetworkEntity{
		Name:                  "net-a",
		CIDR:                  "10.10.0.0/24",
		RoutingPolicyOverride: models.ParseRoutingPolicyOverride(`{"latency_bucket_ms":10}`),
	}); err != nil {
		t.Fatalf("create network failed: %v", err)
	}

	if err := m.UpdateNetwork(userInfo, 1, &models.NetworkEntity{
		Name:                  "net-a",
		CIDR:                  "10.10.0.0/24",
		RoutingPolicyOverride: models.ParseRoutingPolicyOverride(""),
	}); err != nil {
		t.Fatalf("update network failed: %v", err)
	}

	got, err := q.GetNetworkByID(userInfo, 1)
	if err != nil {
		t.Fatalf("get network failed: %v", err)
	}
	if got.RoutingPolicyOverride.Data() != (models.RoutingPolicyParams{}) {
		t.Fatalf("override must reset to zero when request carries none, got %+v", got.RoutingPolicyOverride.Data())
	}
}

func TestNetworkListSortsByNameWithAndWithoutKeyword(t *testing.T) {
	q, m := newNetworkTestDeps(t)
	userInfo := &models.UserEntity{UserID: 1, TenantID: 1}
	for i, name := range []string{"beta", "Alpha", "gamma"} {
		if err := m.CreateNetwork(userInfo, &models.NetworkEntity{Name: name, CIDR: fmt.Sprintf("10.%d.0.0/24", i)}); err != nil {
			t.Fatalf("create network %s: %v", name, err)
		}
	}
	names := func(list []*models.Network, err error) []string {
		t.Helper()
		if err != nil {
			t.Fatalf("list networks: %v", err)
		}
		out := make([]string, 0, len(list))
		for _, network := range list {
			out = append(out, network.Name)
		}
		return out
	}
	desc := &pb.ListSort{Field: "name", Desc: true}
	if got := names(q.ListNetworks(userInfo, 1, 20, nil)); !slices.Equal(got, []string{"Alpha", "beta", "gamma"}) {
		t.Fatalf("default order = %v", got)
	}
	if got := names(q.ListNetworks(userInfo, 1, 20, desc)); !slices.Equal(got, []string{"gamma", "beta", "Alpha"}) {
		t.Fatalf("descending order = %v", got)
	}
	if got := names(q.ListNetworksWithKeyword(userInfo, 1, 20, "a", desc)); !slices.Equal(got, []string{"gamma", "beta", "Alpha"}) {
		t.Fatalf("keyword descending order = %v", got)
	}
}
