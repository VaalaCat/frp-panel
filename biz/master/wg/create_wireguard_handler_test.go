package wg

import (
	"errors"
	"strings"
	"testing"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/samber/lo"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
)

func TestNormalizeWireGuardDisplayName(t *testing.T) {
	tests := []struct {
		name, kind, agentID, requested, want, wantErr string
	}{
		{name: "managed defaults to agent id", kind: defs.WGMemberManaged, agentID: "agent-a", want: "agent-a"},
		{name: "managed trims custom name", kind: defs.WGMemberManaged, agentID: "agent-a", requested: "  edge a  ", want: "edge a"},
		{name: "managed whitespace falls back", kind: defs.WGMemberManaged, agentID: "agent-a", requested: " \t ", want: "agent-a"},
		{name: "external requires a name", kind: defs.WGMemberExternal, requested: " \n ", wantErr: "wireguard display name is required"},
		{name: "255 runes accepted", kind: defs.WGMemberManaged, agentID: "agent-a", requested: strings.Repeat("界", 255), want: strings.Repeat("界", 255)},
		{name: "256 runes rejected", kind: defs.WGMemberManaged, agentID: "agent-a", requested: strings.Repeat("界", 256), wantErr: "must not exceed 255 characters"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := normalizeWireGuardDisplayName(tt.kind, tt.agentID, tt.requested)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("expected %q error, got %v", tt.wantErr, err)
				}
				return
			}
			if err != nil || got != tt.want {
				t.Fatalf("got (%q, %v), want (%q, nil)", got, err, tt.want)
			}
		})
	}
}

func createOwnedManagedAgent(t *testing.T, ctx *app.Context, userInfo models.UserInfo, agentID string) {
	t.Helper()
	if err := dao.NewMutation(ctx).CreateAgent(userInfo, &models.Agent{AgentID: agentID, Secret: "secret-" + agentID}); err != nil {
		t.Fatalf("create agent %s: %v", agentID, err)
	}
}

func TestCreateWireGuard_DisplayNameAndPersistedResponse(t *testing.T) {
	tests := []struct{ name, requested, want string }{
		{name: "default", want: "managed-default"},
		{name: "trim custom", requested: "  office edge  ", want: "office edge"},
		{name: "whitespace fallback", requested: " \t ", want: "managed-whitespace fallback"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, userInfo := newLinkQueryTestCtx(t)
			network := createTestNetworkForAddress(t, ctx, userInfo, "managed-display-"+tt.name, "10.0.52.0/24")
			agentID := "managed-" + tt.name
			createOwnedManagedAgent(t, ctx, userInfo, agentID)
			resp, err := CreateWireGuard(ctx, &pb.CreateWireGuardRequest{WireguardConfig: &pb.WireGuardConfig{
				AgentId: agentID, InterfaceName: "wg0", DisplayName: tt.requested, NetworkId: uint32(network.ID), MemberKind: defs.WGMemberManaged,
			}})
			if err != nil {
				t.Fatalf("create: %v", err)
			}
			created := resp.GetWireguardConfig()
			if created.GetId() == 0 || created.GetDisplayName() != tt.want || created.GetLocalAddress() != "10.0.52.1/24" {
				t.Fatalf("unexpected persisted response: %+v", created)
			}
			reloaded, err := dao.NewQuery(ctx).GetWireGuardByID(userInfo, uint(created.GetId()))
			if err != nil || reloaded.DisplayName != tt.want || reloaded.LocalAddress != created.GetLocalAddress() {
				t.Fatalf("reload got member=%+v err=%v", reloaded, err)
			}
		})
	}
}

