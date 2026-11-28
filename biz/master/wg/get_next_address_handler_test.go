package wg

import (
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

// createTestNetworkForAddress 创建一个持久化 Network 并回查其 DB 权威记录(含 ID)，
// 供 allocateAddressForNetwork / GetNextAddress 测试引用其 ID。
//
// 注意:回查特意用 ListNetworks 而非 ListNetworksWithKeyword —— 后者对 CIDR 字段拼了字面量
// "cidr" 到原生 SQL(services/dao/network.go:124/148),但 gorm 默认命名策略把 CIDR 映射成
// 列名 c_id_r,导致该 keyword 查询在任何用默认命名策略的库上必然报 "no such column: cidr"
// (预置 bug,与本任务无关,未顺手修)。每个测试用例都用全新的内存库(newLinkQueryTestCtx)，
// 所以 ListNetworks 唯一一条记录即为本用例所建。
func createTestNetworkForAddress(t *testing.T, ctx *app.Context, userInfo models.UserInfo, tag, cidr string) *models.Network {
	t.Helper()
	name := "net-addr-" + tag
	if err := dao.NewMutation(ctx).CreateNetwork(userInfo, &models.NetworkEntity{Name: name, CIDR: cidr}); err != nil {
		t.Fatalf("create network %s: %v", tag, err)
	}
	nets, err := dao.NewQuery(ctx).ListNetworks(userInfo, 1, 10, nil)
	if err != nil || len(nets) == 0 {
		t.Fatalf("list created network failed: err=%v nets=%v", err, nets)
	}
	for _, n := range nets {
		if n.Name == name {
			return n
		}
	}
	t.Fatalf("created network %q not found in list: %+v", name, nets)
	return nil
}

// createTestWireGuardWithAddress 创建一个占用 localAddress 的持久化 WireGuard 节点，
// 供"跳过占用地址"和"desired 被占"测试构造已用地址。
func createTestWireGuardWithAddress(t *testing.T, ctx *app.Context, userInfo models.UserInfo, networkID uint, tag, localAddress string) *models.WireGuard {
	t.Helper()
	priv, err := wgtypes.GeneratePrivateKey()
	if err != nil {
		t.Fatalf("generate private key: %v", err)
	}
	agentID := "c-addr-" + tag
	if err := dao.NewMutation(ctx).CreateAgent(userInfo, &models.Agent{
		AgentID: agentID, Secret: "test-secret-" + tag,
	}); err != nil {
		t.Fatalf("create backing client for %s: %v", tag, err)
	}
	w := &models.WireGuard{WireGuardEntity: &models.WireGuardEntity{
		Name:         "n-addr-" + tag,
		DisplayName:  "member-addr-" + tag,
		AgentID:      lo.ToPtr(agentID),
		MemberKind:   defs.WGMemberManaged,
		PrivateKey:   priv.String(),
		LocalAddress: localAddress,
		NetworkID:    networkID,
	}}
	if err := dao.NewMutation(ctx).CreateWireGuard(userInfo, w); err != nil {
		t.Fatalf("create wireguard %s: %v", tag, err)
	}
	return w
}

// TestAllocateAddressForNetwork_SequentialEmpty 空网络、desired 为空时应分配 CIDR 内首个
// 主机位地址(10.0.0.0/24 -> .1)。
func TestAllocateAddressForNetwork_SequentialEmpty(t *testing.T) {
	ctx, userInfo := newLinkQueryTestCtx(t)
	network := createTestNetworkForAddress(t, ctx, userInfo, "seq", "10.0.0.0/24")

	addr, err := allocateAddressForNetwork(ctx, userInfo, network.ID, "")
	if err != nil {
		t.Fatalf("expected success, got err: %v", err)
	}
	if addr != "10.0.0.1/24" {
		t.Fatalf("expected first free host address 10.0.0.1/24, got %q", addr)
	}
}

// TestAllocateAddressForNetwork_SkipsUsed 已占用 .1 时,desired 为空应跳过占用地址分配 .2。
func TestAllocateAddressForNetwork_SkipsUsed(t *testing.T) {
	ctx, userInfo := newLinkQueryTestCtx(t)
	network := createTestNetworkForAddress(t, ctx, userInfo, "skip", "10.0.1.0/24")
	createTestWireGuardWithAddress(t, ctx, userInfo, network.ID, "used1", "10.0.1.1/24")

	addr, err := allocateAddressForNetwork(ctx, userInfo, network.ID, "")
	if err != nil {
		t.Fatalf("expected success, got err: %v", err)
	}
	if addr != "10.0.1.2/24" {
		t.Fatalf("expected next free address 10.0.1.2/24, got %q", addr)
	}
}

// TestAllocateAddressForNetwork_DesiredConflict desired 地址已被占用时必须明确报错，不静默
// fallback 到下一个空闲地址(spec §9.2 behavior change)。
func TestAllocateAddressForNetwork_DesiredConflict(t *testing.T) {
	ctx, userInfo := newLinkQueryTestCtx(t)
	network := createTestNetworkForAddress(t, ctx, userInfo, "conflict", "10.0.2.0/24")
	createTestWireGuardWithAddress(t, ctx, userInfo, network.ID, "used1", "10.0.2.5/24")

	addr, err := allocateAddressForNetwork(ctx, userInfo, network.ID, "10.0.2.5")
	if err == nil {
		t.Fatalf("expected conflict error for occupied desired address, got addr %q", addr)
	}
	if !strings.Contains(err.Error(), "already in use") {
		t.Fatalf("expected 'already in use' error, got: %v", err)
	}
}

// TestAllocateAddressForNetwork_DesiredFreeSucceeds 对照:desired 未被占用且在 CIDR 内时必须
// 分配成功并原样返回,防止上面的冲突修复误伤合法路径。
func TestAllocateAddressForNetwork_DesiredFreeSucceeds(t *testing.T) {
	ctx, userInfo := newLinkQueryTestCtx(t)
	network := createTestNetworkForAddress(t, ctx, userInfo, "desiredfree", "10.0.4.0/24")

	addr, err := allocateAddressForNetwork(ctx, userInfo, network.ID, "10.0.4.9")
	if err != nil {
		t.Fatalf("expected success for free desired address, got err: %v", err)
	}
	if addr != "10.0.4.9/24" {
		t.Fatalf("expected desired address 10.0.4.9/24, got %q", addr)
	}
}

// TestAllocateAddressForNetwork_DesiredCIDRFormFreeSucceeds desired 为 CIDR 形态(如
// GetNextAddress 自身返回值格式、前端提交的 local_address 格式,见 idl/types_wg.proto:35)
// 且地址空闲时必须分配成功,不能被误判为"网络耗尽"(修复前 AllocateIP 收到带掩码字符串会
// net.ParseIP 失败,被包装成 exhausted 错误)。
func TestAllocateAddressForNetwork_DesiredCIDRFormFreeSucceeds(t *testing.T) {
	ctx, userInfo := newLinkQueryTestCtx(t)
	network := createTestNetworkForAddress(t, ctx, userInfo, "cidrfree", "10.0.9.0/24")

	addr, err := allocateAddressForNetwork(ctx, userInfo, network.ID, "10.0.9.5/24")
	if err != nil {
		t.Fatalf("expected success for free CIDR-form desired address, got err: %v", err)
	}
	if addr != "10.0.9.5/24" {
		t.Fatalf("expected desired address 10.0.9.5/24, got %q", addr)
	}
}

// TestAllocateAddressForNetwork_DesiredCIDRFormConflict desired 为 CIDR 形态且已被占用时,
// 必须报明确的地址冲突错误,而不是被误判为网络耗尽错误。
func TestAllocateAddressForNetwork_DesiredCIDRFormConflict(t *testing.T) {
	ctx, userInfo := newLinkQueryTestCtx(t)
	network := createTestNetworkForAddress(t, ctx, userInfo, "cidrconflict", "10.0.10.0/24")
	createTestWireGuardWithAddress(t, ctx, userInfo, network.ID, "used1", "10.0.10.5/24")

	addr, err := allocateAddressForNetwork(ctx, userInfo, network.ID, "10.0.10.5/24")
	if err == nil {
		t.Fatalf("expected conflict error for occupied CIDR-form desired address, got addr %q", addr)
	}
	if !strings.Contains(err.Error(), "already in use") {
		t.Fatalf("expected 'already in use' conflict error, got: %v", err)
	}
	if strings.Contains(err.Error(), "exhausted") {
		t.Fatalf("expected conflict error, not exhaustion error, got: %v", err)
	}
}

// TestAllocateAddressForNetwork_CIDRExhausted /30 网络仅两个主机位,填满后必须报错，不能
// 返回越界或重复地址。
func TestAllocateAddressForNetwork_CIDRExhausted(t *testing.T) {
	ctx, userInfo := newLinkQueryTestCtx(t)
	network := createTestNetworkForAddress(t, ctx, userInfo, "exhausted", "10.0.3.0/30")
	createTestWireGuardWithAddress(t, ctx, userInfo, network.ID, "used1", "10.0.3.1/30")
	createTestWireGuardWithAddress(t, ctx, userInfo, network.ID, "used2", "10.0.3.2/30")

	addr, err := allocateAddressForNetwork(ctx, userInfo, network.ID, "")
	if err == nil {
		t.Fatalf("expected exhaustion error, got addr %q", addr)
	}
}

// TestGetNextAddress_Success 端到端覆盖 handler 层:成功路径返回带 status 与 address 的响应。
func TestGetNextAddress_Success(t *testing.T) {
	ctx, userInfo := newLinkQueryTestCtx(t)
	network := createTestNetworkForAddress(t, ctx, userInfo, "handler-ok", "10.0.5.0/24")

	resp, err := GetNextAddress(ctx, &pb.GetNextAddressRequest{NetworkId: lo.ToPtr(uint32(network.ID))})
	if err != nil {
		t.Fatalf("expected success, got err: %v", err)
	}
	if resp.GetStatus().GetCode() != pb.RespCode_RESP_CODE_SUCCESS {
		t.Fatalf("expected success status, got %+v", resp.GetStatus())
	}
	if resp.GetAddress() != "10.0.5.1/24" {
		t.Fatalf("expected 10.0.5.1/24, got %q", resp.GetAddress())
	}
}

// TestGetNextAddress_MissingNetworkID network_id 为 0 必须报错，不能穿透到分配逻辑。
func TestGetNextAddress_MissingNetworkID(t *testing.T) {
	ctx, _ := newLinkQueryTestCtx(t)

	if _, err := GetNextAddress(ctx, &pb.GetNextAddressRequest{}); err == nil {
		t.Fatal("expected error for missing network_id, got nil")
	}
}
