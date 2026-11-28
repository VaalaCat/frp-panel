package wg

import (
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/dao"
	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"
)

// 用例1 success/managed:轮换后库中 PrivateKey 变化且非空;响应 conf 为空(managed 无 conf 概念);
// 顺带断言 DefaultNotifier 被触发(spec §7 一期推送收敛复用)。
func TestRotateWireGuardKey_ManagedRotatesAndNotifies(t *testing.T) {
	ctx, userInfo := newLinkQueryTestCtx(t)
	network := createTestNetworkForAddress(t, ctx, userInfo, "rot1", "10.0.50.0/24")
	member := createTestWireGuardForLink(t, ctx, userInfo, "", network.ID, "rotm1")
	oldPrivateKey := member.PrivateKey

	var fired atomic.Int32
	DefaultNotifier.SetSendFn(func(uint) { fired.Add(1) })
	t.Cleanup(func() { DefaultNotifier.SetSendFn(func(uint) {}) })

	resp, err := RotateWireGuardKey(ctx, &pb.RotateWireGuardKeyRequest{WireguardId: lo32(uint32(member.ID))})
	if err != nil {
		t.Fatalf("expected success, got err: %v", err)
	}
	if resp.GetStatus() == nil || resp.GetStatus().GetCode() != pb.RespCode_RESP_CODE_SUCCESS {
		t.Fatal("successful managed rotation must return a non-empty success status")
	}
	if resp.GetConf() != "" {
		t.Fatalf("expected empty conf for managed member, got:\n%s", resp.GetConf())
	}

	reloaded, err := dao.NewQuery(ctx).GetWireGuardByID(userInfo, member.ID)
	if err != nil {
		t.Fatalf("reload member failed: %v", err)
	}
	if reloaded.PrivateKey == "" {
		t.Fatalf("expected non-empty rotated private key")
	}
	if reloaded.PrivateKey == oldPrivateKey {
		t.Fatalf("expected private key to change after rotation")
	}
	if _, err := wgtypes.ParseKey(reloaded.PrivateKey); err != nil {
		t.Fatalf("expected rotated private key to be a valid wireguard key, got parse err: %v", err)
	}

	// DefaultNotifier 500ms 防抖,等待窗口结束再断言发送函数被调用过。
	time.Sleep(600 * time.Millisecond)
	if fired.Load() == 0 {
		t.Fatalf("expected DefaultNotifier to have fired after rotation")
	}
}

// 用例2 success/external 面板生成模式(PrivateKey!=""):轮换后 PrivateKey 变化,响应 conf 非空
// 且含新公钥对应配置(GenExternalDeviceConf 复用,刷新 ConfGeneratedAt,stale 状态自然归位)。
func TestRotateWireGuardKey_ExternalPanelGeneratedReissuesConf(t *testing.T) {
	ctx, userInfo := newLinkQueryTestCtx(t)
	network := createTestNetworkForAddress(t, ctx, userInfo, "rot2", "10.0.51.0/24")
	ap := createTestAccessPoint(t, ctx, userInfo, network.ID, "rotap2", defs.TransportUDP)

	createResp, err := CreateWireGuard(ctx, newExternalCreateReq(uint32(network.ID), uint32(ap.ID), "rotdev2"))
	if err != nil {
		t.Fatalf("create external device failed: %v", err)
	}
	dev := createResp.GetWireguardConfig()
	oldPrivateKey := dev.GetPrivateKey()
	if oldPrivateKey == "" {
		t.Fatalf("expected panel-generated mode to have a private key before rotation")
	}

	resp, err := RotateWireGuardKey(ctx, &pb.RotateWireGuardKeyRequest{WireguardId: lo32(dev.GetId())})
	if err != nil {
		t.Fatalf("expected success, got err: %v", err)
	}

	reloaded, err := dao.NewQuery(ctx).GetWireGuardByID(userInfo, uint(dev.GetId()))
	if err != nil {
		t.Fatalf("reload device failed: %v", err)
	}
	if reloaded.PrivateKey == "" || reloaded.PrivateKey == oldPrivateKey {
		t.Fatalf("expected rotated, non-empty private key, got %q (old %q)", reloaded.PrivateKey, oldPrivateKey)
	}

	if resp.GetConf() == "" {
		t.Fatalf("expected non-empty conf for external panel-generated rotation")
	}
	if !strings.Contains(resp.GetConf(), "PrivateKey = "+reloaded.PrivateKey+"\n") {
		t.Fatalf("expected conf to contain rotated private key, got:\n%s", resp.GetConf())
	}
	if reloaded.ConfGeneratedAt == nil {
		t.Fatalf("expected ConfGeneratedAt to be refreshed by rotation")
	}
}

// 用例3 failure/external 用户公钥模式(PrivateKey=="" && PublicKey!=""):面板不持有私钥,拒绝
// 轮换,错误信息含 "user-supplied"(spec §7)。
func TestRotateWireGuardKey_RejectsUserSuppliedPublicKey(t *testing.T) {
	ctx, userInfo := newLinkQueryTestCtx(t)
	network := createTestNetworkForAddress(t, ctx, userInfo, "rot3", "10.0.52.0/24")
	ap := createTestAccessPoint(t, ctx, userInfo, network.ID, "rotap3", defs.TransportUDP)

	req := newExternalCreateReq(uint32(network.ID), uint32(ap.ID), "rotdev3")
	req.WireguardConfig.PublicKey = mustGenPublicKey(t)

	createResp, err := CreateWireGuard(ctx, req)
	if err != nil {
		t.Fatalf("create external device failed: %v", err)
	}
	dev := createResp.GetWireguardConfig()

	_, err = RotateWireGuardKey(ctx, &pb.RotateWireGuardKeyRequest{WireguardId: lo32(dev.GetId())})
	if err == nil {
		t.Fatal("expected error rotating a user-supplied public key device")
	}
	if !strings.Contains(err.Error(), "user-supplied") {
		t.Fatalf("expected error to mention 'user-supplied', got: %v", err)
	}

	reloaded, err := dao.NewQuery(ctx).GetWireGuardByID(userInfo, uint(dev.GetId()))
	if err != nil {
		t.Fatalf("reload device failed: %v", err)
	}
	if reloaded.PublicKey != dev.GetPublicKey() {
		t.Fatalf("expected public key to remain unchanged, got %q want %q", reloaded.PublicKey, dev.GetPublicKey())
	}
}

// 用例4 boundary/wireguard_id 不存在 → 错误。
func TestRotateWireGuardKey_NotFound(t *testing.T) {
	ctx, _ := newLinkQueryTestCtx(t)

	_, err := RotateWireGuardKey(ctx, &pb.RotateWireGuardKeyRequest{WireguardId: lo32(uint32(999999))})
	if err == nil {
		t.Fatal("expected error for nonexistent wireguard id")
	}
}
