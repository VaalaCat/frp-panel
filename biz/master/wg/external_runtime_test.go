package wg

import (
	"context"
	"encoding/hex"
	"testing"
	"time"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/samber/lo"
	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"
)

// extRuntimeFixture 是三个用例共用的固件:一个 managed 接入点(有 UDP endpoint)+一台绑定它的
// external 设备(用户提交公钥模式,公钥在测试里已知,便于构造匹配/不匹配的接入点上报)。
type extRuntimeFixture struct {
	ctx     *app.Context
	apID    uint
	extID   uint32
	extCli  string
	extAddr string
	pub     string
	display string
}

func setupExternalRuntimeFixture(t *testing.T, tag string) extRuntimeFixture {
	t.Helper()
	ctx, userInfo := newLinkQueryTestCtx(t)
	network := createTestNetworkForAddress(t, ctx, userInfo, tag, "10.0.30.0/24")
	ap := createTestAccessPoint(t, ctx, userInfo, network.ID, tag+"-ap", defs.TransportUDP)

	priv, err := wgtypes.GeneratePrivateKey()
	if err != nil {
		t.Fatalf("generate private key: %v", err)
	}
	pub := priv.PublicKey().String()

	req := newExternalCreateReq(uint32(network.ID), uint32(ap.ID), tag+"-dev")
	req.WireguardConfig.PublicKey = pub

	resp, err := CreateWireGuard(ctx, req)
	if err != nil {
		t.Fatalf("create external device: %v", err)
	}
	created := resp.GetWireguardConfig()

	return extRuntimeFixture{
		ctx:     ctx,
		apID:    ap.ID,
		extID:   created.GetId(),
		extCli:  created.GetAgentId(),
		extAddr: created.GetLocalAddress(),
		pub:     pub,
		display: tag + "-dev",
	}
}

// 用例1 success:接入点上报里含该 external 设备的公钥,归户返回该 peer 的观测数据,
// 且 AgentId/VirtualIp 覆盖为 external 设备自己的影子 ID / 分配地址(不是接入点的)。
func TestGetWireGuardRuntimeInfo_ExternalAttributesFromAccessPointReport(t *testing.T) {
	fx := setupExternalRuntimeFixture(t, "attr")

	now := time.Now()
	fx.ctx.GetApp().GetNetworkTopologyCache().SetRuntimeInfo(fx.apID, &pb.WGDeviceRuntimeInfo{
		Peers: []*pb.WGPeerRuntimeInfo{
			{
				PublicKey:            fx.pub,
				TxBytes:              12345,
				RxBytes:              6789,
				LastHandshakeTimeSec: uint64(now.Add(-60 * time.Second).Unix()),
			},
			{
				PublicKey: "some-other-unrelated-peer-key",
				TxBytes:   1,
				RxBytes:   1,
			},
		},
	})

	resp, err := GetWireGuardRuntimeInfo(fx.ctx, &pb.GetWireGuardRuntimeInfoRequest{Id: &fx.extID})
	if err != nil {
		t.Fatalf("expected success (no real RPC to shadow client), got err: %v", err)
	}

	if resp.GetStatus() == nil || resp.GetStatus().GetCode() != pb.RespCode_RESP_CODE_SUCCESS {
		t.Fatal("external runtime must provide a successful business status")
	}
	info := resp.GetWgDeviceRuntimeInfo()
	if info.GetAgentId() != fx.extCli {
		t.Fatalf("expected client id %q, got %q", fx.extCli, info.GetAgentId())
	}
	if info.GetVirtualIp() != fx.extAddr {
		t.Fatalf("expected virtual ip %q, got %q", fx.extAddr, info.GetVirtualIp())
	}
	if len(info.GetPeers()) != 1 {
		t.Fatalf("expected exactly 1 attributed peer, got %d: %+v", len(info.GetPeers()), info.GetPeers())
	}
	peer := info.GetPeers()[0]
	if info.GetDisplayName() != fx.display || peer.GetDisplayName() != fx.display {
		t.Fatalf("expected current external display name %q on device and peer, got device=%q peer=%q", fx.display, info.GetDisplayName(), peer.GetDisplayName())
	}
	if peer.GetPublicKey() != fx.pub {
		t.Fatalf("expected peer public key %q, got %q", fx.pub, peer.GetPublicKey())
	}
	if peer.GetTxBytes() != 12345 || peer.GetRxBytes() != 6789 {
		t.Fatalf("expected tx/rx bytes to pass through, got tx=%d rx=%d", peer.GetTxBytes(), peer.GetRxBytes())
	}
	wantHandshake := uint64(now.Add(-60 * time.Second).Unix())
	if peer.GetLastHandshakeTimeSec() != wantHandshake {
		t.Fatalf("expected last_handshake_time_sec %d, got %d", wantHandshake, peer.GetLastHandshakeTimeSec())
	}
}

