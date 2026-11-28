package wg

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	wgsvc "github.com/VaalaCat/frp-panel/services/wg"
	"github.com/glebarez/sqlite"
	"github.com/samber/lo"
	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"
	"gorm.io/gorm"
)

// newLinkQueryTestCtx 构造背靠内存 sqlite 的 *app.Context 并注入 userInfo，
// 供 CreateWireGuardLink/UpdateWireGuardLink 的端到端测试使用。
func newLinkQueryTestCtx(t *testing.T) (*app.Context, models.UserInfo) {
	t.Helper()

	memDB, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite memory db failed: %v", err)
	}
	// ":memory:" 是连接私有的:database/sql 的连接池默认允许并发开多条物理连接,一旦并发场景
	// 下(比如 CreateWireGuard 末尾那个不等待的 emitCreateWireGuardEvent goroutine 和主 goroutine
	// 的下一次调用抢连接)拿到第二条连接,拿到的是全新的空白 db(没跑过 AutoMigrate),报
	// "no such table" 且随机复现。锁到单连接,保证所有 goroutine 都看到同一份已迁移的库。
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
	// external 设备的接入点资格校验依赖 topology cache(GetRelayCapable);未上报节点默认
	// true(topology_cache.go),这里只需注入一个非 nil 实例避免 nil interface 调用 panic。
	appInstance.SetNetworkTopologyCache(wgsvc.NewNetworkTopologyCache())
	// managed 成员的 CreateWireGuard 在末尾起一个不等待的 goroutine 调
	// wgsvc.PlanAllowedIPsWithState(ctx.GetApp().GetRouteStateCache(), ...);不注入这里就是
	// nil interface,cache.WithLock 会在该 goroutine 里 panic 并拖垮整个测试进程(Go 不会自动
	// recover 独立 goroutine 的 panic)。之前的用例都走 external 分支(newExternalCreateReq),
	// 不经过这条 managed 路径,所以这个洞一直没暴露。
	appInstance.SetRouteStateCache(wgsvc.NewRouteStateCache())

	userInfo := &models.UserEntity{UserID: 1, TenantID: 1}
	baseCtx := context.WithValue(context.Background(), defs.UserInfoKey, userInfo)

	// CreateWireGuardLink/UpdateWireGuardLink 成功路径末尾会调 DefaultNotifier.Notify，这是个
	// 500ms 防抖的全局单例，真正发送发生在 debounce 定时器到期后的独立 goroutine 里、脱离本次测试
	// 的 app 实例（没有真实 RPC client 注册），会异步 panic。这里把 sendFn 换成 no-op
	// （config_push_test.go 同款注入点）。不在测试结束时恢复原值：定时器 500ms 后才触发，早于恢复
	// 时点会与后续测试/进程退出竞态；DefaultNotifier 是进程内单例，本测试二进制里没有其他用例依赖
	// 它的真实发送行为，永久替换为 no-op 更安全。走 SetSendFn 而非裸字段赋值，避免跟飞行中的
	// debounce 定时器回调对 sendFn 的读构成数据竞争。
	DefaultNotifier.SetSendFn(func(uint) {})

	return app.NewContext(baseCtx, appInstance), userInfo
}

// createTestWireGuardForLink 创建一个持久化的 WireGuard 节点，供 link 相关测试引用其 ID。
func createTestWireGuardForLink(t *testing.T, ctx *app.Context, userInfo models.UserInfo, backend string, networkID uint, tag string) *models.WireGuard {
	t.Helper()
	priv, err := wgtypes.GeneratePrivateKey()
	if err != nil {
		t.Fatalf("generate private key: %v", err)
	}
	agentID := "c-" + tag
	// 先创建被 WireGuard 引用的 Agent。
	if err := dao.NewMutation(ctx).CreateAgent(userInfo, &models.Agent{
		AgentID: agentID, Secret: "test-secret-" + tag,
	}); err != nil {
		t.Fatalf("create backing agent for %s: %v", tag, err)
	}
	used, err := dao.NewQuery(ctx).GetWireGuardLocalAddressesByNetworkID(userInfo, networkID)
	if err != nil {
		t.Fatalf("list used addresses for %s: %v", tag, err)
	}
	w := &models.WireGuard{WireGuardEntity: &models.WireGuardEntity{
		Name:         "n-" + tag,
		DisplayName:  "member-" + tag,
		AgentID:      lo.ToPtr(agentID),
		BackendType:  backend,
		MemberKind:   defs.WGMemberManaged,
		PrivateKey:   priv.String(),
		LocalAddress: fmt.Sprintf("10.0.0.%d/32", len(used)+1),
		NetworkID:    networkID,
	}}
	if err := dao.NewMutation(ctx).CreateWireGuard(userInfo, w); err != nil {
		t.Fatalf("create wireguard %s: %v", tag, err)
	}
	return w
}

