package wg

import (
	"testing"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/samber/lo"
)

// TestDeleteNetwork_TeardownEmittedPerManagedMember 锁定 D-net:级联删除网络前,每个 managed
// 成员各收到一次 teardown 事件,external 跳过(无 client)。本 task 所在 Phase 2 不开 pragma,
// 这里只验证事件确实按预期集合发出;成员行随 CASCADE 消失的验证留给 Task 15(pragma on)。
func TestDeleteNetwork_TeardownEmittedPerManagedMember(t *testing.T) {
	ctx, userInfo := newLinkQueryTestCtx(t)
	network := createTestNetworkForAddress(t, ctx, userInfo, "teardown1", "10.0.48.0/24")
	m1 := createTestWireGuardForLink(t, ctx, userInfo, "", network.ID, "teardown1-m1")
	m2 := createTestWireGuardForLink(t, ctx, userInfo, "", network.ID, "teardown1-m2")
	ap := createTestAccessPoint(t, ctx, userInfo, network.ID, "teardown1-ap", defs.TransportUDP)
	if _, err := CreateWireGuard(ctx, newExternalCreateReq(uint32(network.ID), uint32(ap.ID), "teardown1-ext")); err != nil {
		t.Fatalf("create external device failed: %v", err)
	}

	var calledAgentIDs []string
	orig := networkTeardownSender
	networkTeardownSender = func(ctx *app.Context, agentID, interfaceName string) error {
		calledAgentIDs = append(calledAgentIDs, agentID)
		return nil
	}
	defer func() { networkTeardownSender = orig }()

	if _, err := DeleteNetwork(ctx, &pb.DeleteNetworkRequest{Id: lo.ToPtr(uint32(network.ID))}); err != nil {
		t.Fatalf("delete network failed: %v", err)
	}

	wantAgentIDs := map[string]bool{m1.AgentIDOrEmpty(): true, m2.AgentIDOrEmpty(): true, ap.AgentIDOrEmpty(): true}
	if len(calledAgentIDs) != 3 {
		t.Fatalf("expected teardown to be sent to exactly the 3 managed members (m1, m2, ap), got %v", calledAgentIDs)
	}
	for _, cid := range calledAgentIDs {
		if !wantAgentIDs[cid] {
			t.Fatalf("unexpected teardown target %q, want one of %v", cid, wantAgentIDs)
		}
	}

	// network 行本身必须被删除;external 无 client,理应不出现在 calledAgentIDs 里
	// (上面的计数 3 已经隐含这一点:如果 external 也被通知,长度会是 4)。
	if _, err := dao.NewQuery(ctx).GetNetworkByID(userInfo, network.ID); err == nil {
		t.Fatal("expected network row to be deleted")
	}
}