// 用例1b success:embedded 接入点的 runtime 上报走 ParseWGRunningInfo,peer.PublicKey
// 是 UAPI 十六进制原文透传,不是 DerivePublicKey 返回的标准 base64——归户匹配必须
// 同时接受两种编码,否则 embedded 后端接入点下 external 设备永久拿不到观测数据。
func TestGetWireGuardRuntimeInfo_ExternalAttributesFromHexEncodedReport(t *testing.T) {
	fx := setupExternalRuntimeFixture(t, "hexattr")

	key, err := wgtypes.ParseKey(fx.pub)
	if err != nil {
		t.Fatalf("parse fixture public key: %v", err)
	}
	hexPub := hex.EncodeToString(key[:])

	now := time.Now()
	fx.ctx.GetApp().GetNetworkTopologyCache().SetRuntimeInfo(fx.apID, &pb.WGDeviceRuntimeInfo{
		Peers: []*pb.WGPeerRuntimeInfo{
			{
				PublicKey:            hexPub,
				TxBytes:              54321,
				RxBytes:              9876,
				LastHandshakeTimeSec: uint64(now.Add(-30 * time.Second).Unix()),
			},
			{
				PublicKey: "some-other-unrelated-peer-key",
				TxBytes:   1,
				RxBytes:   1,
			},
		},
	})

	resp, err := GetWireGuardRuntimeInfo(fx.ctx, &pb.GetWireGuardRuntimeInfoRequest{Id: &fx.extID})
	if err != nil {
		t.Fatalf("expected success, got err: %v", err)
	}

	info := resp.GetWgDeviceRuntimeInfo()
	if len(info.GetPeers()) != 1 {
		t.Fatalf("expected exactly 1 attributed peer for hex-encoded report, got %d: %+v", len(info.GetPeers()), info.GetPeers())
	}
	peer := info.GetPeers()[0]
	if peer.GetPublicKey() != hexPub {
		t.Fatalf("expected peer public key %q, got %q", hexPub, peer.GetPublicKey())
	}
	if peer.GetTxBytes() != 54321 || peer.GetRxBytes() != 9876 {
		t.Fatalf("expected tx/rx bytes to pass through, got tx=%d rx=%d", peer.GetTxBytes(), peer.GetRxBytes())
	}
	wantHandshake := uint64(now.Add(-30 * time.Second).Unix())
	if peer.GetLastHandshakeTimeSec() != wantHandshake {
		t.Fatalf("expected last_handshake_time_sec %d, got %d", wantHandshake, peer.GetLastHandshakeTimeSec())
	}
}

// 用例2 boundary:接入点从未上报过(cache 里没有该 wgID)→ 返回空 Peers 而不是报错,
// 前端据此判定离线,而不是把这当成查询失败。
func TestGetWireGuardRuntimeInfo_ExternalNoAccessPointReport(t *testing.T) {
	fx := setupExternalRuntimeFixture(t, "noreport")

	resp, err := GetWireGuardRuntimeInfo(fx.ctx, &pb.GetWireGuardRuntimeInfoRequest{Id: &fx.extID})
	if err != nil {
		t.Fatalf("expected success even with no access point report, got err: %v", err)
	}
	info := resp.GetWgDeviceRuntimeInfo()
	if len(info.GetPeers()) != 0 {
		t.Fatalf("expected empty peers when access point never reported, got %+v", info.GetPeers())
	}
	if info.GetAgentId() != fx.extCli || info.GetVirtualIp() != fx.extAddr {
		t.Fatalf("expected client id/virtual ip still populated, got %+v", info)
	}
	if info.GetDisplayName() != fx.display {
		t.Fatalf("expected device display name %q without a report, got %q", fx.display, info.GetDisplayName())
	}
}

