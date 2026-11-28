package wg

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	wgsvc "github.com/VaalaCat/frp-panel/services/wg"
	"github.com/samber/lo"
	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"
)

// newDiagnoseTestCtx 在 newLinkQueryTestCtx 之上额外注入 RouteStateCache——
// DiagnoseNetwork 走 PlanAllowedIPsWithState(与 GetNetworkTopology 同一套入口),
// 缺了这个会在 cache.WithLock 上对 nil interface 调用方法直接 panic。
func newDiagnoseTestCtx(t *testing.T) (*app.Context, models.UserInfo) {
	t.Helper()
	ctx, userInfo := newLinkQueryTestCtx(t)
	ctx.GetApp().SetRouteStateCache(wgsvc.NewRouteStateCache())
	return ctx, userInfo
}

// createTestDiagnoseNode 创建一个 managed WireGuard 节点,地址由调用方显式指定(不能复用
// createTestWireGuardForLink 的固定 "10.0.0.1/32"——多节点链路里地址必须互不相同,否则
// computeAllowedIPs 会因同一 CIDR 被分配给不同 peer 报 "duplicate allowed ip" 错误),
// 并绑定一个 UDP endpoint(buildAdjacency 要求邻接两端至少一侧有可用 endpoint 才成边)。
func createTestDiagnoseNode(t *testing.T, ctx *app.Context, userInfo models.UserInfo, networkID uint, tag, addr string) *models.WireGuard {
	t.Helper()
	priv, err := wgtypes.GeneratePrivateKey()
	if err != nil {
		t.Fatalf("generate private key: %v", err)
	}
	agentID := "c-" + tag
	if err := dao.NewMutation(ctx).CreateAgent(userInfo, &models.Agent{
		AgentID: agentID, Secret: "test-secret-" + tag,
	}); err != nil {
		t.Fatalf("create backing agent for %s: %v", tag, err)
	}
	w := &models.WireGuard{WireGuardEntity: &models.WireGuardEntity{
		Name:         "n-" + tag,
		DisplayName:  "member-" + tag,
		AgentID:      lo.ToPtr(agentID),
		MemberKind:   defs.WGMemberManaged,
		PrivateKey:   priv.String(),
		LocalAddress: addr,
		NetworkID:    networkID,
	}}
	if err := dao.NewMutation(ctx).CreateWireGuard(userInfo, w); err != nil {
		t.Fatalf("create wireguard %s: %v", tag, err)
	}
	// host 必须按 tag 区分:endpoints 表在 (host,port,type,agent_id) 上有唯一索引,
	// createTestEndpointForLink 固定用 "h-"+epType 作为 host,同一测试内多个节点复用它会
	// UNIQUE constraint 冲突。
	if err := dao.NewMutation(ctx).CreateEndpoint(userInfo, &models.EndpointEntity{
		Host: "h-" + tag, Port: 51820, Type: defs.TransportUDP, WireGuardID: &w.ID, AgentID: agentID,
	}); err != nil {
		t.Fatalf("create endpoint for %s: %v", tag, err)
	}
	return w
}

// linkChain 在相邻节点之间建立双向 active 显式链路(两个方向都要有,否则
// filterAdjacencyForSymmetricLinks 会把非对称边裁掉)。
func linkChain(t *testing.T, ctx *app.Context, userInfo models.UserInfo, networkID uint, nodes ...*models.WireGuard) {
	t.Helper()
	for i := 0; i+1 < len(nodes); i++ {
		a, b := nodes[i], nodes[i+1]
		if err := dao.NewMutation(ctx).CreateWireGuardLinks(userInfo,
			&models.WireGuardLink{WireGuardLinkEntity: &models.WireGuardLinkEntity{
				NetworkID: networkID, FromWireGuardID: a.ID, ToWireGuardID: b.ID,
				Active: true, LatencyMs: 10, UpBandwidthMbps: 100,
			}},
			&models.WireGuardLink{WireGuardLinkEntity: &models.WireGuardLinkEntity{
				NetworkID: networkID, FromWireGuardID: b.ID, ToWireGuardID: a.ID,
				Active: true, LatencyMs: 10, UpBandwidthMbps: 100,
			}},
		); err != nil {
			t.Fatalf("create link between %d and %d: %v", a.ID, b.ID, err)
		}
	}
}

