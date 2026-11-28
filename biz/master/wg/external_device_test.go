package wg

import (
	"fmt"
	"strings"
	"testing"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/samber/lo"
	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"
)

// createTestAccessPoint 创建一个 managed 接入点 WireGuard 行,epType 非空时额外绑定一个该
// 传输类型的 advertised endpoint(供 validateAccessPoint 的 UDP 校验用例复用)。
func createTestAccessPoint(t *testing.T, ctx *app.Context, userInfo models.UserInfo, networkID uint, tag, epType string) *models.WireGuard {
	t.Helper()
	ap := createTestWireGuardForLink(t, ctx, userInfo, "", networkID, tag)
	if epType != "" {
		createTestEndpointForLink(t, ctx, userInfo, ap.ID, epType)
	}
	return ap
}

// createTestExternalAP 直接构造一个 MemberKind=external 的 WireGuard 行,供"接入点本身是
// external"的拒绝路径测试(不经 createExternalDevice,不需要真实影子 client 行,因为
// validateAccessPoint 的 external 拒绝检查发生在任何 client 查询之前)。
func createTestExternalAP(t *testing.T, ctx *app.Context, userInfo models.UserInfo, networkID uint, tag string) *models.WireGuard {
	t.Helper()
	priv, err := wgtypes.GeneratePrivateKey()
	if err != nil {
		t.Fatalf("generate private key: %v", err)
	}
	used, err := dao.NewQuery(ctx).GetWireGuardLocalAddressesByNetworkID(userInfo, networkID)
	if err != nil {
		t.Fatalf("list used addresses for external ap %s: %v", tag, err)
	}
	w := &models.WireGuard{WireGuardEntity: &models.WireGuardEntity{
		DisplayName:  "external-" + tag,
		MemberKind:   defs.WGMemberExternal,
		PrivateKey:   priv.String(),
		LocalAddress: fmt.Sprintf("10.0.0.%d/32", len(used)+1),
		NetworkID:    networkID,
	}}
	if err := dao.NewMutation(ctx).CreateWireGuard(userInfo, w); err != nil {
		t.Fatalf("create external ap %s: %v", tag, err)
	}
	return w
}

func newExternalCreateReq(networkID, apID uint32, displayName string) *pb.CreateWireGuardRequest {
	return &pb.CreateWireGuardRequest{WireguardConfig: &pb.WireGuardConfig{
		DisplayName:     displayName,
		NetworkId:       networkID,
		AccessPointWgId: apID,
		MemberKind:      defs.WGMemberExternal,
	}}
}

// 用例1 success/面板生成模式
func TestCreateExternalDevice_PanelGeneratedKeys(t *testing.T) {
	ctx, userInfo := newLinkQueryTestCtx(t)
	network := createTestNetworkForAddress(t, ctx, userInfo, "ext1", "10.0.20.0/24")
	ap := createTestAccessPoint(t, ctx, userInfo, network.ID, "ap1", defs.TransportUDP)

	resp, err := CreateWireGuard(ctx, newExternalCreateReq(uint32(network.ID), uint32(ap.ID), "dev1"))
	if err != nil {
		t.Fatalf("expected success, got err: %v", err)
	}
	if resp.GetStatus().GetCode() != pb.RespCode_RESP_CODE_SUCCESS {
		t.Fatalf("expected success status, got %+v", resp.GetStatus())
	}

	created := resp.GetWireguardConfig()
	if created.GetInterfaceName() != "" || created.GetDisplayName() != "dev1" {
		t.Fatalf("expected external name to be empty and display name persisted, got name=%q display=%q", created.GetInterfaceName(), created.GetDisplayName())
	}
	if created.GetPrivateKey() == "" {
		t.Fatalf("expected non-empty private key in panel-generated mode")
	}
	if created.GetPublicKey() != "" {
		t.Fatalf("expected empty public key in panel-generated mode, got %q", created.GetPublicKey())
	}
	// D-cli:external 不再伪造 shadow client,pb 边界上 agent_id 翻译成空串。
	if created.GetAgentId() != "" {
		t.Fatalf("expected external device to have no agent_id (no shadow client), got %q", created.GetAgentId())
	}
	if !strings.HasPrefix(created.GetLocalAddress(), "10.0.20.") {
		t.Fatalf("expected local address inside network cidr 10.0.20.0/24, got %q", created.GetLocalAddress())
	}

	reloaded, err := dao.NewQuery(ctx).GetWireGuardByID(userInfo, uint(created.GetId()))
	if err != nil {
		t.Fatalf("reload external device: %v", err)
	}
	if reloaded.AgentID != nil {
		t.Fatalf("expected external device's agent_id column to be NULL, got %q", *reloaded.AgentID)
	}
}