func TestCreateWireGuard_DisplayNameConflictIsNetworkScoped(t *testing.T) {
	ctx, userInfo := newLinkQueryTestCtx(t)
	firstNetwork := createTestNetworkForAddress(t, ctx, userInfo, "managed-conflict-a", "10.0.53.0/24")
	if err := dao.NewMutation(ctx).CreateNetwork(userInfo, &models.NetworkEntity{Name: "managed-conflict-b", CIDR: "10.0.54.0/24"}); err != nil {
		t.Fatalf("create second network: %v", err)
	}
	networks, err := dao.NewQuery(ctx).ListNetworks(userInfo, 1, 10, nil)
	if err != nil {
		t.Fatalf("list networks: %v", err)
	}
	var secondNetworkID uint
	for _, network := range networks {
		if network.ID != firstNetwork.ID {
			secondNetworkID = network.ID
		}
	}
	create := func(agentID string, networkID uint) error {
		createOwnedManagedAgent(t, ctx, userInfo, agentID)
		_, err := CreateWireGuard(ctx, &pb.CreateWireGuardRequest{WireguardConfig: &pb.WireGuardConfig{
			AgentId: agentID, InterfaceName: "wg0", DisplayName: "shared", NetworkId: uint32(networkID), MemberKind: defs.WGMemberManaged,
		}})
		return err
	}
	if err := create("managed-conflict-a", firstNetwork.ID); err != nil {
		t.Fatalf("first create: %v", err)
	}
	if err := create("managed-conflict-b", firstNetwork.ID); err == nil || !strings.Contains(err.Error(), "already contains member") {
		t.Fatalf("expected readable duplicate error, got %v", err)
	}
	if err := create("managed-conflict-c", secondNetworkID); err != nil {
		t.Fatalf("same name in different network: %v", err)
	}
}

// TestUniqueIndex_PerAgentNameAndNullDistinctAgentPort 锁定三个断言点:
//  1. name 唯一性是 per-agent 的——同一个 network 里,不同 agent 各自把接口叫同一个名字
//     (wg0)必须被接受;name 是宿主机本地设备名,不是网络级标签。
//  2. (agent_id, listen_port) 对两条 external 行(NULL agent_id、listen_port 均为 0)
//     NULL-distinct 生效,互不冲突。
//  3. 两条 managed 行 (agent_id, listen_port) 相同则冲突。
func TestUniqueIndex_PerAgentNameAndNullDistinctAgentPort(t *testing.T) {
	ctx, userInfo := newLinkQueryTestCtx(t)
	network := createTestNetworkForAddress(t, ctx, userInfo, "idx1", "10.0.42.0/24")

	// 接口名只在同一 Agent 内唯一；不同 Agent 可以各自使用相同接口名。
	for _, agentID := range []string{"idx1-c1", "idx1-c2"} {
		if err := dao.NewMutation(ctx).CreateAgent(userInfo, &models.Agent{
			AgentID: agentID, Secret: "test-secret-" + agentID,
		}); err != nil {
			t.Fatalf("create backing agent %s: %v", agentID, err)
		}
	}
	req1 := &pb.CreateWireGuardRequest{WireguardConfig: &pb.WireGuardConfig{
		InterfaceName: "idx1-dup", AgentId: "idx1-c1", NetworkId: uint32(network.ID),
		LocalAddress: "10.0.42.1/32", PrivateKey: "irrelevant-but-nonempty",
	}}
	if _, err := CreateWireGuard(ctx, req1); err != nil {
		t.Fatalf("first create failed: %v", err)
	}
	req2 := &pb.CreateWireGuardRequest{WireguardConfig: &pb.WireGuardConfig{
		InterfaceName: "idx1-dup", AgentId: "idx1-c2", NetworkId: uint32(network.ID),
		LocalAddress: "10.0.42.2/32", PrivateKey: "irrelevant-but-nonempty",
	}}
	if _, err := CreateWireGuard(ctx, req2); err != nil {
		t.Fatalf("two agents in one network must both be able to use the same interface name: %v", err)
	}

	// 2) 两条 external(NULL agent_id, listen_port 0)必须共存。
	ap := createTestAccessPoint(t, ctx, userInfo, network.ID, "idx1ap", defs.TransportUDP)
	if _, err := CreateWireGuard(ctx, newExternalCreateReq(uint32(network.ID), uint32(ap.ID), "idx1ext1")); err != nil {
		t.Fatalf("first external device create failed: %v", err)
	}
	if _, err := CreateWireGuard(ctx, newExternalCreateReq(uint32(network.ID), uint32(ap.ID), "idx1ext2")); err != nil {
		t.Fatalf("second external device (NULL agent_id, port 0) must not collide with the first: %v", err)
	}

	// 3) 两条 managed 行相同 (agent_id, listen_port) 冲突。两条请求共用同一个 agent_id,
	// 只需要建一条 agent 行。
	if err := dao.NewMutation(ctx).CreateAgent(userInfo, &models.Agent{
		AgentID: "idx1-shared-agent", Secret: "test-secret-idx1-shared-agent",
	}); err != nil {
		t.Fatalf("create backing agent for shared agent id: %v", err)
	}
	sameAgentReq1 := &pb.CreateWireGuardRequest{WireguardConfig: &pb.WireGuardConfig{
		InterfaceName: "idx1-p1", AgentId: "idx1-shared-agent", NetworkId: uint32(network.ID),
		LocalAddress: "10.0.42.10/32", PrivateKey: "irrelevant-but-nonempty", ListenPort: 51999,
	}}
	if _, err := CreateWireGuard(ctx, sameAgentReq1); err != nil {
		t.Fatalf("first managed member create failed: %v", err)
	}
	sameAgentReq2 := &pb.CreateWireGuardRequest{WireguardConfig: &pb.WireGuardConfig{
		InterfaceName: "idx1-p2", AgentId: "idx1-shared-agent", NetworkId: uint32(network.ID),
		LocalAddress: "10.0.42.11/32", PrivateKey: "irrelevant-but-nonempty", ListenPort: 51999,
	}}
	if _, err := CreateWireGuard(ctx, sameAgentReq2); err == nil {
		t.Fatal("expected same (agent_id, listen_port) to conflict")
	}
}

