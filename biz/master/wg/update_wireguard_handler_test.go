package wg

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	wgsvc "github.com/VaalaCat/frp-panel/services/wg"
	"github.com/glebarez/sqlite"
	"github.com/samber/lo"
	"github.com/stretchr/testify/require"
	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"
	"gorm.io/gorm"
)

// TestUpdateManagedMember_PreservesExternalOnlyFields 验证 managed 成员编辑时，
// external 语义字段（MemberKind/PublicKey/AccessPointWGID/ConfGeneratedAt）不被清空。
// 前端表单不提交这些字段，整条 Save 覆盖下必须从已有行回填，否则这些字段被静默改写为空。
func TestUpdateManagedMember_PreservesExternalOnlyFields(t *testing.T) {
	ctx, userInfo := newLinkQueryTestCtx(t)
	network := createTestNetworkForAddress(t, ctx, userInfo, "mgt1", "10.0.30.0/24")

	// 创建一个 managed wireguard
	priv, err := wgtypes.GeneratePrivateKey()
	if err != nil {
		t.Fatalf("generate private key: %v", err)
	}
	now := time.Now()
	if err := dao.NewMutation(ctx).CreateAgent(userInfo, &models.Agent{
		AgentID: "c-managed", Secret: "test-secret",
	}); err != nil {
		t.Fatalf("create backing client failed: %v", err)
	}
	managed := &models.WireGuard{WireGuardEntity: &models.WireGuardEntity{
		Name:            "managed-device",
		DisplayName:     "managed-device",
		AgentID:         lo.ToPtr("c-managed"),
		MemberKind:      defs.WGMemberManaged,
		PrivateKey:      priv.String(),
		LocalAddress:    "10.0.30.1/32",
		NetworkID:       network.ID,
		ConfGeneratedAt: &now,
	}}
	if err := dao.NewMutation(ctx).CreateWireGuard(userInfo, managed); err != nil {
		t.Fatalf("create managed wireguard failed: %v", err)
	}

	// 更新：只提交基础字段（模拟前端表单不提交 external 语义字段的情况）
	updateResp, err := UpdateWireGuard(ctx, &pb.UpdateWireGuardRequest{WireguardConfig: &pb.WireGuardConfig{
		Id:            uint32(managed.ID),
		InterfaceName: managed.Name,
		PrivateKey:    managed.PrivateKey,
		LocalAddress:  managed.LocalAddress,
		NetworkId:     uint32(network.ID),
		AgentId:       managed.AgentIDOrEmpty(),
		DisplayName:   "managed-device-renamed",
		// 注意：不提交 MemberKind/PublicKey/AccessPointWGID/ConfGeneratedAt
	}})
	if err != nil {
		t.Fatalf("update managed wireguard failed: %v", err)
	}

	// 检查更新成功
	if updateResp.GetStatus().GetCode() != pb.RespCode_RESP_CODE_SUCCESS {
		t.Fatalf("expected success status, got %+v", updateResp.GetStatus())
	}

	// 从 DB 中重新加载，验证 external 语义字段未被清空
	q := dao.NewQuery(ctx)
	reloaded, err := q.GetWireGuardByID(userInfo, managed.ID)
	if err != nil {
		t.Fatalf("reload from db failed: %v", err)
	}
	if reloaded.MemberKind != defs.WGMemberManaged {
		t.Fatalf("expected reloaded MemberKind to be %q (not cleared to empty), got %q", defs.WGMemberManaged, reloaded.MemberKind)
	}
	if reloaded.ConfGeneratedAt == nil {
		t.Fatal("expected ConfGeneratedAt to be preserved (not cleared), got nil")
	}
	if reloaded.DisplayName != "managed-device-renamed" {
		t.Fatalf("expected display name updated, got %q", reloaded.DisplayName)
	}
}