// 用例2 success/用户公钥模式
func TestCreateExternalDevice_UserSuppliedPublicKey(t *testing.T) {
	ctx, userInfo := newLinkQueryTestCtx(t)
	network := createTestNetworkForAddress(t, ctx, userInfo, "ext2", "10.0.21.0/24")
	ap := createTestAccessPoint(t, ctx, userInfo, network.ID, "ap2", defs.TransportUDP)

	priv, err := wgtypes.GeneratePrivateKey()
	if err != nil {
		t.Fatalf("generate private key: %v", err)
	}
	pub := priv.PublicKey().String()

	req := newExternalCreateReq(uint32(network.ID), uint32(ap.ID), "dev2")
	req.WireguardConfig.PublicKey = pub

	resp, err := CreateWireGuard(ctx, req)
	if err != nil {
		t.Fatalf("expected success, got err: %v", err)
	}
	created := resp.GetWireguardConfig()
	if created.GetPrivateKey() != "" {
		t.Fatalf("expected empty private key in user-supplied-pubkey mode, got %q", created.GetPrivateKey())
	}
	if created.GetPublicKey() != pub {
		t.Fatalf("expected public key %q, got %q", pub, created.GetPublicKey())
	}
}

// 用例3 failure/非法公钥
func TestCreateExternalDevice_InvalidPublicKey(t *testing.T) {
	ctx, userInfo := newLinkQueryTestCtx(t)
	network := createTestNetworkForAddress(t, ctx, userInfo, "ext3", "10.0.22.0/24")
	ap := createTestAccessPoint(t, ctx, userInfo, network.ID, "ap3", defs.TransportUDP)

	req := newExternalCreateReq(uint32(network.ID), uint32(ap.ID), "dev3")
	req.WireguardConfig.PublicKey = "garbage"

	_, err := CreateWireGuard(ctx, req)
	if err == nil {
		t.Fatal("expected error for invalid public key")
	}
	if !strings.Contains(err.Error(), "parse public key") {
		t.Fatalf("expected 'parse public key' error, got: %v", err)
	}
}

func TestCreateExternalDevice_DisplayNameRequired(t *testing.T) {
	ctx, userInfo := newLinkQueryTestCtx(t)
	network := createTestNetworkForAddress(t, ctx, userInfo, "ext-display-required", "10.0.46.0/24")
	ap := createTestAccessPoint(t, ctx, userInfo, network.ID, "ext-display-required-ap", defs.TransportUDP)

	for _, displayName := range []string{"", " \t\n "} {
		_, err := CreateWireGuard(ctx, newExternalCreateReq(uint32(network.ID), uint32(ap.ID), displayName))
		if err == nil || !strings.Contains(err.Error(), "wireguard display name is required") {
			t.Fatalf("display name %q: expected required error, got %v", displayName, err)
		}
	}
}