// createTestEndpointForLink 创建一个持久化的 Endpoint，并返回其 DB 权威记录（含真实 Type）。
func createTestEndpointForLink(t *testing.T, ctx *app.Context, userInfo models.UserInfo, wireguardID uint, epType string) *models.Endpoint {
	t.Helper()
	// 从 DB 权威读取该 WireGuard 所属的 Agent。
	owner, err := dao.NewQuery(ctx).GetWireGuardByID(userInfo, wireguardID)
	if err != nil {
		t.Fatalf("load owning wireguard %d: %v", wireguardID, err)
	}
	entity := &models.EndpointEntity{
		Host: "h-" + epType, Port: 443, Type: epType, WireGuardID: &wireguardID, AgentID: owner.AgentIDOrEmpty(),
	}
	if epType == defs.TransportWS {
		entity.Uri = fmt.Sprintf("ws://h-%s:443/x", epType)
	}
	if err := dao.NewMutation(ctx).CreateEndpoint(userInfo, entity); err != nil {
		t.Fatalf("create endpoint: %v", err)
	}
	eps, err := dao.NewQuery(ctx).ListEndpointsWithFilters(userInfo, 1, 10, "", wireguardID, "")
	if err != nil || len(eps) == 0 {
		t.Fatalf("list created endpoint failed: err=%v eps=%v", err, eps)
	}
	return eps[0]
}

// TestCreateWireGuardLink_RejectsSpoofedEndpointType 锁定 CreateWireGuardLink 必须按
// ep.GetId() 回查 DB 权威 Endpoint 做传输校验，而不是信任请求里客户端提交的 Type 字段——
// 否则可以伪造 {Id: 真实 ws endpoint 的 id, Type: "udp"} 绕过 kernel 后端的 ws 拒绝
// (对齐 UpdateWireGuardLink 已有行为)。
func TestCreateWireGuardLink_RejectsSpoofedEndpointType(t *testing.T) {
	ctx, userInfo := newLinkQueryTestCtx(t)

	kern := createTestWireGuardForLink(t, ctx, userInfo, defs.WGBackendKernel, 1, "kern")
	emb := createTestWireGuardForLink(t, ctx, userInfo, "", 1, "emb")
	realWsEP := createTestEndpointForLink(t, ctx, userInfo, emb.ID, defs.TransportWS)

	req := &pb.CreateWireGuardLinkRequest{
		WireguardLink: &pb.WireGuardLink{
			FromWireguardId: uint32(kern.ID),
			ToWireguardId:   uint32(emb.ID),
			Active:          true,
			DialMode:        pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_ACTIVE,
			ToEndpoint: &pb.Endpoint{
				Id:   uint32(realWsEP.ID),
				Type: defs.TransportUDP, // 伪造：DB 里这条记录真实类型是 ws
				Host: realWsEP.Host,
				Port: realWsEP.Port,
			},
		},
	}

	_, err := CreateWireGuardLink(ctx, req)
	if err == nil {
		t.Fatal("expected CreateWireGuardLink to reject spoofed endpoint type (real endpoint is ws, kernel backend can't use ws), got nil error")
	}
	if !strings.Contains(err.Error(), "kernel backend") {
		t.Fatalf("expected kernel-backend transport rejection error, got: %v", err)
	}
}