// managed 成员只能绑定当前用户和租户名下的 Agent。
func TestCreateWireGuard_RejectsForeignAgentID(t *testing.T) {
	ctx, userInfo := newPragmaOnTestCtx(t)
	db := ctx.GetApp().GetDBManager().GetDefaultDB()

	network := createTestNetworkForAddress(t, ctx, userInfo, "owner1", "10.0.0.0/24")

	for _, owner := range []*models.Agent{
		{AgentID: "other-user", OwnerUserID: 2, TenantID: 1, Secret: "s"},
		{AgentID: "other-tenant", OwnerUserID: 1, TenantID: 2, Secret: "s"},
	} {
		t.Run(owner.AgentID, func(t *testing.T) {
			// 直接写入外部归属，避免 CreateAgent 将归属改成当前用户。
			require.NoError(t, db.Create(owner).Error)
			_, err := CreateWireGuard(ctx, &pb.CreateWireGuardRequest{WireguardConfig: &pb.WireGuardConfig{
				AgentId: owner.AgentID, MemberKind: defs.WGMemberManaged,
				InterfaceName: "frpp0", LocalAddress: "10.0.0.2/24", NetworkId: uint32(network.ID),
			}})
			require.Error(t, err)
		})
	}
}

// TestCreateWireGuard_AcceptsOwnAgentID 是上面 reject 用例的对照组:绑到自己名下的
// agent_id 必须放行,证明校验没有误伤合法请求。
func TestCreateWireGuard_AcceptsOwnAgentID(t *testing.T) {
	ctx, userInfo := newPragmaOnTestCtx(t)

	if err := dao.NewMutation(ctx).CreateAgent(userInfo, &models.Agent{
		AgentID: "owner1-c1", Secret: "test-secret",
	}); err != nil {
		t.Fatalf("create backing agent failed: %v", err)
	}
	network := createTestNetworkForAddress(t, ctx, userInfo, "owner2", "10.0.1.0/24")

	_, err := CreateWireGuard(ctx, &pb.CreateWireGuardRequest{WireguardConfig: &pb.WireGuardConfig{
		AgentId: "owner1-c1", MemberKind: defs.WGMemberManaged,
		InterfaceName: "frpp0", LocalAddress: "10.0.1.2/24", NetworkId: uint32(network.ID),
	}})
	if err != nil {
		t.Fatalf("expected create with own agent_id to succeed, got err=%v", err)
	}
}

// TestUpdateWireGuard_RejectsForeignAgentID 锁定 IDOR#2:managed 成员 update 把
// agent_id 改到别人名下必须被拒——否则能把成员归属"过户"给受害者,间接把 WG 配置推给对方。
func TestUpdateWireGuard_RejectsForeignAgentID(t *testing.T) {
	ctx, userInfo := newPragmaOnTestCtx(t)
	db := ctx.GetApp().GetDBManager().GetDefaultDB()

	network := createTestNetworkForAddress(t, ctx, userInfo, "owner3", "10.0.2.0/24")
	member := createTestWireGuardForLink(t, ctx, userInfo, "", network.ID, "owner3-m")

	for _, owner := range []*models.Agent{
		{AgentID: "other-user", OwnerUserID: 2, TenantID: 1, Secret: "s"},
		{AgentID: "other-tenant", OwnerUserID: 1, TenantID: 2, Secret: "s"},
	} {
		t.Run(owner.AgentID, func(t *testing.T) {
			require.NoError(t, db.Create(owner).Error)
			cfg := member.ToPB()
			cfg.AgentId = owner.AgentID
			_, err := UpdateWireGuard(ctx, &pb.UpdateWireGuardRequest{WireguardConfig: cfg})
			require.Error(t, err)
		})
	}
}