// 用例4 failure/接入点无 UDP endpoint
func TestCreateExternalDevice_AccessPointNoUDP(t *testing.T) {
	ctx, userInfo := newLinkQueryTestCtx(t)
	network := createTestNetworkForAddress(t, ctx, userInfo, "ext4", "10.0.23.0/24")
	ap := createTestAccessPoint(t, ctx, userInfo, network.ID, "ap4", defs.TransportWS)

	_, err := CreateWireGuard(ctx, newExternalCreateReq(uint32(network.ID), uint32(ap.ID), "dev4"))
	if err == nil {
		t.Fatal("expected error for access point without udp endpoint")
	}
	if !strings.Contains(err.Error(), "udp") {
		t.Fatalf("expected udp-related error, got: %v", err)
	}
}

// 用例5 failure/接入点是 external
func TestCreateExternalDevice_AccessPointIsExternal(t *testing.T) {
	ctx, userInfo := newLinkQueryTestCtx(t)
	network := createTestNetworkForAddress(t, ctx, userInfo, "ext5", "10.0.24.0/24")
	extAP := createTestExternalAP(t, ctx, userInfo, network.ID, "ap5")

	_, err := CreateWireGuard(ctx, newExternalCreateReq(uint32(network.ID), uint32(extAP.ID), "dev5"))
	if err == nil {
		t.Fatal("expected error when access point is itself external")
	}
}

// 用例6 boundary/第二台设备:两行 ListenPort 均为 0 但 AgentID 不同,唯一索引不冲突
func TestCreateExternalDevice_SecondDeviceNoIndexCollision(t *testing.T) {
	ctx, userInfo := newLinkQueryTestCtx(t)
	network := createTestNetworkForAddress(t, ctx, userInfo, "ext6", "10.0.25.0/24")
	ap := createTestAccessPoint(t, ctx, userInfo, network.ID, "ap6", defs.TransportUDP)

	resp1, err := CreateWireGuard(ctx, newExternalCreateReq(uint32(network.ID), uint32(ap.ID), "dev6a"))
	if err != nil {
		t.Fatalf("first device create failed: %v", err)
	}
	resp2, err := CreateWireGuard(ctx, newExternalCreateReq(uint32(network.ID), uint32(ap.ID), "dev6b"))
	if err != nil {
		t.Fatalf("second device create failed: %v", err)
	}

	c1, c2 := resp1.GetWireguardConfig(), resp2.GetWireguardConfig()
	// D-idx:两条 external 行都是 (agent_id=NULL, listen_port=0),NULL-distinct 保证不冲突,
	// 不再靠"伪造不同 shadow client id"来避免撞索引。
	if c1.GetId() == c2.GetId() {
		t.Fatalf("expected distinct wireguard ids, both got %d", c1.GetId())
	}
	if c1.GetAgentId() != "" || c2.GetAgentId() != "" {
		t.Fatalf("expected both external devices to have empty agent_id, got %q and %q", c1.GetAgentId(), c2.GetAgentId())
	}
	if c1.GetListenPort() != 0 || c2.GetListenPort() != 0 {
		t.Fatalf("expected both external devices to have ListenPort=0, got %d and %d", c1.GetListenPort(), c2.GetListenPort())
	}
}

// 用例7 删除:external 设备删除成功,且从不产生 client 行清理的需求
// (createExternalDevice 从不建 client 行,D-cli)。
func TestDeleteExternalDevice_Succeeds(t *testing.T) {
	ctx, userInfo := newLinkQueryTestCtx(t)
	network := createTestNetworkForAddress(t, ctx, userInfo, "ext7", "10.0.26.0/24")
	ap := createTestAccessPoint(t, ctx, userInfo, network.ID, "ap7", defs.TransportUDP)

	createResp, err := CreateWireGuard(ctx, newExternalCreateReq(uint32(network.ID), uint32(ap.ID), "dev7"))
	if err != nil {
		t.Fatalf("create failed: %v", err)
	}
	created := createResp.GetWireguardConfig()

	if _, err := DeleteWireGuard(ctx, &pb.DeleteWireGuardRequest{Id: lo.ToPtr(created.GetId())}); err != nil {
		t.Fatalf("delete failed: %v", err)
	}

	if _, err := dao.NewQuery(ctx).GetWireGuardByID(userInfo, uint(created.GetId())); err == nil {
		t.Fatal("expected external wireguard row to be gone after delete")
	}
}

