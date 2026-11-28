package wg

import (
	"strings"
	"testing"
	"time"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"
)

// mustGenPublicKey 生成一个合法的 wireguard 公钥字符串,供"用户提交公钥模式"测试用例使用。
func mustGenPublicKey(t *testing.T) string {
	t.Helper()
	priv, err := wgtypes.GeneratePrivateKey()
	if err != nil {
		t.Fatalf("generate private key: %v", err)
	}
	return priv.PublicKey().String()
}

// createTestManagedMemberWithRoutes 直接构造一个 managed 成员并写入 AdvertisedRoutes，绕过
// CreateWireGuard/UpdateWireGuard 的路由校验流程（非本测试关注点），供 GenExternalDeviceConf
// 的 AllowedIPs 并入宣告子网断言使用。
func createTestManagedMemberWithRoutes(t *testing.T, ctx *app.Context, userInfo models.UserInfo, networkID uint, tag string, routes []string) *models.WireGuard {
	t.Helper()
	m := createTestWireGuardForLink(t, ctx, userInfo, "", networkID, tag)
	m.AdvertisedRoutes = models.GormArray[string](routes)
	if err := dao.NewMutation(ctx).UpdateWireGuard(userInfo, m.ID, m); err != nil {
		t.Fatalf("set advertised routes on %s: %v", tag, err)
	}
	reloaded, err := dao.NewQuery(ctx).GetWireGuardByID(userInfo, m.ID)
	if err != nil {
		t.Fatalf("reload %s: %v", tag, err)
	}
	return reloaded
}

// 用例1 success/面板生成模式
func TestGenExternalDeviceConf_PanelGeneratedKeys(t *testing.T) {
	ctx, userInfo := newLinkQueryTestCtx(t)
	network := createTestNetworkForAddress(t, ctx, userInfo, "conf1", "10.0.40.0/24")
	ap := createTestAccessPoint(t, ctx, userInfo, network.ID, "confap1", defs.TransportUDP)
	// 另一 managed 成员宣告子网:验证 spec §5.3"宣告子网并入"AllowedIPs。
	createTestManagedMemberWithRoutes(t, ctx, userInfo, network.ID, "confm1", []string{"192.168.50.0/24"})

	createResp, err := CreateWireGuard(ctx, newExternalCreateReq(uint32(network.ID), uint32(ap.ID), "confdev1"))
	if err != nil {
		t.Fatalf("create external device failed: %v", err)
	}
	dev := createResp.GetWireguardConfig()

	apPub, err := ap.DerivePublicKey()
	if err != nil {
		t.Fatalf("derive ap public key: %v", err)
	}

	conf, stale, err := GenExternalDeviceConf(ctx, userInfo, uint(dev.GetId()))
	if err != nil {
		t.Fatalf("expected success, got err: %v", err)
	}
	if stale {
		t.Fatalf("expected stale=false on first export")
	}

	if !strings.Contains(conf, "PrivateKey = "+dev.GetPrivateKey()+"\n") {
		t.Fatalf("expected conf to contain real private key, got:\n%s", conf)
	}
	if !strings.Contains(conf, "Address = "+dev.GetLocalAddress()+"\n") {
		t.Fatalf("expected conf to contain device address, got:\n%s", conf)
	}
	if !strings.Contains(conf, "PublicKey = "+apPub+"\n") {
		t.Fatalf("expected conf to contain access point public key, got:\n%s", conf)
	}
	if !strings.Contains(conf, "Endpoint = h-udp:443\n") {
		t.Fatalf("expected conf to contain access point udp endpoint, got:\n%s", conf)
	}
	if !strings.Contains(conf, "192.168.50.0/24") {
		t.Fatalf("expected conf AllowedIPs to include other member's advertised route, got:\n%s", conf)
	}
	if !strings.Contains(conf, network.CIDR) {
		t.Fatalf("expected conf AllowedIPs to include network cidr, got:\n%s", conf)
	}
	if !strings.Contains(conf, "PersistentKeepalive = 25\n") {
		t.Fatalf("expected conf to contain PersistentKeepalive=25, got:\n%s", conf)
	}

	reloaded, err := dao.NewQuery(ctx).GetWireGuardByID(userInfo, uint(dev.GetId()))
	if err != nil {
		t.Fatalf("reload device failed: %v", err)
	}
	if reloaded.ConfGeneratedAt == nil {
		t.Fatalf("expected ConfGeneratedAt to be persisted after export")
	}
}