// 用例1 success:3 节点链路全通,expected_path 与 fake 收到的调用顺序一致,dst 自身不下发。
func TestDiagnoseNetwork_AllHopsOk(t *testing.T) {
	ctx, userInfo := newDiagnoseTestCtx(t)
	network := createTestNetworkForAddress(t, ctx, userInfo, "diag1", "10.0.60.0/24")
	n1 := createTestDiagnoseNode(t, ctx, userInfo, network.ID, "d1a", "10.0.60.1/32")
	n2 := createTestDiagnoseNode(t, ctx, userInfo, network.ID, "d1b", "10.0.60.2/32")
	n3 := createTestDiagnoseNode(t, ctx, userInfo, network.ID, "d1c", "10.0.60.3/32")
	linkChain(t, ctx, userInfo, network.ID, n1, n2, n3)
	if err := ctx.GetApp().GetDBManager().GetDefaultDB().Model(n3).Update("private_key", n1.PrivateKey).Error; err != nil {
		t.Fatalf("make display-name public key ambiguous: %v", err)
	}

	var calledAgentIDs []string
	orig := callDiagnose
	callDiagnose = func(ctx *app.Context, agentID string, req *pb.WGDiagnoseRequest) (*pb.WGDiagnoseResponse, error) {
		calledAgentIDs = append(calledAgentIDs, agentID)
		return &pb.WGDiagnoseResponse{Results: []*pb.WGDiagnoseResult{{Kind: "ping", Ok: true}}}, nil
	}
	defer func() { callDiagnose = orig }()

	resp, err := DiagnoseNetwork(ctx, &pb.DiagnoseNetworkRequest{
		NetworkId: lo32(uint32(network.ID)), SrcWireguardId: lo32(uint32(n1.ID)), DstWireguardId: lo32(uint32(n3.ID)),
		Kinds: []string{"ping"},
	})
	if err != nil {
		t.Fatalf("expected success, got err: %v", err)
	}

	wantPath := []uint32{uint32(n1.ID), uint32(n2.ID), uint32(n3.ID)}
	if len(resp.GetExpectedPath()) != len(wantPath) {
		t.Fatalf("want path %v, got %v", wantPath, resp.GetExpectedPath())
	}
	for i, id := range wantPath {
		if resp.GetExpectedPath()[i] != id {
			t.Fatalf("want path %v, got %v", wantPath, resp.GetExpectedPath())
		}
	}

	if len(resp.GetHops()) != 2 {
		t.Fatalf("want 2 hops (dst excluded), got %d: %+v", len(resp.GetHops()), resp.GetHops())
	}
	wantNames := map[uint32]string{
		uint32(n1.ID): n1.DisplayName,
		uint32(n2.ID): n2.DisplayName,
		uint32(n3.ID): n3.DisplayName,
	}
	for id, want := range wantNames {
		if got := resp.GetWireguardDisplayNames()[id]; got != want {
			t.Fatalf("display name for WG %d: got %q want %q; map=%+v", id, got, want, resp.GetWireguardDisplayNames())
		}
	}
	for _, hop := range resp.GetHops() {
		if got, want := hop.GetWireguardDisplayName(), wantNames[hop.GetWireguardId()]; got != want {
			t.Fatalf("hop %d display name: got %q want %q", hop.GetWireguardId(), got, want)
		}
	}
	for _, h := range resp.GetHops() {
		if h.GetError() != "" {
			t.Fatalf("unexpected hop error: %s", h.GetError())
		}
		if len(h.GetResults()) != 1 || !h.GetResults()[0].GetOk() {
			t.Fatalf("expected ok result, got %+v", h.GetResults())
		}
	}
	if len(calledAgentIDs) != 2 || calledAgentIDs[0] != n1.AgentIDOrEmpty() || calledAgentIDs[1] != n2.AgentIDOrEmpty() {
		t.Fatalf("expected call order [%s %s], got %v", n1.AgentIDOrEmpty(), n2.AgentIDOrEmpty(), calledAgentIDs)
	}
}