// TestCreateWireGuardLink_AcceptsCompatibleEndpoint 对照：两端都是 embedded、DB 权威类型确实是
// ws 时，创建必须成功——防止上面的修复误伤合法路径。
func TestCreateWireGuardLink_AcceptsCompatibleEndpoint(t *testing.T) {
	ctx, userInfo := newLinkQueryTestCtx(t)

	embA := createTestWireGuardForLink(t, ctx, userInfo, "", 1, "a")
	embB := createTestWireGuardForLink(t, ctx, userInfo, "", 1, "b")
	realWsEP := createTestEndpointForLink(t, ctx, userInfo, embB.ID, defs.TransportWS)

	req := &pb.CreateWireGuardLinkRequest{
		WireguardLink: &pb.WireGuardLink{
			FromWireguardId: uint32(embA.ID),
			ToWireguardId:   uint32(embB.ID),
			Active:          true,
			DialMode:        pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_ACTIVE,
			ToEndpoint: &pb.Endpoint{
				Id:   uint32(realWsEP.ID),
				Type: defs.TransportWS,
				Host: realWsEP.Host,
				Port: realWsEP.Port,
			},
		},
	}

	resp, err := CreateWireGuardLink(ctx, req)
	if err != nil {
		t.Fatalf("expected compatible ws link between embedded nodes to succeed, got err: %v", err)
	}
	created, err := dao.NewQuery(ctx).GetWireGuardLinkByID(userInfo, uint(resp.GetWireguardLink().GetId()))
	if err != nil {
		t.Fatalf("reload created link: %v", err)
	}
	if created.ToEndpointID == nil || *created.ToEndpointID != realWsEP.ID {
		t.Fatalf("expected created link to reference endpoint id %d, got %+v", realWsEP.ID, created)
	}
	if created.DialMode != pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_ACTIVE {
		t.Fatalf("forward link must be ACTIVE, got %s", created.DialMode)
	}
	reverse, err := dao.NewQuery(ctx).GetWireGuardLinkByWireGuardIDs(userInfo, embB.ID, embA.ID)
	if err != nil {
		t.Fatalf("reload reverse link: %v", err)
	}
	if reverse.DialMode != pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_PASSIVE || reverse.ToEndpointID != nil {
		t.Fatalf("reverse link must be PASSIVE without endpoint, got %+v", reverse.WireGuardLinkEntity)
	}
}

// TestCreateWireGuardLink_UnspecifiedEndpointSkipsValidation 边界：未指定 endpoint(Id==0，交给
// 系统自动选路)时不做传输校验，即使两端是 kernel+embedded 也必须创建成功。
func TestCreateWireGuardLink_UnspecifiedEndpointSkipsValidation(t *testing.T) {
	ctx, userInfo := newLinkQueryTestCtx(t)

	kern := createTestWireGuardForLink(t, ctx, userInfo, defs.WGBackendKernel, 1, "kern2")
	emb := createTestWireGuardForLink(t, ctx, userInfo, "", 1, "emb2")

	req := &pb.CreateWireGuardLinkRequest{
		WireguardLink: &pb.WireGuardLink{
			FromWireguardId: uint32(kern.ID),
			ToWireguardId:   uint32(emb.ID),
			Active:          true,
			DialMode:        pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_AUTO,
		},
	}

	resp, err := CreateWireGuardLink(ctx, req)
	if err != nil {
		t.Fatalf("expected link with unspecified endpoint to skip transport validation and succeed, got err: %v", err)
	}

	// D-nul：未指定 endpoint 必须持久化为 NULL（不是哨兵 0），正向行与反向行都要满足。
	forward, err := dao.NewQuery(ctx).GetWireGuardLinkByID(userInfo, uint(resp.GetWireguardLink().GetId()))
	if err != nil {
		t.Fatalf("reload forward link: %v", err)
	}
	if forward.ToEndpointID != nil {
		t.Fatalf("expected forward link's to_endpoint_id to be NULL, got %d", *forward.ToEndpointID)
	}
	reverse, err := dao.NewQuery(ctx).GetWireGuardLinkByWireGuardIDs(userInfo, emb.ID, kern.ID)
	if err != nil {
		t.Fatalf("reload reverse link: %v", err)
	}
	if reverse.ToEndpointID != nil {
		t.Fatalf("expected reverse link's to_endpoint_id to be NULL, got %d", *reverse.ToEndpointID)
	}
}

func TestCreateWireGuardLink_RejectsEndpointOwnedByDifferentTarget(t *testing.T) {
	ctx, userInfo := newLinkQueryTestCtx(t)
	from := createTestWireGuardForLink(t, ctx, userInfo, "", 1, "target-from")
	to := createTestWireGuardForLink(t, ctx, userInfo, "", 1, "target-to")
	other := createTestWireGuardForLink(t, ctx, userInfo, "", 1, "target-other")
	otherEndpoint := createTestEndpointForLink(t, ctx, userInfo, other.ID, defs.TransportUDP)

	_, err := CreateWireGuardLink(ctx, &pb.CreateWireGuardLinkRequest{WireguardLink: &pb.WireGuardLink{
		FromWireguardId: uint32(from.ID),
		ToWireguardId:   uint32(to.ID),
		Active:          true,
		DialMode:        pb.WireGuardLinkDialMode_WIRE_GUARD_LINK_DIAL_MODE_ACTIVE,
		ToEndpoint:      &pb.Endpoint{Id: uint32(otherEndpoint.ID)},
	}})
	if err == nil || !strings.Contains(err.Error(), "target wireguard") {
		t.Fatalf("expected endpoint target ownership error, got %v", err)
	}
}