func createRuntimeMember(t *testing.T, ctx *app.Context, userInfo models.UserInfo, networkID uint, agentID, name, displayName, address string) *models.WireGuard {
	t.Helper()
	privateKey, err := wgtypes.GeneratePrivateKey()
	if err != nil {
		t.Fatalf("generate private key: %v", err)
	}
	portOffset := uint32(name[len(name)-1] - '0')
	member := &models.WireGuard{WireGuardEntity: &models.WireGuardEntity{
		Name: name, DisplayName: displayName, AgentID: lo.ToPtr(agentID), MemberKind: defs.WGMemberManaged,
		PrivateKey: privateKey.String(), LocalAddress: address, NetworkID: networkID,
		ListenPort: 51820 + portOffset, WsListenPort: 52820 + portOffset,
	}}
	if err := dao.NewMutation(ctx).CreateWireGuard(userInfo, member); err != nil {
		t.Fatalf("create runtime member: %v", err)
	}
	return member
}

func TestGetWireGuardRuntimeInfo_ManagedUsesWireGuardIDAndPeerPublicKey(t *testing.T) {
	ctx, userInfo := newLinkQueryTestCtx(t)
	network := createTestNetworkForAddress(t, ctx, userInfo, "managed-runtime", "10.0.31.0/24")
	agentID := "shared-runtime-client"
	if err := dao.NewMutation(ctx).CreateAgent(userInfo, &models.Agent{AgentID: agentID, Secret: "secret"}); err != nil {
		t.Fatalf("create client: %v", err)
	}
	first := createRuntimeMember(t, ctx, userInfo, network.ID, agentID, "wg0", "first device", "10.0.31.1/32")
	second := createRuntimeMember(t, ctx, userInfo, network.ID, agentID, "wg1", "second device", "10.0.31.2/32")
	firstPublicKey, _ := first.DerivePublicKey()
	badKey := &models.WireGuard{WireGuardEntity: &models.WireGuardEntity{
		Name: "bad-key", DisplayName: "bad key", AgentID: lo.ToPtr(agentID), MemberKind: defs.WGMemberManaged,
		LocalAddress: "10.0.31.3/32", NetworkID: network.ID, ListenPort: 51822, WsListenPort: 52822,
		UserId: uint32(userInfo.GetUserID()), TenantId: uint32(userInfo.GetTenantID()),
	}}
	if err := ctx.GetApp().GetDBManager().GetDefaultDB().Create(badKey).Error; err != nil {
		t.Fatalf("seed unrelated bad-key member: %v", err)
	}

	original := callGetWireGuardRuntimeInfo
	callGetWireGuardRuntimeInfo = func(_ *app.Context, gotAgentID, interfaceName string, resp *pb.GetWireGuardRuntimeInfoResponse) error {
		if gotAgentID != agentID || interfaceName != second.Name {
			t.Fatalf("unexpected runtime RPC target client=%q interface=%q", gotAgentID, interfaceName)
		}
		resp.WgDeviceRuntimeInfo = &pb.WGDeviceRuntimeInfo{Peers: []*pb.WGPeerRuntimeInfo{{PublicKey: firstPublicKey}}}
		return nil
	}
	defer func() { callGetWireGuardRuntimeInfo = original }()

	id := uint32(second.ID)
	resp, err := GetWireGuardRuntimeInfo(ctx, &pb.GetWireGuardRuntimeInfoRequest{Id: &id})
	if err != nil {
		t.Fatalf("get managed runtime: %v", err)
	}
	info := resp.GetWgDeviceRuntimeInfo()
	if info.GetDisplayName() != "second device" {
		t.Fatalf("same-client members must resolve self by WG ID, got %q", info.GetDisplayName())
	}
	if len(info.GetPeers()) != 1 || info.GetPeers()[0].GetDisplayName() != "first device" {
		t.Fatalf("peer must resolve by public key, got %+v", info.GetPeers())
	}
}