// 用例2 中间跳下发失败:该 hop 的 Error 被填充,后续跳仍然被尝试(不中断编排)。
func TestDiagnoseNetwork_MidHopFailureContinues(t *testing.T) {
	ctx, userInfo := newDiagnoseTestCtx(t)
	network := createTestNetworkForAddress(t, ctx, userInfo, "diag2", "10.0.61.0/24")
	n1 := createTestDiagnoseNode(t, ctx, userInfo, network.ID, "d2a", "10.0.61.1/32")
	n2 := createTestDiagnoseNode(t, ctx, userInfo, network.ID, "d2b", "10.0.61.2/32")
	n3 := createTestDiagnoseNode(t, ctx, userInfo, network.ID, "d2c", "10.0.61.3/32")
	linkChain(t, ctx, userInfo, network.ID, n1, n2, n3)

	orig := callDiagnose
	callDiagnose = func(ctx *app.Context, agentID string, req *pb.WGDiagnoseRequest) (*pb.WGDiagnoseResponse, error) {
		if agentID == n2.AgentIDOrEmpty() {
			return nil, errors.New("agent offline")
		}
		return &pb.WGDiagnoseResponse{Results: []*pb.WGDiagnoseResult{{Kind: "ping", Ok: true}}}, nil
	}
	defer func() { callDiagnose = orig }()

	resp, err := DiagnoseNetwork(ctx, &pb.DiagnoseNetworkRequest{
		NetworkId: lo32(uint32(network.ID)), SrcWireguardId: lo32(uint32(n1.ID)), DstWireguardId: lo32(uint32(n3.ID)),
		Kinds: []string{"ping"},
	})
	if err != nil {
		t.Fatalf("expected success (per-hop errors must not fail the whole call), got err: %v", err)
	}
	if len(resp.GetHops()) != 2 {
		t.Fatalf("want 2 hops, got %d: %+v", len(resp.GetHops()), resp.GetHops())
	}
	if resp.GetHops()[0].GetError() != "" {
		t.Fatalf("expected hop 1 (n1) ok, got error: %s", resp.GetHops()[0].GetError())
	}
	if !strings.Contains(resp.GetHops()[1].GetError(), "agent offline") {
		t.Fatalf("expected hop 2 (n2) error to mention 'agent offline', got: %q", resp.GetHops()[1].GetError())
	}
}