// 用例2 success/用户公钥模式
func TestGenExternalDeviceConf_UserSuppliedPublicKeyUsesPlaceholder(t *testing.T) {
	ctx, userInfo := newLinkQueryTestCtx(t)
	network := createTestNetworkForAddress(t, ctx, userInfo, "conf2", "10.0.41.0/24")
	ap := createTestAccessPoint(t, ctx, userInfo, network.ID, "confap2", defs.TransportUDP)

	req := newExternalCreateReq(uint32(network.ID), uint32(ap.ID), "confdev2")
	req.WireguardConfig.PublicKey = mustGenPublicKey(t)

	createResp, err := CreateWireGuard(ctx, req)
	if err != nil {
		t.Fatalf("create external device failed: %v", err)
	}
	dev := createResp.GetWireguardConfig()
	if dev.GetPrivateKey() != "" {
		t.Fatalf("expected empty private key in user-supplied-pubkey mode, got %q", dev.GetPrivateKey())
	}

	conf, _, err := GenExternalDeviceConf(ctx, userInfo, uint(dev.GetId()))
	if err != nil {
		t.Fatalf("expected success, got err: %v", err)
	}
	if !strings.Contains(conf, "PrivateKey = "+PlaceholderExternalPrivateKey+"\n") {
		t.Fatalf("expected conf PrivateKey to be placeholder, got:\n%s", conf)
	}
}

// 用例3 failure/接入点无 UDP endpoint(创建后被删)
func TestGenExternalDeviceConf_AccessPointEndpointRemovedAfterCreate(t *testing.T) {
	ctx, userInfo := newLinkQueryTestCtx(t)
	network := createTestNetworkForAddress(t, ctx, userInfo, "conf3", "10.0.42.0/24")
	ap := createTestWireGuardForLink(t, ctx, userInfo, "", network.ID, "confap3")
	ep := createTestEndpointForLink(t, ctx, userInfo, ap.ID, defs.TransportUDP)

	createResp, err := CreateWireGuard(ctx, newExternalCreateReq(uint32(network.ID), uint32(ap.ID), "confdev3"))
	if err != nil {
		t.Fatalf("create external device failed: %v", err)
	}
	dev := createResp.GetWireguardConfig()

	// 创建后再删除接入点的 udp advertised endpoint,模拟"曾经合法,现已失效"。
	if err := dao.NewMutation(ctx).DeleteEndpoint(userInfo, ep.ID); err != nil {
		t.Fatalf("delete endpoint failed: %v", err)
	}

	_, _, err = GenExternalDeviceConf(ctx, userInfo, uint(dev.GetId()))
	if err == nil {
		t.Fatal("expected error when access point has no udp advertised endpoint")
	}
	if !strings.Contains(err.Error(), "advertised endpoint") {
		t.Fatalf("expected error to guide towards configuring an advertised endpoint, got: %v", err)
	}
}