func TestWireGuardAgentRPCOwnership(t *testing.T) {
	ctx, userInfo := newPragmaOnTestCtx(t)
	network := createTestNetworkForAddress(t, ctx, userInfo, "rpc", "10.241.0.0/24")
	first := createTestWireGuardForLink(t, ctx, userInfo, "", network.ID, "rpc-a")
	second := createTestWireGuardForLink(t, ctx, userInfo, "", network.ID, "rpc-b")
	db := ctx.GetApp().GetDBManager().GetDefaultDB()
	require.NoError(t, db.Model(second).Update("name", first.Name).Error)
	owner, err := dao.NewQuery(ctx).GetAgent(userInfo, first.AgentIDOrEmpty())
	require.NoError(t, err)
	base := &pb.AgentBase{AgentId: owner.AgentID, Secret: owner.Secret}

	_, err = ListAgentWireGuards(ctx, &pb.ListAgentWireGuardsRequest{Base: &pb.AgentBase{AgentId: owner.AgentID, Secret: "wrong"}})
	require.Error(t, err)
	listed, err := ListAgentWireGuards(ctx, &pb.ListAgentWireGuardsRequest{Base: base})
	require.NoError(t, err)
	require.Len(t, listed.GetWireguardConfigs(), 1)
	require.EqualValues(t, first.ID, listed.GetWireguardConfigs()[0].GetId())

	createTestEndpointForLink(t, ctx, userInfo, first.ID, defs.TransportUDP)
	external, err := CreateWireGuard(ctx, newExternalCreateReq(uint32(network.ID), uint32(first.ID), "rpc-external"))
	require.NoError(t, err)
	listed, err = ListAgentWireGuards(ctx, &pb.ListAgentWireGuardsRequest{Base: base})
	require.NoError(t, err)
	require.Len(t, listed.GetWireguardConfigs(), 1)
	var externalPeer *pb.WireGuardPeerConfig
	for _, peer := range listed.GetWireguardConfigs()[0].GetPeers() {
		if peer.GetId() == external.GetWireguardConfig().GetId() {
			externalPeer = peer
		}
	}
	require.NotNil(t, externalPeer)
	require.Empty(t, externalPeer.GetAgentId())
	report := &pb.ReportWireGuardRuntimeInfoReq{Base: base, InterfaceName: proto.String(first.Name), RuntimeInfo: &pb.WGDeviceRuntimeInfo{
		AgentId: owner.AgentID, InterfaceName: first.Name, VirtualIp: "10.241.0.1",
	}}
	_, err = ReportWireGuardRuntimeInfo(ctx, report)
	require.NoError(t, err)
	cache := ctx.GetApp().GetNetworkTopologyCache()
	_, found := cache.GetRuntimeInfo(first.ID)
	require.True(t, found)
	_, found = cache.GetRuntimeInfo(second.ID)
	require.False(t, found)

	// 同一 Agent ID 也不能越过资源的用户与租户归属。
	for _, column := range []string{"user_id", "tenant_id"} {
		require.NoError(t, db.Model(first).Update(column, 9).Error)
		_, err = ListAgentWireGuards(ctx, &pb.ListAgentWireGuardsRequest{Base: base})
		require.Error(t, err)
		_, err = ReportWireGuardRuntimeInfo(ctx, report)
		require.Error(t, err)
		require.NoError(t, db.Model(first).Update(column, 1).Error)
	}

	require.NoError(t, db.Model(owner).Update("desired_state", pb.AgentDesiredState_AGENT_DESIRED_STATE_STOPPED).Error)
	listed, err = ListAgentWireGuards(ctx, &pb.ListAgentWireGuardsRequest{Base: base})
	require.NoError(t, err)
	require.NotEqual(t, pb.RespCode_RESP_CODE_SUCCESS, listed.GetStatus().GetCode())
	require.Empty(t, listed.GetWireguardConfigs())
	require.NoError(t, db.Model(owner).Update("desired_state", pb.AgentDesiredState_AGENT_DESIRED_STATE_RUNNING).Error)

	require.NoError(t, dao.NewMutation(ctx).CreateAgent(userInfo, &models.Agent{AgentID: "moved-to", Secret: "s"}))
	require.NoError(t, db.Model(first).Update("agent_id", "moved-to").Error)
	_, err = ReportWireGuardRuntimeInfo(ctx, report)
	require.Error(t, err)
	listed, err = ListAgentWireGuards(ctx, &pb.ListAgentWireGuardsRequest{Base: base})
	require.NoError(t, err)
	require.Empty(t, listed.GetWireguardConfigs())
	require.NoError(t, dao.NewMutation(ctx).DeleteWireGuard(userInfo, uint(external.GetWireguardConfig().GetId())))
	require.NoError(t, dao.NewMutation(ctx).DeleteWireGuard(userInfo, first.ID))
	_, err = ReportWireGuardRuntimeInfo(ctx, report)
	require.Error(t, err)
	listed, err = ListAgentWireGuards(ctx, &pb.ListAgentWireGuardsRequest{Base: base})
	require.NoError(t, err)
	require.Empty(t, listed.GetWireguardConfigs())
}

