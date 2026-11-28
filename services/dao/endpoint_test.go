package dao

import (
	"testing"

	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/stretchr/testify/require"
)

func TestCreateEndpoint_StampsOwner(t *testing.T) {
	ctx, userInfo := newDaoTestCtx(t)
	if err := NewMutation(ctx).CreateAgent(userInfo, &models.Agent{AgentID: "mine", Secret: "s"}); err != nil {
		t.Fatal(err)
	}
	e := &models.EndpointEntity{Host: "h", Port: 51820, Type: "udp", AgentID: "mine"}
	if err := NewMutation(ctx).CreateEndpoint(userInfo, e); err != nil {
		t.Fatalf("create: %v", err)
	}
	if e.UserID != 1 || e.TenantID != 1 {
		t.Fatalf("create 未 stamp 归属, got user=%d tenant=%d", e.UserID, e.TenantID)
	}
}

// TestUpdateEndpoint_PreservesOwner 回归:UpdateEndpoint 用 Save() 全列覆盖,若调用方传入
// 不含 user_id/tenant_id 的 entity(零值),必须不能把已有属主清零。
func TestUpdateEndpoint_PreservesOwner(t *testing.T) {
	ctx, userInfo := newDaoTestCtx(t)
	if err := NewMutation(ctx).CreateAgent(userInfo, &models.Agent{AgentID: "mine", Secret: "s"}); err != nil {
		t.Fatal(err)
	}
	e := &models.EndpointEntity{Host: "h", Port: 51820, Type: "udp", AgentID: "mine"}
	if err := NewMutation(ctx).CreateEndpoint(userInfo, e); err != nil {
		t.Fatalf("create: %v", err)
	}

	// EndpointEntity 本身不带 ID(ID 挂在外层 Endpoint.gorm.Model 上),经 agentID 过滤查回刚建的行拿 ID。
	list, err := NewQuery(ctx).ListEndpointsWithFilters(userInfo, 1, 10, "mine", 0, "")
	if err != nil || len(list) != 1 {
		t.Fatalf("list after create: list=%v err=%v", list, err)
	}
	created := list[0]
	if created.UserID != 1 || created.TenantID != 1 {
		t.Fatalf("前置条件失败:创建后未 stamp 归属, got user=%d tenant=%d", created.UserID, created.TenantID)
	}

	// 不含 owner 字段的 update entity(只改 Host/Port),模拟调用方遗漏 user_id/tenant_id。
	update := &models.EndpointEntity{Host: "h2", Port: 51821, Type: "udp", AgentID: "mine"}
	if err := NewMutation(ctx).UpdateEndpoint(userInfo, created.ID, update); err != nil {
		t.Fatalf("update: %v", err)
	}

	got, err := NewQuery(ctx).GetEndpointByID(userInfo, created.ID)
	if err != nil {
		t.Fatalf("get after update: %v", err)
	}
	if got.UserID != 1 || got.TenantID != 1 {
		t.Fatalf("update 清零了属主, got user=%d tenant=%d", got.UserID, got.TenantID)
	}
	if got.Host != "h2" || got.Port != 51821 {
		t.Fatalf("update 未生效, got host=%s port=%d", got.Host, got.Port)
	}
}

// seed 一个属于 user2 的 endpoint,返回其 id
func seedForeignEndpoint(t *testing.T, ctx *app.Context) uint {
	db := ctx.GetApp().GetDBManager().GetDefaultDB()
	e := &models.Endpoint{EndpointEntity: &models.EndpointEntity{Host: "h", Port: 1, Type: "udp", AgentID: "x", UserID: 2, TenantID: 1}}
	if err := db.Create(e).Error; err != nil {
		t.Fatalf("seed: %v", err)
	}
	return e.ID
}

func TestGetEndpointByID_RejectsForeign(t *testing.T) {
	ctx, userInfo := newDaoTestCtx(t)
	id := seedForeignEndpoint(t, ctx)
	if _, err := NewQuery(ctx).GetEndpointByID(userInfo, id); err == nil {
		t.Fatal("越权:读到了别人的 endpoint")
	}
}

func TestDeleteEndpoint_RejectsForeign(t *testing.T) {
	ctx, userInfo := newDaoTestCtx(t)
	id := seedForeignEndpoint(t, ctx)
	_ = NewMutation(ctx).DeleteEndpoint(userInfo, id) // 越权删应无效
	var cnt int64
	ctx.GetApp().GetDBManager().GetDefaultDB().Model(&models.Endpoint{}).Where("id=?", id).Count(&cnt)
	if cnt != 1 {
		t.Fatal("越权:删掉了别人的 endpoint")
	}
}

func TestListEndpointsWithFilters_EmptyAgentID_OnlyOwn(t *testing.T) {
	ctx, userInfo := newDaoTestCtx(t)
	seedForeignEndpoint(t, ctx) // user2 的
	// user1 自己的
	ctx.GetApp().GetDBManager().GetDefaultDB().Create(&models.Endpoint{EndpointEntity: &models.EndpointEntity{Host: "m", Port: 2, Type: "udp", AgentID: "mine", UserID: 1, TenantID: 1}})
	list, err := NewQuery(ctx).ListEndpointsWithFilters(userInfo, 1, 100, "", 0, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].UserID != 1 {
		t.Fatalf("空 agentID 应只列自己的, got %d 条", len(list))
	}
}