func TestUpdateWireGuard_DuplicateDisplayNameKeepsOriginal(t *testing.T) {
	ctx, userInfo := newLinkQueryTestCtx(t)
	network := createTestNetworkForAddress(t, ctx, userInfo, "display-update-conflict", "10.0.47.0/24")
	first := createTestWireGuardForLink(t, ctx, userInfo, "", network.ID, "display-update-first")
	second := createTestWireGuardForLink(t, ctx, userInfo, "", network.ID, "display-update-second")

	_, err := UpdateWireGuard(ctx, &pb.UpdateWireGuardRequest{WireguardConfig: &pb.WireGuardConfig{
		Id: uint32(second.ID), InterfaceName: second.Name, DisplayName: "  " + first.DisplayName + "  ",
		PrivateKey: second.PrivateKey, LocalAddress: second.LocalAddress, NetworkId: uint32(network.ID), AgentId: second.AgentIDOrEmpty(),
	}})
	if err == nil || !strings.Contains(err.Error(), "already contains member") {
		t.Fatalf("expected readable display name conflict, got %v", err)
	}
	reloaded, loadErr := dao.NewQuery(ctx).GetWireGuardByID(userInfo, second.ID)
	if loadErr != nil {
		t.Fatalf("reload second: %v", loadErr)
	}
	if reloaded.DisplayName != second.DisplayName {
		t.Fatalf("expected original display name %q, got %q", second.DisplayName, reloaded.DisplayName)
	}
}

func TestUpdateWireGuard_DisplayNameResponseMatchesPersistence(t *testing.T) {
	tests := []struct {
		name, requested, want string
	}{
		{name: "ordinary", requested: "office-edge", want: "office-edge"},
		{name: "trimmed", requested: "  office-edge  ", want: "office-edge"},
		{name: "whitespace fallback", requested: " \t\n ", want: "c-update-response-whitespace fallback"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, userInfo := newLinkQueryTestCtx(t)
			network := createTestNetworkForAddress(t, ctx, userInfo, "update-response-"+tt.name, "10.0.61.0/24")
			member := createTestWireGuardForLink(t, ctx, userInfo, "", network.ID, "update-response-"+tt.name)
			endpoint := createTestEndpointForLink(t, ctx, userInfo, member.ID, defs.TransportUDP)

			resp, err := UpdateWireGuard(ctx, &pb.UpdateWireGuardRequest{WireguardConfig: &pb.WireGuardConfig{
				Id: uint32(member.ID), InterfaceName: member.Name, DisplayName: tt.requested,
				PrivateKey: member.PrivateKey, LocalAddress: member.LocalAddress, NetworkId: uint32(network.ID), AgentId: member.AgentIDOrEmpty(),
				AdvertisedEndpoints: []*pb.Endpoint{endpoint.ToPB()},
			}})
			if err != nil {
				t.Fatalf("update: %v", err)
			}
			reloaded, err := dao.NewQuery(ctx).GetWireGuardByID(userInfo, member.ID)
			if err != nil {
				t.Fatalf("reload: %v", err)
			}
			returned := resp.GetWireguardConfig()
			if returned.GetDisplayName() != tt.want || returned.GetDisplayName() != reloaded.DisplayName {
				t.Fatalf("response display=%q DB display=%q, want %q", returned.GetDisplayName(), reloaded.DisplayName, tt.want)
			}
			if len(returned.GetAdvertisedEndpoints()) != 1 || returned.GetAdvertisedEndpoints()[0].GetId() != uint32(endpoint.ID) {
				t.Fatalf("response lost persisted endpoints: %+v", returned.GetAdvertisedEndpoints())
			}
		})
	}
}