func TestDiagnoseNetwork_SameAgentMembersUseWireGuardDisplayNamesWithoutTenantLeak(t *testing.T) {
	ctx, userInfo := newDiagnoseTestCtx(t)
	network := createTestNetworkForAddress(t, ctx, userInfo, "diag-labels", "10.0.65.0/24")
	agentID := "diag-shared-agent"
	if err := dao.NewMutation(ctx).CreateAgent(userInfo, &models.Agent{AgentID: agentID, Secret: "secret"}); err != nil {
		t.Fatalf("create shared agent: %v", err)
	}
	first := createRuntimeMember(t, ctx, userInfo, network.ID, agentID, "wg0", "shared first", "10.0.65.1/32")
	second := createRuntimeMember(t, ctx, userInfo, network.ID, agentID, "wg1", "shared second", "10.0.65.2/32")
	for i, member := range []*models.WireGuard{first, second} {
		if err := dao.NewMutation(ctx).CreateEndpoint(userInfo, &models.EndpointEntity{
			Host: "diag-shared-" + member.Name, Port: uint32(51820 + i), Type: defs.TransportUDP,
			WireGuardID: &member.ID, AgentID: agentID,
		}); err != nil {
			t.Fatalf("create endpoint: %v", err)
		}
	}
	linkChain(t, ctx, userInfo, network.ID, first, second)

	foreign := testWireGuardWithDisplayName(t, 0, "foreign-agent", "foreign secret")
	foreign.NetworkID = network.ID
	foreign.UserId = 2
	foreign.TenantId = 2
	foreign.Name = "foreign-wg"
	foreign.LocalAddress = "10.0.65.99/32"
	foreign.ListenPort = 51999
	foreign.WsListenPort = 52999
	if err := ctx.GetApp().GetDBManager().GetDefaultDB().Create(foreign).Error; err != nil {
		t.Fatalf("seed foreign member: %v", err)
	}

	original := callDiagnose
	callDiagnose = func(_ *app.Context, _ string, _ *pb.WGDiagnoseRequest) (*pb.WGDiagnoseResponse, error) {
		return &pb.WGDiagnoseResponse{}, nil
	}
	defer func() { callDiagnose = original }()

	resp, err := DiagnoseNetwork(ctx, &pb.DiagnoseNetworkRequest{
		NetworkId: lo32(uint32(network.ID)), SrcWireguardId: lo32(uint32(first.ID)), DstWireguardId: lo32(uint32(second.ID)),
	})
	if err != nil {
		t.Fatalf("diagnose: %v", err)
	}
	if resp.GetWireguardDisplayNames()[uint32(first.ID)] != "shared first" || resp.GetWireguardDisplayNames()[uint32(second.ID)] != "shared second" {
		t.Fatalf("same-agent WG names were mixed: %+v", resp.GetWireguardDisplayNames())
	}
	if _, ok := resp.GetWireguardDisplayNames()[uint32(foreign.ID)]; ok {
		t.Fatalf("foreign member leaked into display names: %+v", resp.GetWireguardDisplayNames())
	}
}

func TestDiagnoseNetwork_BadDisplayKeyKeepsCachedPathAndIDNames(t *testing.T) {
	ctx, userInfo := newDiagnoseTestCtx(t)
	network := createTestNetworkForAddress(t, ctx, userInfo, "diag-bad-key", "10.0.66.0/24")
	src := createTestDiagnoseNode(t, ctx, userInfo, network.ID, "bad-key-src", "10.0.66.1/32")
	dst := createTestDiagnoseNode(t, ctx, userInfo, network.ID, "bad-key-dst", "10.0.66.2/32")
	linkChain(t, ctx, userInfo, network.ID, src, dst)

	original := callDiagnose
	callDiagnose = func(_ *app.Context, _ string, _ *pb.WGDiagnoseRequest) (*pb.WGDiagnoseResponse, error) {
		return &pb.WGDiagnoseResponse{}, nil
	}
	defer func() { callDiagnose = original }()
	req := &pb.DiagnoseNetworkRequest{
		NetworkId: lo32(uint32(network.ID)), SrcWireguardId: lo32(uint32(src.ID)), DstWireguardId: lo32(uint32(dst.ID)),
	}
	if _, err := DiagnoseNetwork(ctx, req); err != nil {
		t.Fatalf("prime valid route plan: %v", err)
	}
	if err := ctx.GetApp().GetDBManager().GetDefaultDB().Model(dst).Update("public_key", "malformed-public-key").Error; err != nil {
		t.Fatalf("set malformed display key: %v", err)
	}

	resp, err := DiagnoseNetwork(ctx, req)
	if err != nil {
		t.Fatalf("display-key failure must not fail cached diagnostics: %v", err)
	}
	wantPath := []uint32{uint32(src.ID), uint32(dst.ID)}
	if len(resp.GetExpectedPath()) != len(wantPath) || resp.GetExpectedPath()[0] != wantPath[0] || resp.GetExpectedPath()[1] != wantPath[1] {
		t.Fatalf("unexpected path: got %v want %v", resp.GetExpectedPath(), wantPath)
	}
	if resp.GetWireguardDisplayNames()[uint32(src.ID)] != src.DisplayName || resp.GetWireguardDisplayNames()[uint32(dst.ID)] != dst.DisplayName {
		t.Fatalf("ID display names must survive bad public key: %+v", resp.GetWireguardDisplayNames())
	}
	if len(resp.GetHops()) != 1 || resp.GetHops()[0].GetWireguardDisplayName() != src.DisplayName {
		t.Fatalf("unexpected hop labels: %+v", resp.GetHops())
	}
}

