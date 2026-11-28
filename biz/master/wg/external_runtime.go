package wg

import (
	"encoding/hex"

	"google.golang.org/protobuf/proto"

	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/pb"
	"github.com/VaalaCat/frp-panel/services/app"
	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"
)

// externalRuntimeInfo 组装 External 设备在接入点上观测到的运行信息。
func externalRuntimeInfo(ctx *app.Context, dev *models.WireGuard, names wireGuardDisplayNames) (*pb.GetWireGuardRuntimeInfoResponse, error) {
	// 1. 填充设备标识和展示名。
	info := &pb.WGDeviceRuntimeInfo{
		AgentId:       dev.AgentIDOrEmpty(),
		VirtualIp:     dev.LocalAddress,
		InterfaceName: "external",
	}
	resp := &pb.GetWireGuardRuntimeInfoResponse{
		Status: &pb.Status{
			Code:    pb.RespCode_RESP_CODE_SUCCESS,
			Message: "success",
		},
		WgDeviceRuntimeInfo: info,
	}
	fillRuntimeDisplayNames(info, uint32(dev.ID), names)

	// 2. 复制匹配的 peer，再填充其展示名。
	if peer := externalRuntimePeer(ctx.GetApp().GetNetworkTopologyCache(), dev); peer != nil {
		info.Peers = []*pb.WGPeerRuntimeInfo{proto.Clone(peer).(*pb.WGPeerRuntimeInfo)}
		fillRuntimeDisplayNames(info, uint32(dev.ID), names)
	}
	return resp, nil
}

// externalRuntimePeer 从已授权的同网接入点中匹配 External 设备的 peer。
func externalRuntimePeer(cache app.NetworkTopologyCache, dev *models.WireGuard) *pb.WGPeerRuntimeInfo {
	// 1. 读取已按账户过滤的接入点对应的运行缓存。
	if cache == nil || dev.AccessPoint == nil || dev.AccessPoint.NetworkID != dev.NetworkID {
		return nil
	}
	apInfo, ok := cache.GetRuntimeInfo(dev.AccessPoint.ID)
	if !ok {
		return nil
	}

	// 2. 匹配 kernel 上报的 base64 公钥或 embedded 上报的 hex 公钥。
	pub, err := dev.DerivePublicKey()
	if err != nil {
		return nil
	}
	hexPub := ""
	if key, err := wgtypes.ParseKey(pub); err == nil {
		hexPub = hex.EncodeToString(key[:])
	}
	for _, p := range apInfo.GetPeers() {
		if p.GetPublicKey() == pub || (hexPub != "" && p.GetPublicKey() == hexPub) {
			return p
		}
	}
	return nil
}