// TestUpdateWireGuard_PreservesCreatedAt 锁定 D-ct:UpdateWireGuard 是整行覆盖式更新,
// 曾经会把 wg.Model = gorm.Model{ID: id} 带来的零值 CreatedAt 写回数据库,抹掉真实创建时间。
func TestUpdateWireGuard_PreservesCreatedAt(t *testing.T) {
	ctx, userInfo := newLinkQueryTestCtx(t)
	network := createTestNetworkForAddress(t, ctx, userInfo, "ctat1", "10.0.45.0/24")
	member := createTestWireGuardForLink(t, ctx, userInfo, "", network.ID, "ctat1-m")

	before, err := dao.NewQuery(ctx).GetWireGuardByID(userInfo, member.ID)
	if err != nil {
		t.Fatalf("load before update: %v", err)
	}
	if before.CreatedAt.IsZero() {
		t.Fatal("test precondition failed: freshly created row has zero CreatedAt")
	}

	_, err = UpdateWireGuard(ctx, &pb.UpdateWireGuardRequest{WireguardConfig: &pb.WireGuardConfig{
		Id:            uint32(member.ID),
		InterfaceName: "ctat1-m-renamed",
		PrivateKey:    member.PrivateKey,
		LocalAddress:  member.LocalAddress,
		NetworkId:     uint32(network.ID),
		AgentId:       member.AgentIDOrEmpty(),
	}})
	if err != nil {
		t.Fatalf("update failed: %v", err)
	}

	after, err := dao.NewQuery(ctx).GetWireGuardByID(userInfo, member.ID)
	if err != nil {
		t.Fatalf("load after update: %v", err)
	}
	if !after.CreatedAt.Equal(before.CreatedAt) {
		t.Fatalf("expected created_at to be preserved across update, before=%v after=%v", before.CreatedAt, after.CreatedAt)
	}
	if after.Name != "ctat1-m-renamed" {
		t.Fatalf("expected name to actually update, got %q", after.Name)
	}
}

// TestEndpointWireGuardIDNullability 锁定 D-nul 对 Endpoint 的约定:未绑定端点持久化 NULL,
// 绑定后持久化真实 wireguard id(不是哨兵 0)。
func TestEndpointWireGuardIDNullability(t *testing.T) {
	ctx, userInfo := newLinkQueryTestCtx(t)
	network := createTestNetworkForAddress(t, ctx, userInfo, "epnull", "10.0.41.0/24")
	member := createTestWireGuardForLink(t, ctx, userInfo, "", network.ID, "epnull-m")
	// createTestWireGuardForLink 现在会顺带建好对应的 clients 行(FK 就绪),下面按
	// member.AgentIDOrEmpty() 过滤/写入不会再因 "record not found" 出错,不需要在这里重复建。

	// 未绑定:CreateEndpoint 不传 WireGuardID
	if err := dao.NewMutation(ctx).CreateEndpoint(userInfo, &models.EndpointEntity{
		Host: "epnull-unbound", Port: 51821, Type: defs.TransportUDP, AgentID: member.AgentIDOrEmpty(),
	}); err != nil {
		t.Fatalf("create unbound endpoint: %v", err)
	}
	unbound, err := dao.NewQuery(ctx).ListEndpointsWithFilters(userInfo, 1, 10, member.AgentIDOrEmpty(), 0, "epnull-unbound")
	if err != nil || len(unbound) != 1 {
		t.Fatalf("list unbound endpoint failed: err=%v list=%v", err, unbound)
	}
	if unbound[0].WireGuardID != nil {
		t.Fatalf("expected unbound endpoint's wire_guard_id column to be NULL, got %v", *unbound[0].WireGuardID)
	}

	// 绑定:通过 wireguard_id 过滤器传入真实 uint,验证写入的是该值而不是哨兵 0
	if err := dao.NewMutation(ctx).CreateEndpoint(userInfo, &models.EndpointEntity{
		Host: "epnull-bound", Port: 51822, Type: defs.TransportUDP, AgentID: member.AgentIDOrEmpty(), WireGuardID: &member.ID,
	}); err != nil {
		t.Fatalf("create bound endpoint: %v", err)
	}
	bound, err := dao.NewQuery(ctx).ListEndpointsWithFilters(userInfo, 1, 10, "", member.ID, "epnull-bound")
	if err != nil || len(bound) != 1 {
		t.Fatalf("list bound endpoint failed: err=%v list=%v", err, bound)
	}
	if bound[0].WireGuardID == nil || *bound[0].WireGuardID != member.ID {
		t.Fatalf("expected bound endpoint's wire_guard_id to be %d, got %+v", member.ID, bound[0].WireGuardID)
	}
}