// 用例3 目标为 external:external 不收诊断下发(fake 断言未被以其 AgentID 调用),
// 路径最后一个 managed 跳(接入点)收到的 target 是 external 的虚拟 IP。
func TestDiagnoseNetwork_ExternalDestNotDispatched(t *testing.T) {
	ctx, userInfo := newDiagnoseTestCtx(t)
	network := createTestNetworkForAddress(t, ctx, userInfo, "diag3", "10.0.62.0/24")
	ap := createTestAccessPoint(t, ctx, userInfo, network.ID, "diag3ap", defs.TransportUDP)
	src := createTestDiagnoseNode(t, ctx, userInfo, network.ID, "diag3src", "10.0.62.2/32")
	linkChain(t, ctx, userInfo, network.ID, src, ap)

	createResp, err := CreateWireGuard(ctx, newExternalCreateReq(uint32(network.ID), uint32(ap.ID), "diag3ext"))
	if err != nil {
		t.Fatalf("create external device failed: %v", err)
	}
	extID := uint(createResp.GetWireguardConfig().GetId())
	extDev, err := dao.NewQuery(ctx).GetWireGuardByID(userInfo, extID)
	if err != nil {
		t.Fatalf("reload external device: %v", err)
	}
	extIP, _, err := models.ParseIPOrCIDRWithNetip(extDev.LocalAddress)
	if err != nil {
		t.Fatalf("parse external local address: %v", err)
	}

	var calledAgentIDs []string
	var calledTargets []string
	orig := callDiagnose
	callDiagnose = func(ctx *app.Context, agentID string, req *pb.WGDiagnoseRequest) (*pb.WGDiagnoseResponse, error) {
		calledAgentIDs = append(calledAgentIDs, agentID)
		calledTargets = append(calledTargets, req.GetTargetVirtualIp())
		return &pb.WGDiagnoseResponse{Results: []*pb.WGDiagnoseResult{{Kind: "ping", Ok: true}}}, nil
	}
	defer func() { callDiagnose = orig }()

	resp, err := DiagnoseNetwork(ctx, &pb.DiagnoseNetworkRequest{
		NetworkId: lo32(uint32(network.ID)), SrcWireguardId: lo32(uint32(src.ID)), DstWireguardId: lo32(uint32(extID)),
		Kinds: []string{"ping"},
	})
	if err != nil {
		t.Fatalf("expected success, got err: %v", err)
	}

	wantPath := []uint32{uint32(src.ID), uint32(ap.ID), uint32(extID)}
	if len(resp.GetExpectedPath()) != len(wantPath) {
		t.Fatalf("want path %v, got %v", wantPath, resp.GetExpectedPath())
	}
	for i, id := range wantPath {
		if resp.GetExpectedPath()[i] != id {
			t.Fatalf("want path %v, got %v", wantPath, resp.GetExpectedPath())
		}
	}

	if len(resp.GetHops()) != 2 {
		t.Fatalf("want 2 hops (external dst excluded), got %d: %+v", len(resp.GetHops()), resp.GetHops())
	}
	for _, id := range wantPath {
		if _, ok := resp.GetWireguardDisplayNames()[id]; !ok {
			t.Fatalf("expected external path WG %d in current display-name map: %+v", id, resp.GetWireguardDisplayNames())
		}
	}
	for _, hop := range resp.GetHops() {
		if hop.GetWireguardDisplayName() == "" {
			t.Fatalf("managed hop %d must have a display name", hop.GetWireguardId())
		}
	}
	for _, id := range calledAgentIDs {
		if id == extDev.AgentIDOrEmpty() {
			t.Fatalf("external member must not receive a diagnose dispatch, got call to %s", id)
		}
	}
	if len(calledTargets) == 0 || calledTargets[len(calledTargets)-1] != extIP.String() {
		t.Fatalf("expected last managed hop's target to be external virtual ip %s, got %v", extIP.String(), calledTargets)
	}
}