func TestGetWireGuardRuntimeInfo_ExternalMissingKeyKeepsCurrentIDName(t *testing.T) {
	fx := setupExternalRuntimeFixture(t, "missing-key")
	db := fx.ctx.GetApp().GetDBManager().GetDefaultDB()
	if err := db.Model(&models.WireGuard{}).Where("id = ?", fx.extID).Updates(map[string]any{
		"private_key": "", "public_key": "",
	}).Error; err != nil {
		t.Fatalf("clear external keys: %v", err)
	}

	resp, err := GetWireGuardRuntimeInfo(fx.ctx, &pb.GetWireGuardRuntimeInfoRequest{Id: &fx.extID})
	if err != nil {
		t.Fatalf("missing external key must not fail runtime labels: %v", err)
	}
	if got := resp.GetWgDeviceRuntimeInfo().GetDisplayName(); got != fx.display {
		t.Fatalf("external ID label got %q want %q", got, fx.display)
	}
}

func TestGetWireGuardRuntimeInfo_ManagedRejectsCrossTenantBeforeRPC(t *testing.T) {
	ctx, userInfo := newLinkQueryTestCtx(t)
	network := createTestNetworkForAddress(t, ctx, userInfo, "managed-owner", "10.0.32.0/24")
	agentID := "owner-runtime-client"
	if err := dao.NewMutation(ctx).CreateAgent(userInfo, &models.Agent{AgentID: agentID, Secret: "secret"}); err != nil {
		t.Fatalf("create client: %v", err)
	}
	member := createRuntimeMember(t, ctx, userInfo, network.ID, agentID, "wg0", "owner device", "10.0.32.1/32")

	called := false
	original := callGetWireGuardRuntimeInfo
	callGetWireGuardRuntimeInfo = func(_ *app.Context, _, _ string, _ *pb.GetWireGuardRuntimeInfoResponse) error {
		called = true
		return nil
	}
	defer func() { callGetWireGuardRuntimeInfo = original }()

	foreignUser := &models.UserEntity{UserID: 2, TenantID: 2}
	foreignCtx := app.NewContext(context.WithValue(context.Background(), defs.UserInfoKey, foreignUser), ctx.GetApp())
	id := uint32(member.ID)
	if _, err := GetWireGuardRuntimeInfo(foreignCtx, &pb.GetWireGuardRuntimeInfoRequest{Id: &id}); err == nil {
		t.Fatal("expected cross-tenant runtime query to fail")
	}
	if called {
		t.Fatal("cross-tenant query must fail before runtime RPC")
	}
}

// 用例3 boundary:接入点有上报,但报文里没有该设备的公钥(比如还没连上/换了新设备)→
// 同用例2 一样返回空 Peers,而不是报错或误配对到别的 peer。
func TestGetWireGuardRuntimeInfo_ExternalPublicKeyNotInReport(t *testing.T) {
	fx := setupExternalRuntimeFixture(t, "nomatch")

	fx.ctx.GetApp().GetNetworkTopologyCache().SetRuntimeInfo(fx.apID, &pb.WGDeviceRuntimeInfo{
		Peers: []*pb.WGPeerRuntimeInfo{
			{PublicKey: "unrelated-peer-key-1", TxBytes: 10, RxBytes: 20},
			{PublicKey: "unrelated-peer-key-2", TxBytes: 30, RxBytes: 40},
		},
	})

	resp, err := GetWireGuardRuntimeInfo(fx.ctx, &pb.GetWireGuardRuntimeInfoRequest{Id: &fx.extID})
	if err != nil {
		t.Fatalf("expected success, got err: %v", err)
	}
	info := resp.GetWgDeviceRuntimeInfo()
	if len(info.GetPeers()) != 0 {
		t.Fatalf("expected empty peers on public key mismatch, got %+v", info.GetPeers())
	}
}