func TestUpdateWireGuard_RejectsEndpointFromAnotherAgentBeforeWrite(t *testing.T) {
	ctx, userInfo := newPragmaOnTestCtx(t)
	network := createTestNetworkForAddress(t, ctx, userInfo, "binding", "10.242.0.0/24")
	member := createTestWireGuardForLink(t, ctx, userInfo, "", network.ID, "binding-a")
	db := ctx.GetApp().GetDBManager().GetDefaultDB()
	other := createTestWireGuardForLink(t, ctx, userInfo, "", network.ID, "binding-b")
	ep := &models.Endpoint{EndpointEntity: &models.EndpointEntity{AgentID: other.AgentIDOrEmpty(), Host: "127.0.0.1", Port: 51820, Type: defs.TransportUDP, UserID: 1, TenantID: 1}}
	require.NoError(t, db.Create(ep).Error)
	cfg := member.ToPB()
	cfg.DisplayName = "must-not-be-saved"
	cfg.AdvertisedEndpoints = []*pb.Endpoint{ep.ToPB()}
	_, err := UpdateWireGuard(ctx, &pb.UpdateWireGuardRequest{WireguardConfig: cfg})
	require.ErrorContains(t, err, "endpoint agent mismatch")
	got, err := dao.NewQuery(ctx).GetWireGuardByID(userInfo, member.ID)
	require.NoError(t, err)
	require.Equal(t, member.DisplayName, got.DisplayName)
	require.Equal(t, member.AgentIDOrEmpty(), got.AgentIDOrEmpty())
}