// 用例8:创建 external 设备不再产生 shadow client 行(D-cli),ListClients 结果应该只有
// 真实 client,不再需要 normalClientFilter 做 wgext- 前缀过滤。
func TestListAgents_NotPollutedByExternalDevices(t *testing.T) {
	ctx, userInfo := newLinkQueryTestCtx(t)
	network := createTestNetworkForAddress(t, ctx, userInfo, "ext8", "10.0.27.0/24")
	ap := createTestAccessPoint(t, ctx, userInfo, network.ID, "ap8", defs.TransportUDP)

	if _, err := CreateWireGuard(ctx, newExternalCreateReq(uint32(network.ID), uint32(ap.ID), "dev8")); err != nil {
		t.Fatalf("create external device failed: %v", err)
	}
	if err := dao.NewMutation(ctx).CreateAgent(userInfo, &models.Agent{
		AgentID: "real-client-1", Secret: "secret",
	}); err != nil {
		t.Fatalf("create real client failed: %v", err)
	}

	agents, _, err := dao.NewQuery(ctx).ListAgents(userInfo, 1, 50, "", false, nil)
	if err != nil {
		t.Fatalf("list agents failed: %v", err)
	}
	// external 设备不会额外创建 Agent。
	if len(agents) != 2 {
		t.Fatalf("expected exactly 2 agents (ap backing client + real client), got %d: %+v", len(agents), agents)
	}
	seen := map[string]bool{}
	for _, c := range agents {
		seen[c.AgentID] = true
	}
	if !seen[ap.AgentIDOrEmpty()] || !seen["real-client-1"] {
		t.Fatalf("expected agents to be exactly {%q, %q}, got %+v", ap.AgentIDOrEmpty(), "real-client-1", agents)
	}
}

// 补充用例(非 brief 8 条清单,但 Step3c 的白名单更新行为需要独立覆盖):
// UpdateWireGuard 的 external 分支只允许改动白名单字段,member_kind/密钥/agent_id 必须
// 原样保留,即使请求里塞了别的值。
func TestUpdateExternalDevice_WhitelistFieldsOnly(t *testing.T) {
	ctx, userInfo := newLinkQueryTestCtx(t)
	network := createTestNetworkForAddress(t, ctx, userInfo, "extu1", "10.0.28.0/24")
	ap := createTestAccessPoint(t, ctx, userInfo, network.ID, "apu1", defs.TransportUDP)

	createResp, err := CreateWireGuard(ctx, newExternalCreateReq(uint32(network.ID), uint32(ap.ID), "devu1"))
	if err != nil {
		t.Fatalf("create failed: %v", err)
	}
	created := createResp.GetWireguardConfig()

	updResp, err := UpdateWireGuard(ctx, &pb.UpdateWireGuardRequest{WireguardConfig: &pb.WireGuardConfig{
		Id:               created.GetId(),
		DisplayName:      "  devu1-renamed  ",
		NetworkId:        uint32(network.ID) + 999,        // 尝试改 network,必须被忽略
		AccessPointWgId:  uint32(ap.ID),                   // 不变,不触发重校验
		MemberKind:       defs.WGMemberManaged,            // 尝试改 member_kind,必须被忽略
		PrivateKey:       "attacker-supplied-private-key", // 尝试改密钥,必须被忽略
		AdvertisedRoutes: []string{"192.168.99.0/24"},
		Tags:             []string{"t1"},
	}})
	if err != nil {
		t.Fatalf("update failed: %v", err)
	}
	updated := updResp.GetWireguardConfig()

	if updated.GetInterfaceName() != "" || updated.GetDisplayName() != "devu1-renamed" {
		t.Fatalf("expected display name updated without interface name, got name=%q display=%q", updated.GetInterfaceName(), updated.GetDisplayName())
	}
	if updated.GetMemberKind() != defs.WGMemberExternal {
		t.Fatalf("member_kind must not change via update, got %q", updated.GetMemberKind())
	}
	if updated.GetPrivateKey() != created.GetPrivateKey() {
		t.Fatalf("private key must not change via update")
	}
	if updated.GetAgentId() != created.GetAgentId() {
		t.Fatalf("client id must not change via update")
	}
	if updated.GetNetworkId() != uint32(network.ID) {
		t.Fatalf("network id must not change via update, got %d", updated.GetNetworkId())
	}
	if len(updated.GetAdvertisedRoutes()) != 1 || updated.GetAdvertisedRoutes()[0] != "192.168.99.0/24" {
		t.Fatalf("expected advertised routes updated, got %+v", updated.GetAdvertisedRoutes())
	}
}