// WS 端口为 0 时默认等于 UDP 端口；同一节点上 UDP 端口或实际 WS 端口重复时返回 ErrWireGuardPortInUse，
// 而不是唯一索引的 SQL 原文。旧数据里 ws_listen_port 为 0 的记录实际占用的是它的 listen_port。
func TestCreateWireGuard_WSPortFollowsUDPPortAndRejectsConflicts(t *testing.T) {
	ctx, userInfo := newLinkQueryTestCtx(t)
	network := createTestNetworkForAddress(t, ctx, userInfo, "ws-port", "10.0.60.0/24")
	const agentID = "ws-port-agent"
	createOwnedManagedAgent(t, ctx, userInfo, agentID)

	create := func(name string, listen, ws uint32) (*pb.WireGuardConfig, error) {
		resp, err := CreateWireGuard(ctx, &pb.CreateWireGuardRequest{WireguardConfig: &pb.WireGuardConfig{
			AgentId: agentID, InterfaceName: name, DisplayName: name, NetworkId: uint32(network.ID),
			MemberKind: defs.WGMemberManaged, ListenPort: listen, WsListenPort: ws,
		}})
		return resp.GetWireguardConfig(), err
	}
	reload := func(id uint32) *models.WireGuard {
		t.Helper()
		got, err := dao.NewQuery(ctx).GetWireGuardByID(userInfo, uint(id))
		require.NoError(t, err)
		return got
	}

	wg0, err := create("wg0", 51820, 0)
	require.NoError(t, err)
	require.Equal(t, uint32(51820), wg0.GetWsListenPort())
	require.Equal(t, uint32(51820), reload(wg0.GetId()).WsListenPort)

	wg1, err := create("wg1", 51822, 0)
	require.NoError(t, err)
	require.Equal(t, uint32(51822), wg1.GetWsListenPort())
	require.Equal(t, uint32(51822), reload(wg1.GetId()).WsListenPort)

	_, err = create("ws-taken", 51823, 51820)
	require.True(t, errors.Is(err, dao.ErrWireGuardPortInUse), "ws port used by wg0: %v", err)

	_, err = create("udp-taken", 51820, 51830)
	require.True(t, errors.Is(err, dao.ErrWireGuardPortInUse), "udp port used by wg0: %v", err)

	legacy := &models.WireGuard{WireGuardEntity: &models.WireGuardEntity{
		Name: "legacy", DisplayName: "legacy", AgentID: lo.ToPtr(agentID), MemberKind: defs.WGMemberManaged,
		PrivateKey: "legacy-key", LocalAddress: "10.0.60.200/24", NetworkID: network.ID,
		UserId: uint32(userInfo.GetUserID()), TenantId: uint32(userInfo.GetTenantID()),
		ListenPort: 51840, WsListenPort: 0,
	}}
	require.NoError(t, ctx.GetApp().GetDBManager().GetDefaultDB().Create(legacy).Error)
	_, err = create("legacy-taken", 51841, 51840)
	require.True(t, errors.Is(err, dao.ErrWireGuardPortInUse), "ws port used by legacy listen port: %v", err)

	stored := reload(wg1.GetId())
	stored.WsListenPort = 51820
	err = dao.NewMutation(ctx).UpdateWireGuard(userInfo, stored.ID, stored)
	require.True(t, errors.Is(err, dao.ErrWireGuardPortInUse), "update onto wg0 ws port: %v", err)

	stored = reload(wg1.GetId())
	stored.WsListenPort = 0
	require.NoError(t, dao.NewMutation(ctx).UpdateWireGuard(userInfo, stored.ID, stored))
	require.Equal(t, uint32(51822), reload(wg1.GetId()).WsListenPort)
}