// newPragmaOnTestCtx 与 link_query_test.go 的 newLinkQueryTestCtx 同构,唯一区别是 DSN 开了
// _pragma=foreign_keys(1)——这是 Phase 4 的专用验证 harness,不影响 Phase 1-3 那个故意不开
// pragma 的共享 harness。
func newPragmaOnTestCtx(t *testing.T) (*app.Context, models.UserInfo) {
	t.Helper()
	memDB, err := gorm.Open(sqlite.Open(":memory:?_pragma=foreign_keys(1)"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite memory db failed: %v", err)
	}
	// 同 link_query_test.go 的 newLinkQueryTestCtx:":memory:" 连接私有,不锁到单连接的话,
	// CreateWireGuard 末尾不等待的 emitCreateWireGuardEvent goroutine 可能抢到第二条从未跑过
	// AutoMigrate 的空白连接,报 "no such table" 且随机复现(brief 示例代码遗漏了这一行,已
	// 本地实测复现并修正)。
	if sqlDB, err := memDB.DB(); err != nil {
		t.Fatalf("get underlying sql.DB failed: %v", err)
	} else {
		sqlDB.SetMaxOpenConns(1)
	}
	if err := memDB.AutoMigrate(&models.Agent{}, &models.Network{}, &models.WireGuard{}, &models.Endpoint{}, &models.WireGuardLink{}); err != nil {
		t.Fatalf("automigrate failed: %v", err)
	}

	dbManager := models.NewDBManager(defs.DBTypeSQLite3)
	dbManager.SetDB(defs.DBTypeSQLite3, defs.DBRoleDefault, memDB)

	appInstance := app.NewApp()
	appInstance.SetDBManager(dbManager)
	appInstance.SetNetworkTopologyCache(wgsvc.NewNetworkTopologyCache())
	// 同 newLinkQueryTestCtx:managed 成员的 CreateWireGuard 末尾起一个不等待的 goroutine 调
	// wgsvc.PlanAllowedIPsWithState(ctx.GetApp().GetRouteStateCache(), ...);不注入会是 nil
	// interface,cache.WithLock 在该 goroutine 里 panic 并拖垮整个测试进程(brief 示例代码
	// 遗漏了这一行,已本地实测复现并修正)。
	appInstance.SetRouteStateCache(wgsvc.NewRouteStateCache())

	userInfo := &models.UserEntity{UserID: 1, TenantID: 1}
	baseCtx := context.WithValue(context.Background(), defs.UserInfoKey, userInfo)

	DefaultNotifier.SetSendFn(func(uint) {})

	return app.NewContext(baseCtx, appInstance), userInfo
}

// TestForeignKeyEnforcement_EndToEnd 是 Phase 4 的收口验证:开 pragma 后走一遍完整业务流程——
// create network -> managed member -> endpoint bind -> external member(接入点是前面那个
// managed 成员,agent_id 必须是 NULL)-> 第二个 managed 成员 + link -> delete client(级联删
// 它的 managed 成员)-> delete network(teardown + 级联清空剩余成员,含仍被 external 引用的
// 接入点自身)。全程不应出现任何 "FOREIGN KEY constraint failed" / "foreign key mismatch"。
func TestForeignKeyEnforcement_EndToEnd(t *testing.T) {
	ctx, userInfo := newPragmaOnTestCtx(t)

	if err := dao.NewMutation(ctx).CreateNetwork(userInfo, &models.NetworkEntity{
		Name: "e2e-net", CIDR: "10.0.90.0/24",
	}); err != nil {
		t.Fatalf("create network: %v", err)
	}
	nets, err := dao.NewQuery(ctx).ListNetworks(userInfo, 1, 10, nil)
	if err != nil || len(nets) == 0 {
		t.Fatalf("list network: err=%v nets=%v", err, nets)
	}
	network := nets[0]

	// wireguards.agent_id -> clients.agent_id 是真外键(models/wireguard.go:21 `references:AgentID`);
	// managed 成员必须先有一条真实 client 行撑住引用完整性,否则开 pragma 后 INSERT 直接
	// "FOREIGN KEY constraint failed"(brief 里的示例代码遗漏了这一步,已本地实测复现并修正,
	// 同 link_query_test.go 的 createTestWireGuardForLink 处理方式)。
	if err := dao.NewMutation(ctx).CreateAgent(userInfo, &models.Agent{
		AgentID: "e2e-client", Secret: "e2e-secret",
	}); err != nil {
		t.Fatalf("create backing client for managed member: %v", err)
	}

	priv, err := wgtypes.GeneratePrivateKey()
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	if _, err := CreateWireGuard(ctx, &pb.CreateWireGuardRequest{WireguardConfig: &pb.WireGuardConfig{
		InterfaceName: "e2e-managed", AgentId: "e2e-client", NetworkId: uint32(network.ID),
		LocalAddress: "10.0.90.1/32", PrivateKey: priv.String(),
	}}); err != nil {
		t.Fatalf("create managed member: %v", err)
	}
	// 通过 DB 权威回查同时验证持久化结果及后续关联操作所用的真实主键。
	managedRow, err := dao.NewQuery(ctx).AdminGetWireGuardByAgentIDAndInterfaceName("e2e-client", "e2e-managed")
	if err != nil {
		t.Fatalf("reload managed member: %v", err)
	}
	managedID := managedRow.ID

	if _, err := UpdateWireGuard(ctx, &pb.UpdateWireGuardRequest{WireguardConfig: &pb.WireGuardConfig{
		Id: uint32(managedID), InterfaceName: "e2e-managed", AgentId: "e2e-client",
		PrivateKey: priv.String(), LocalAddress: "10.0.90.1/32", NetworkId: uint32(network.ID),
		AdvertisedEndpoints: []*pb.Endpoint{{Host: "e2e-host", Port: 51820, Type: defs.TransportUDP}},
	}}); err != nil {
		t.Fatalf("bind endpoint: %v", err)
	}

	extResp, err := CreateWireGuard(ctx, &pb.CreateWireGuardRequest{WireguardConfig: &pb.WireGuardConfig{
		DisplayName: "e2e-ext", NetworkId: uint32(network.ID), AccessPointWgId: uint32(managedID),
		MemberKind: defs.WGMemberExternal,
	}})
	if err != nil {
		t.Fatalf("create external member: %v", err)
	}
	extID := uint(extResp.GetWireguardConfig().GetId())
	reloadedExt, err := dao.NewQuery(ctx).GetWireGuardByID(userInfo, extID)
	if err != nil || reloadedExt.AgentID != nil {
		t.Fatalf("expected external member's agent_id to be NULL, got err=%v value=%+v", err, reloadedExt.AgentID)
	}

	if err := dao.NewMutation(ctx).CreateAgent(userInfo, &models.Agent{
		AgentID: "e2e-client2", Secret: "e2e-secret2",
	}); err != nil {
		t.Fatalf("create backing client for second managed member: %v", err)
	}

	priv2, err := wgtypes.GeneratePrivateKey()
	if err != nil {
		t.Fatalf("generate key 2: %v", err)
	}
	// e2e-ext(external 成员,未显式指定 LocalAddress)已经把网段里第二个可用地址
	// (10.0.90.2)自动分走(next_address.go 的分配器按序找第一个空位),这里显式要 .3 避免
	// "address already in use" 撞车(brief 示例代码里的 .2 是笔误,已本地实测复现并修正)。
	if _, err := CreateWireGuard(ctx, &pb.CreateWireGuardRequest{WireguardConfig: &pb.WireGuardConfig{
		InterfaceName: "e2e-managed2", AgentId: "e2e-client2", NetworkId: uint32(network.ID),
		LocalAddress: "10.0.90.3/32", PrivateKey: priv2.String(),
	}}); err != nil {
		t.Fatalf("create second managed member: %v", err)
	}
	managed2Row, err := dao.NewQuery(ctx).AdminGetWireGuardByAgentIDAndInterfaceName("e2e-client2", "e2e-managed2")
	if err != nil {
		t.Fatalf("reload second managed member: %v", err)
	}
	managed2ID := managed2Row.ID

	if _, err := CreateWireGuardLink(ctx, &pb.CreateWireGuardLinkRequest{WireguardLink: &pb.WireGuardLink{
		FromWireguardId: uint32(managedID), ToWireguardId: uint32(managed2ID), Active: true,
	}}); err != nil {
		t.Fatalf("create link: %v", err)
	}

	// 直接删除第二个成员，由外键清理相关链路。
	if _, err := DeleteWireGuard(ctx, &pb.DeleteWireGuardRequest{Id: lo.ToPtr(uint32(managed2ID))}); err != nil {
		t.Fatalf("delete member: %v", err)
	}
	if _, err := dao.NewQuery(ctx).GetWireGuardByID(userInfo, managed2ID); err == nil {
		t.Fatal("deleted member still exists")
	}

	// delete network(D-net teardown + 级联):必须能同时清掉仍互相引用的 managed1(AP)与
	// external(AccessPointWGID 指向 managed1)——自引用 FK 在同一次级联里正确处理
	// (已单独用最小复现脚本验证过这个场景不会互相卡死)。
	if _, err := DeleteNetwork(ctx, &pb.DeleteNetworkRequest{Id: lo.ToPtr(uint32(network.ID))}); err != nil {
		t.Fatalf("delete network: %v", err)
	}
	if _, err := dao.NewQuery(ctx).GetWireGuardByID(userInfo, managedID); err == nil {
		t.Fatal("expected managed member's wireguard row to be cascade-deleted with its network")
	}
	if _, err := dao.NewQuery(ctx).GetWireGuardByID(userInfo, extID); err == nil {
		t.Fatal("expected external member's wireguard row to be cascade-deleted with its network")
	}
}

// TestUpdateWireGuard_PreservesBoundEndpointAcrossUpdate 锁定 FINDING Critical-2:
// dao.UpdateWireGuard 以前会在 wg.AdvertisedEndpoints != nil(FromPB 恒 make 出非 nil 切片,等于
// 恒成立)时先 Association("AdvertisedEndpoints").Unscoped().Clear() 硬删该成员名下全部
// endpoint,指望 gorm 的自动关联 upsert 把它们"复活"——但 Task 15 加的 Omit("AdvertisedEndpoints")
// 关掉了那次自动 upsert,Clear 就成了纯粹的单向硬删。wireguard_update.go 的三步端点回填在
// UpdateWireGuard(dao)跑完之后才读 currentList/GetEndpointByID,前端把已有端点的 ID 原样回传时
// 会因为端点已被硬删而报 "record not found"。
func TestUpdateWireGuard_PreservesBoundEndpointAcrossUpdate(t *testing.T) {
	ctx, userInfo := newPragmaOnTestCtx(t)
	network := createTestNetworkForAddress(t, ctx, userInfo, "fkupd1", "10.0.91.0/24")
	member := createTestWireGuardForLink(t, ctx, userInfo, "", network.ID, "fkupd1-m")

	// 第一次更新:提交一个新端点,走 wireguard_update.go 的"不存在则创建绑定"分支。
	if _, err := UpdateWireGuard(ctx, &pb.UpdateWireGuardRequest{WireguardConfig: &pb.WireGuardConfig{
		Id: uint32(member.ID), InterfaceName: member.Name, PrivateKey: member.PrivateKey,
		LocalAddress: member.LocalAddress, NetworkId: uint32(network.ID), AgentId: member.AgentIDOrEmpty(),
		AdvertisedEndpoints: []*pb.Endpoint{{Host: "fkupd1-h", Port: 51830, Type: defs.TransportUDP}},
	}}); err != nil {
		t.Fatalf("bind endpoint: %v", err)
	}

	eps, err := dao.NewQuery(ctx).ListEndpointsWithFilters(userInfo, 1, 10, "", member.ID, "")
	if err != nil || len(eps) != 1 {
		t.Fatalf("expected exactly one bound endpoint after first update: err=%v eps=%v", err, eps)
	}
	epID := eps[0].ID

	// 第二次更新:模拟前端把已有端点的 ID 原样回传("保持这个端点不变"的编辑场景)。
	if _, err := UpdateWireGuard(ctx, &pb.UpdateWireGuardRequest{WireguardConfig: &pb.WireGuardConfig{
		Id: uint32(member.ID), InterfaceName: "fkupd1-m-renamed", PrivateKey: member.PrivateKey,
		LocalAddress: member.LocalAddress, NetworkId: uint32(network.ID), AgentId: member.AgentIDOrEmpty(),
		AdvertisedEndpoints: []*pb.Endpoint{{
			Id: uint32(epID), Host: "fkupd1-h", Port: 51830, Type: defs.TransportUDP, AgentId: member.AgentIDOrEmpty(),
		}},
	}}); err != nil {
		t.Fatalf("expected second update (re-submitting an already-bound endpoint id) to succeed, got: %v", err)
	}

	reloaded, err := dao.NewQuery(ctx).GetEndpointByID(userInfo, epID)
	if err != nil {
		t.Fatalf("expected endpoint %d to survive the update, got: %v", epID, err)
	}
	if reloaded.WireGuardID == nil || *reloaded.WireGuardID != member.ID {
		t.Fatalf("expected endpoint to remain bound to member %d, got %+v", member.ID, reloaded.WireGuardID)
	}
}

// TestRotateWireGuardKey_PreservesAdvertisedEndpoints 锁定 FINDING Critical-3:
// rotate_key.go 把 GetWireGuardByID 预加载出来的 dev(AdvertisedEndpoints 恒非 nil)原样传给
// UpdateWireGuard,自己完全不做端点回填——旧版 dao.UpdateWireGuard 的 Clear() 会把这些端点静默
// 永久清空,轮换一次密钥就丢光该成员所有 advertised endpoint。
func TestRotateWireGuardKey_PreservesAdvertisedEndpoints(t *testing.T) {
	ctx, userInfo := newPragmaOnTestCtx(t)
	network := createTestNetworkForAddress(t, ctx, userInfo, "fkrot1", "10.0.92.0/24")
	member := createTestWireGuardForLink(t, ctx, userInfo, "", network.ID, "fkrot1-m")

	if _, err := UpdateWireGuard(ctx, &pb.UpdateWireGuardRequest{WireguardConfig: &pb.WireGuardConfig{
		Id: uint32(member.ID), InterfaceName: member.Name, PrivateKey: member.PrivateKey,
		LocalAddress: member.LocalAddress, NetworkId: uint32(network.ID), AgentId: member.AgentIDOrEmpty(),
		AdvertisedEndpoints: []*pb.Endpoint{{Host: "fkrot1-h", Port: 51831, Type: defs.TransportUDP}},
	}}); err != nil {
		t.Fatalf("bind endpoint: %v", err)
	}

	before, err := dao.NewQuery(ctx).CountEndpointsWithFilters(userInfo, "", member.ID, "")
	if err != nil || before != 1 {
		t.Fatalf("expected exactly one bound endpoint before rotation: err=%v count=%d", err, before)
	}

	if _, err := RotateWireGuardKey(ctx, &pb.RotateWireGuardKeyRequest{WireguardId: lo32(uint32(member.ID))}); err != nil {
		t.Fatalf("rotate key: %v", err)
	}

	after, err := dao.NewQuery(ctx).CountEndpointsWithFilters(userInfo, "", member.ID, "")
	if err != nil {
		t.Fatalf("count endpoints after rotation: %v", err)
	}
	if after != before {
		t.Fatalf("expected endpoint count unchanged by key rotation, before=%d after=%d", before, after)
	}
}