// 用例4 failure:src 为 external → 直接报错,不做任何下发。
func TestDiagnoseNetwork_ExternalSrcRejected(t *testing.T) {
	ctx, userInfo := newDiagnoseTestCtx(t)
	network := createTestNetworkForAddress(t, ctx, userInfo, "diag4", "10.0.63.0/24")
	ap := createTestAccessPoint(t, ctx, userInfo, network.ID, "diag4ap", defs.TransportUDP)
	dst := createTestDiagnoseNode(t, ctx, userInfo, network.ID, "diag4dst", "10.0.63.2/32")
	linkChain(t, ctx, userInfo, network.ID, ap, dst)

	createResp, err := CreateWireGuard(ctx, newExternalCreateReq(uint32(network.ID), uint32(ap.ID), "diag4ext"))
	if err != nil {
		t.Fatalf("create external device failed: %v", err)
	}
	extID := uint32(createResp.GetWireguardConfig().GetId())

	_, err = DiagnoseNetwork(ctx, &pb.DiagnoseNetworkRequest{
		NetworkId: lo32(uint32(network.ID)), SrcWireguardId: lo32(extID), DstWireguardId: lo32(uint32(dst.ID)),
		Kinds: []string{"ping"},
	})
	if err == nil {
		t.Fatal("expected error for external source")
	}
	if !strings.Contains(err.Error(), "external member cannot run diagnostics") {
		t.Fatalf("expected error to mention 'external member cannot run diagnostics', got: %v", err)
	}
}

// 用例5 boundary:单跳下发超时——callDiagnoseWithTimeout 必须在 diagnoseTimeout 后就绪返回,
// 不等 fake 真正睡完;该 hop 的 Error 记录超时原因,整体调用仍然成功返回。
// diagnoseTimeout 缩短到 100ms 控制测试时长(fake sleep 500ms 远超它,验证兜底确实生效而不是
// 凑巧提前返回)。
func TestDiagnoseNetwork_HopTimeoutFallsBack(t *testing.T) {
	ctx, userInfo := newDiagnoseTestCtx(t)
	network := createTestNetworkForAddress(t, ctx, userInfo, "diag5", "10.0.64.0/24")
	n1 := createTestDiagnoseNode(t, ctx, userInfo, network.ID, "d5a", "10.0.64.1/32")
	n2 := createTestDiagnoseNode(t, ctx, userInfo, network.ID, "d5b", "10.0.64.2/32")
	linkChain(t, ctx, userInfo, network.ID, n1, n2)

	origTimeout := diagnoseTimeout
	diagnoseTimeout = 100 * time.Millisecond
	defer func() { diagnoseTimeout = origTimeout }()

	orig := callDiagnose
	callDiagnose = func(ctx *app.Context, agentID string, req *pb.WGDiagnoseRequest) (*pb.WGDiagnoseResponse, error) {
		time.Sleep(500 * time.Millisecond)
		return &pb.WGDiagnoseResponse{Results: []*pb.WGDiagnoseResult{{Kind: "ping", Ok: true}}}, nil
	}
	defer func() { callDiagnose = orig }()

	start := time.Now()
	resp, err := DiagnoseNetwork(ctx, &pb.DiagnoseNetworkRequest{
		NetworkId: lo32(uint32(network.ID)), SrcWireguardId: lo32(uint32(n1.ID)), DstWireguardId: lo32(uint32(n2.ID)),
		Kinds: []string{"ping"},
	})
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("expected success (a single hop timeout must not fail the whole call), got err: %v", err)
	}
	if elapsed >= 400*time.Millisecond {
		t.Fatalf("expected orchestration to return promptly after the injected timeout (100ms), took %s", elapsed)
	}
	if len(resp.GetHops()) != 1 {
		t.Fatalf("want 1 hop, got %d: %+v", len(resp.GetHops()), resp.GetHops())
	}
	if !strings.Contains(resp.GetHops()[0].GetError(), "timed out") {
		t.Fatalf("expected hop error to mention timeout, got: %q", resp.GetHops()[0].GetError())
	}
}