func TestUpdateExternalDevice_DuplicateDisplayNameKeepsOriginal(t *testing.T) {
	ctx, userInfo := newLinkQueryTestCtx(t)
	network := createTestNetworkForAddress(t, ctx, userInfo, "external-display-conflict", "10.0.55.0/24")
	ap := createTestAccessPoint(t, ctx, userInfo, network.ID, "external-display-conflict-ap", defs.TransportUDP)
	firstResp, err := CreateWireGuard(ctx, newExternalCreateReq(uint32(network.ID), uint32(ap.ID), "external-first"))
	if err != nil {
		t.Fatalf("create first: %v", err)
	}
	secondResp, err := CreateWireGuard(ctx, newExternalCreateReq(uint32(network.ID), uint32(ap.ID), "external-second"))
	if err != nil {
		t.Fatalf("create second: %v", err)
	}
	second := secondResp.GetWireguardConfig()
	_, err = UpdateWireGuard(ctx, &pb.UpdateWireGuardRequest{WireguardConfig: &pb.WireGuardConfig{
		Id: second.GetId(), DisplayName: "  " + firstResp.GetWireguardConfig().GetDisplayName() + "  ", AccessPointWgId: uint32(ap.ID),
	}})
	if err == nil || !strings.Contains(err.Error(), "already contains member") {
		t.Fatalf("expected readable conflict, got %v", err)
	}
	reloaded, loadErr := dao.NewQuery(ctx).GetWireGuardByID(userInfo, uint(second.GetId()))
	if loadErr != nil {
		t.Fatalf("reload second: %v", loadErr)
	}
	if reloaded.DisplayName != "external-second" {
		t.Fatalf("expected original name, got %q", reloaded.DisplayName)
	}
}

// 补充用例:更换接入点(AccessPointWGID 变化)必须重跑 validateAccessPoint——切到一个没有
// UDP endpoint 的接入点必须被拒绝,而不是静默接受。
func TestUpdateExternalDevice_AccessPointChangeRevalidates(t *testing.T) {
	ctx, userInfo := newLinkQueryTestCtx(t)
	network := createTestNetworkForAddress(t, ctx, userInfo, "extu2", "10.0.29.0/24")
	apGood := createTestAccessPoint(t, ctx, userInfo, network.ID, "apu2good", defs.TransportUDP)
	apBad := createTestAccessPoint(t, ctx, userInfo, network.ID, "apu2bad", defs.TransportWS)

	createResp, err := CreateWireGuard(ctx, newExternalCreateReq(uint32(network.ID), uint32(apGood.ID), "devu2"))
	if err != nil {
		t.Fatalf("create failed: %v", err)
	}
	created := createResp.GetWireguardConfig()

	_, err = UpdateWireGuard(ctx, &pb.UpdateWireGuardRequest{WireguardConfig: &pb.WireGuardConfig{
		Id:              created.GetId(),
		InterfaceName:   created.GetInterfaceName(),
		AccessPointWgId: uint32(apBad.ID),
	}})
	if err == nil {
		t.Fatal("expected error switching to access point without udp endpoint")
	}
	if !strings.Contains(err.Error(), "udp") {
		t.Fatalf("expected udp-related error, got: %v", err)
	}
}