// 用例4 stale 语义:首次导出 stale=false 且 ConfGeneratedAt 落库;网络内成员更新推后再导出
// stale=true;导出后第三次调用 stale=false(不能自我误报)。
func TestGenExternalDeviceConf_StaleLifecycle(t *testing.T) {
	ctx, userInfo := newLinkQueryTestCtx(t)
	network := createTestNetworkForAddress(t, ctx, userInfo, "conf4", "10.0.43.0/24")
	ap := createTestAccessPoint(t, ctx, userInfo, network.ID, "confap4", defs.TransportUDP)
	member := createTestWireGuardForLink(t, ctx, userInfo, "", network.ID, "confm4")

	createResp, err := CreateWireGuard(ctx, newExternalCreateReq(uint32(network.ID), uint32(ap.ID), "confdev4"))
	if err != nil {
		t.Fatalf("create external device failed: %v", err)
	}
	dev := createResp.GetWireguardConfig()

	_, stale1, err := GenExternalDeviceConf(ctx, userInfo, uint(dev.GetId()))
	if err != nil {
		t.Fatalf("first export failed: %v", err)
	}
	if stale1 {
		t.Fatalf("expected stale=false on first export")
	}

	// sqlite 时间戳有效精度可能与 Go time.Now() 的调用间隔同落一秒；显式跨过一个整秒边界，
	// 避免"member.UpdatedAt 恰好等于/未晚于第一次 ConfGeneratedAt"导致误判 stale=false。
	time.Sleep(1100 * time.Millisecond)

	// 直接推进 member 的 updated_at,模拟宣告子网/成员状态变更(spec §5.3)。
	db := ctx.GetApp().GetDBManager().GetDefaultDB()
	if err := db.Model(&models.WireGuard{}).Where("id = ?", member.ID).
		Update("updated_at", time.Now()).Error; err != nil {
		t.Fatalf("touch member updated_at failed: %v", err)
	}

	// 再跨过一个整秒边界,确保第二次导出捕获的"now"(将写入新的 ConfGeneratedAt)
	// 严格晚于上面刚写入的 member.updated_at,这样第三次调用才不会因为该 member
	// 而继续误报 stale。
	time.Sleep(1100 * time.Millisecond)

	_, stale2, err := GenExternalDeviceConf(ctx, userInfo, uint(dev.GetId()))
	if err != nil {
		t.Fatalf("second export failed: %v", err)
	}
	if !stale2 {
		t.Fatalf("expected stale=true after member update")
	}

	_, stale3, err := GenExternalDeviceConf(ctx, userInfo, uint(dev.GetId()))
	if err != nil {
		t.Fatalf("third export failed: %v", err)
	}
	if stale3 {
		t.Fatalf("expected stale=false immediately after a fresh export (no self false-positive)")
	}
}

// 审查追加(Finding 1):更换接入点后 conf_stale 必须变为 true。spec §11 允许更换接入点
// (updateExternalDevice 的 AccessPointWGID 分支),AP 切换后 [Peer] 段实际已变,用户需要被
// 提示重新导入;回归锁定 externalMembersUpdatedSince 此前无条件排除 dev 自身导致的永久漏报。
func TestGenExternalDeviceConf_AccessPointSwitchMarksStale(t *testing.T) {
	ctx, userInfo := newLinkQueryTestCtx(t)
	network := createTestNetworkForAddress(t, ctx, userInfo, "conf7", "10.0.46.0/24")
	apA := createTestAccessPoint(t, ctx, userInfo, network.ID, "confap7a", defs.TransportUDP)
	// apB 不能复用 createTestAccessPoint(epType=udp):createTestEndpointForLink 固定用
	// host="h-"+epType,与 apA 的 endpoint 撞 (host,port,type,agent_id) 联合唯一索引
	// (agent_id 两者都是空串);手工建一个 host 不同的 udp endpoint 规避碰撞。
	apB := createTestWireGuardForLink(t, ctx, userInfo, "", network.ID, "confap7b")
	if err := dao.NewMutation(ctx).CreateEndpoint(userInfo, &models.EndpointEntity{
		Host: "h-udp-b", Port: 443, Type: defs.TransportUDP, WireGuardID: &apB.ID, AgentID: apB.AgentIDOrEmpty(),
	}); err != nil {
		t.Fatalf("create apB endpoint failed: %v", err)
	}

	createResp, err := CreateWireGuard(ctx, newExternalCreateReq(uint32(network.ID), uint32(apA.ID), "confdev7"))
	if err != nil {
		t.Fatalf("create external device failed: %v", err)
	}
	dev := createResp.GetWireguardConfig()

	if _, stale, err := GenExternalDeviceConf(ctx, userInfo, uint(dev.GetId())); err != nil {
		t.Fatalf("first export failed: %v", err)
	} else if stale {
		t.Fatalf("expected stale=false on first export")
	}

	// sqlite 时间戳有效精度问题(同 StaleLifecycle 用例):跨过一个整秒边界,确保 AP 切换写入
	// 的 UpdatedAt 严格晚于第一次导出捕获的 ConfGeneratedAt。
	time.Sleep(1100 * time.Millisecond)

	if _, err := UpdateWireGuard(ctx, &pb.UpdateWireGuardRequest{WireguardConfig: &pb.WireGuardConfig{
		Id:              dev.GetId(),
		DisplayName:     dev.GetDisplayName(),
		AccessPointWgId: uint32(apB.ID),
	}}); err != nil {
		t.Fatalf("switch access point failed: %v", err)
	}

	getResp, err := GetWireGuard(ctx, &pb.GetWireGuardRequest{Id: lo32(dev.GetId())})
	if err != nil {
		t.Fatalf("get wireguard failed: %v", err)
	}
	if !getResp.GetWireguardConfig().GetConfStale() {
		t.Fatalf("expected conf_stale=true after switching access point; self-change must not be excluded from staleness comparison")
	}
}