func TestListAndCountEndpoints_OnlyReturnOwnedRows(t *testing.T) {
	ctx, userInfo := newDaoTestCtx(t)
	db := ctx.GetApp().GetDBManager().GetDefaultDB()
	require.NoError(t, db.Create(&models.Endpoint{EndpointEntity: &models.EndpointEntity{
		Host: "mine", Port: 51820, Type: "udp", AgentID: "mine", UserID: 1, TenantID: 1,
	}}).Error)
	require.NoError(t, db.Create(&models.Endpoint{EndpointEntity: &models.EndpointEntity{
		Host: "foreign-user", Port: 51821, Type: "udp", AgentID: "foreign-user", UserID: 2, TenantID: 1,
	}}).Error)
	require.NoError(t, db.Create(&models.Endpoint{EndpointEntity: &models.EndpointEntity{
		Host: "foreign-tenant", Port: 51822, Type: "udp", AgentID: "foreign-tenant", UserID: 1, TenantID: 2,
	}}).Error)

	list, err := NewQuery(ctx).ListEndpoints(userInfo, 1, 100)
	require.NoError(t, err)
	require.Len(t, list, 1)
	require.Equal(t, "mine", list[0].Host)

	count, err := NewQuery(ctx).CountEndpoints(userInfo)
	require.NoError(t, err)
	require.EqualValues(t, 1, count)
}

func TestDeleteEndpoint_DeletesOnlyOwnedRow(t *testing.T) {
	ctx, userInfo := newDaoTestCtx(t)
	db := ctx.GetApp().GetDBManager().GetDefaultDB()
	owned := &models.Endpoint{EndpointEntity: &models.EndpointEntity{
		Host: "mine", Port: 51820, Type: "udp", AgentID: "shared-client", UserID: 1, TenantID: 1,
	}}
	foreign := &models.Endpoint{EndpointEntity: &models.EndpointEntity{
		Host: "foreign", Port: 51821, Type: "udp", AgentID: "shared-client", UserID: 2, TenantID: 1,
	}}
	require.NoError(t, db.Create(owned).Error)
	require.NoError(t, db.Create(foreign).Error)

	require.NoError(t, NewMutation(ctx).DeleteEndpoint(userInfo, owned.ID))

	var ownedCount, foreignCount int64
	require.NoError(t, db.Unscoped().Model(&models.Endpoint{}).Where("id = ? AND deleted_at IS NULL", owned.ID).Count(&ownedCount).Error)
	require.NoError(t, db.Unscoped().Model(&models.Endpoint{}).Where("id = ? AND deleted_at IS NULL", foreign.ID).Count(&foreignCount).Error)
	require.Zero(t, ownedCount)
	require.EqualValues(t, 1, foreignCount)
}

func TestListEndpoints_RejectsInvalidPage(t *testing.T) {
	ctx, userInfo := newDaoTestCtx(t)

	_, err := NewQuery(ctx).ListEndpoints(userInfo, 0, 10)
	require.Error(t, err)

}

func TestEndpointKeywordDisplayName_CrossTenantOwnerScope(t *testing.T) {
	ctx, userInfo := newDaoTestCtx(t)
	db := ctx.GetApp().GetDBManager().GetDefaultDB()
	ownedWG := &models.WireGuard{WireGuardEntity: &models.WireGuardEntity{
		Name: "wg0", DisplayName: "owned-display", PrivateKey: "owned-key", LocalAddress: "10.8.0.1/32", NetworkID: 1, UserId: 1, TenantId: 1,
	}}
	foreignWG := &models.WireGuard{WireGuardEntity: &models.WireGuardEntity{
		Name: "wg0", DisplayName: "foreign-display", PrivateKey: "foreign-key", LocalAddress: "10.8.0.2/32", NetworkID: 1, UserId: 1, TenantId: 2,
	}}
	require.NoError(t, db.Create(ownedWG).Error)
	require.NoError(t, db.Create(foreignWG).Error)
	require.NoError(t, db.Create(&models.Endpoint{EndpointEntity: &models.EndpointEntity{
		Host: "owned", Port: 9001, Type: "udp", AgentID: "owned", WireGuardID: &ownedWG.ID, UserID: 1, TenantID: 1,
	}}).Error)
	require.NoError(t, db.Create(&models.Endpoint{EndpointEntity: &models.EndpointEntity{
		Host: "foreign", Port: 9002, Type: "udp", AgentID: "foreign", WireGuardID: &foreignWG.ID, UserID: 1, TenantID: 2,
	}}).Error)

	list, err := NewQuery(ctx).ListEndpointsWithFilters(userInfo, 1, 10, "", 0, ownedWG.DisplayName)
	require.NoError(t, err)
	require.Len(t, list, 1)
	require.Equal(t, ownedWG.DisplayName, list[0].ToPB().GetWireguardDisplayName())
	count, err := NewQuery(ctx).CountEndpointsWithFilters(userInfo, "", 0, ownedWG.DisplayName)
	require.NoError(t, err)
	require.EqualValues(t, len(list), count)
	all, err := NewQuery(ctx).ListEndpoints(userInfo, 1, 10)
	require.NoError(t, err)
	require.Len(t, all, 1)
	require.Equal(t, ownedWG.DisplayName, all[0].ToPB().GetWireguardDisplayName())

	list, err = NewQuery(ctx).ListEndpointsWithFilters(userInfo, 1, 10, "", 0, foreignWG.DisplayName)
	require.NoError(t, err)
	require.Empty(t, list)
	count, err = NewQuery(ctx).CountEndpointsWithFilters(userInfo, "", 0, foreignWG.DisplayName)
	require.NoError(t, err)
	require.Zero(t, count)
}