// TestCreateWireGuard_ManagedWithoutAgentIDRejected 与
// TestCreateWireGuard_ExternalWithAgentIDRejected 锁定 validateMemberAgentID 的两个方向。
func TestCreateWireGuard_ManagedWithoutAgentIDRejected(t *testing.T) {
	ctx, userInfo := newLinkQueryTestCtx(t)
	network := createTestNetworkForAddress(t, ctx, userInfo, "mkv1", "10.0.43.0/24")

	req := &pb.CreateWireGuardRequest{WireguardConfig: &pb.WireGuardConfig{
		InterfaceName: "mkv1-dev", NetworkId: uint32(network.ID), LocalAddress: "10.0.43.1/32",
		PrivateKey: "irrelevant-but-nonempty",
		// AgentId 故意留空
	}}
	if _, err := CreateWireGuard(ctx, req); err == nil {
		t.Fatal("expected managed member without agent_id to be rejected")
	}
}

func TestCreateWireGuard_ExternalWithAgentIDRejected(t *testing.T) {
	ctx, userInfo := newLinkQueryTestCtx(t)
	network := createTestNetworkForAddress(t, ctx, userInfo, "mkv2", "10.0.44.0/24")
	ap := createTestAccessPoint(t, ctx, userInfo, network.ID, "mkv2ap", defs.TransportUDP)

	req := newExternalCreateReq(uint32(network.ID), uint32(ap.ID), "mkv2-dev")
	req.WireguardConfig.AgentId = "should-not-be-set"
	if _, err := CreateWireGuard(ctx, req); err == nil {
		t.Fatal("expected external member with agent_id to be rejected")
	}
}

// TestDeleteWireGuard_AccessPointGuard 锁定 D-ap:仍是某些 external 成员接入点的行拒绝删除,
// 错误信息带数量;不是任何人接入点的普通成员正常删除。
func TestDeleteWireGuard_AccessPointGuard(t *testing.T) {
	ctx, userInfo := newLinkQueryTestCtx(t)
	// 未迁移业务没有 Agent 绑定时返回功能不可用。
	network := createTestNetworkForAddress(t, ctx, userInfo, "apguard1", "10.0.47.0/24")
	ap := createTestAccessPoint(t, ctx, userInfo, network.ID, "apguard1ap", defs.TransportUDP)

	if _, err := CreateWireGuard(ctx, newExternalCreateReq(uint32(network.ID), uint32(ap.ID), "apguard1ext1")); err != nil {
		t.Fatalf("create external device 1 failed: %v", err)
	}
	if _, err := CreateWireGuard(ctx, newExternalCreateReq(uint32(network.ID), uint32(ap.ID), "apguard1ext2")); err != nil {
		t.Fatalf("create external device 2 failed: %v", err)
	}

	_, err := DeleteWireGuard(ctx, &pb.DeleteWireGuardRequest{Id: lo.ToPtr(uint32(ap.ID))})
	if err == nil {
		t.Fatal("expected delete to be rejected while access point still has external children")
	}
	if !strings.Contains(err.Error(), "2") {
		t.Fatalf("expected error message to mention the child count (2), got: %v", err)
	}

	// 普通成员(不是任何人的接入点)删除必须成功。
	other := createTestWireGuardForLink(t, ctx, userInfo, "", network.ID, "apguard1other")
	if _, err := DeleteWireGuard(ctx, &pb.DeleteWireGuardRequest{Id: lo.ToPtr(uint32(other.ID))}); err != nil {
		t.Fatalf("expected ordinary member delete to succeed, got: %v", err)
	}
}