// 审查追加(Finding 2):AllowedIPs 必须排除 dev 自身宣告的子网(防路由成环的关键不变量)——
// 那段流量本就在本地,经接入点转发会成环。断言生成 conf 含另一 managed 成员的宣告子网,
// 不含 dev 自己的宣告子网。
func TestGenExternalDeviceConf_AllowedIPsExcludesOwnAdvertisedRoutes(t *testing.T) {
	ctx, userInfo := newLinkQueryTestCtx(t)
	network := createTestNetworkForAddress(t, ctx, userInfo, "conf8", "10.0.47.0/24")
	ap := createTestAccessPoint(t, ctx, userInfo, network.ID, "confap8", defs.TransportUDP)
	createTestManagedMemberWithRoutes(t, ctx, userInfo, network.ID, "confm8", []string{"192.168.60.0/24"})

	createResp, err := CreateWireGuard(ctx, newExternalCreateReq(uint32(network.ID), uint32(ap.ID), "confdev8"))
	if err != nil {
		t.Fatalf("create external device failed: %v", err)
	}
	dev := createResp.GetWireguardConfig()

	if _, err := UpdateWireGuard(ctx, &pb.UpdateWireGuardRequest{WireguardConfig: &pb.WireGuardConfig{
		Id:               dev.GetId(),
		DisplayName:      dev.GetDisplayName(),
		AdvertisedRoutes: []string{"192.168.77.0/24"},
	}}); err != nil {
		t.Fatalf("set own advertised routes failed: %v", err)
	}

	conf, _, err := GenExternalDeviceConf(ctx, userInfo, uint(dev.GetId()))
	if err != nil {
		t.Fatalf("expected success, got err: %v", err)
	}
	if !strings.Contains(conf, "192.168.60.0/24") {
		t.Fatalf("expected conf AllowedIPs to include other member's advertised route, got:\n%s", conf)
	}
	if strings.Contains(conf, "192.168.77.0/24") {
		t.Fatalf("expected conf AllowedIPs to exclude device's own advertised route (routing loop guard), got:\n%s", conf)
	}
}

// 用例5 failure/对 managed 成员调用
func TestGenExternalDeviceConf_RejectsManagedMember(t *testing.T) {
	ctx, userInfo := newLinkQueryTestCtx(t)
	network := createTestNetworkForAddress(t, ctx, userInfo, "conf5", "10.0.44.0/24")
	managed := createTestWireGuardForLink(t, ctx, userInfo, "", network.ID, "confmanaged5")

	_, _, err := GenExternalDeviceConf(ctx, userInfo, managed.ID)
	if err == nil {
		t.Fatal("expected error calling GenExternalDeviceConf on a managed member")
	}
	if !strings.Contains(err.Error(), "not an external device") {
		t.Fatalf("expected 'not an external device' error, got: %v", err)
	}
}

// GetExternalDeviceConf handler 的最小成功路径:走 pb 请求/响应封装。
func TestGetExternalDeviceConf_Handler(t *testing.T) {
	ctx, userInfo := newLinkQueryTestCtx(t)
	network := createTestNetworkForAddress(t, ctx, userInfo, "conf6", "10.0.45.0/24")
	ap := createTestAccessPoint(t, ctx, userInfo, network.ID, "confap6", defs.TransportUDP)

	createResp, err := CreateWireGuard(ctx, newExternalCreateReq(uint32(network.ID), uint32(ap.ID), "confdev6"))
	if err != nil {
		t.Fatalf("create external device failed: %v", err)
	}
	dev := createResp.GetWireguardConfig()

	resp, err := GetExternalDeviceConf(ctx, &pb.GetExternalDeviceConfRequest{WireguardId: &dev.Id})
	if err != nil {
		t.Fatalf("expected success, got err: %v", err)
	}
	if resp.GetConf() == "" {
		t.Fatalf("expected non-empty conf")
	}
	if resp.GetStale() {
		t.Fatalf("expected stale=false on first export via handler")
	}
}
