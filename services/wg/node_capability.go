package wg

import (
	"strings"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/models"
)

// NodeCapability 统一的节点能力模型(spec §3):选路器据此过滤边候选与中间跳。
// Transports 是集合而非布尔,为二期 ws-proxied 预留(spec §4.4)。
type NodeCapability struct {
	Transports map[string]struct{} // defs.TransportUDP / defs.TransportWS
	CanRelay   bool                // false 则不可作为路径中间跳
	Dynamic    bool                // false 则不接收配置更新(external 静态叶子)
}

// NodeCapabilityOf 从成员行静态推导能力:embedded={udp,ws},kernel={udp}(spec §4.3);
// external 恒为叶子(spec §5.2)。运行时 relay 上报(ip_forward 检测)不在这里,
// 仍由 policy.RelayCapable(topology cache)叠加。
func NodeCapabilityOf(w *models.WireGuard) NodeCapability {
	c := NodeCapability{
		Transports: map[string]struct{}{defs.TransportUDP: {}},
		CanRelay:   true,
		Dynamic:    true,
	}
	if w == nil || w.WireGuardEntity == nil {
		return c
	}
	if w.MemberKind == defs.WGMemberExternal {
		c.CanRelay = false
		c.Dynamic = false
		return c // external 只说标准 WG-UDP
	}
	if w.BackendType != defs.WGBackendKernel {
		c.Transports[defs.TransportWS] = struct{}{} // embedded(含空串默认)
	}
	return c
}

// endpointTypeContainsWS 判断 endpoint type 字符串是否为 ws 类(平台无关,从 ping.go 移入
// 以修复 windows 构建:本文件无 build tag 而 ping.go 限定 !windows)。
func endpointTypeContainsWS(endpointType string) bool {
	return strings.Contains(strings.ToLower(endpointType), "ws")
}

// endpointTransportName 归一 endpoint 的传输名:Type 含 ws 或 Uri 为 ws(s):// 视为 ws,其余 udp。
func endpointTransportName(ep *models.Endpoint) string {
	if ep == nil || ep.EndpointEntity == nil {
		return defs.TransportUDP
	}
	return transportNameOf(ep.Type, ep.Uri)
}

// transportNameOf 是 endpointTransportName 的底层判定,单独抽出收 (typeStr, uri)
// 两个原始字符串,好让 wgtypes_convert.go(消费 *pb.Endpoint,而非这里的
// *models.Endpoint)复用同一套 ws 判定口径,避免两处各写一份导致后续漂移
// (发现 3:wgtypes_convert.go 曾经只查 Type,漏掉 Type 空但 Uri 是 ws(s):// 的 endpoint)。
func transportNameOf(typeStr, uri string) string {
	if endpointTypeContainsWS(typeStr) ||
		strings.HasPrefix(uri, "ws://") || strings.HasPrefix(uri, "wss://") {
		return defs.TransportWS
	}
	return defs.TransportUDP
}

// EndpointTransportNameFromFields returns the transport selected by the runtime
// when only the serialized endpoint fields are available.
func EndpointTransportNameFromFields(typeStr, uri string) string {
	return transportNameOf(typeStr, uri)
}

func transportUsableBetween(from, to *models.WireGuard, transport string) bool {
	if _, ok := NodeCapabilityOf(from).Transports[transport]; !ok {
		return false
	}
	_, ok := NodeCapabilityOf(to).Transports[transport]
	return ok
}

// usableEndpoints 返回 from 连接 to 时可用的 to 侧 advertised endpoints:
// ws endpoint 要求两端能力都含 ws;udp endpoint 任意后端可用(spec §4.3)。
func usableEndpoints(from, to *models.WireGuard) []*models.Endpoint {
	if to == nil {
		return nil
	}
	out := make([]*models.Endpoint, 0, len(to.AdvertisedEndpoints))
	for _, ep := range to.AdvertisedEndpoints {
		if ep == nil {
			continue
		}
		if transportUsableBetween(from, to, endpointTransportName(ep)) {
			out = append(out, ep)
		}
	}
	return out
}

// pickPeerEndpoint 选择 from 连接 to 实际下发的 endpoint:preferred 可用则保留,
// 否则降级到第一个可用 endpoint;能力集不交时返回 nil(调用方必须把 nil 透传给
// AsBasePeerConfig 并清空其 fallback,防止 AdvertisedEndpoints[0] 绕过过滤)。
func pickPeerEndpoint(from, to *models.WireGuard, preferred *models.Endpoint) *models.Endpoint {
	if preferred != nil && transportUsableBetween(from, to, endpointTransportName(preferred)) {
		return preferred
	}
	if usable := usableEndpoints(from, to); len(usable) > 0 {
		return usable[0]
	}
	return nil
}

// PickPeerEndpoint 为 WireGuard 配置下发、链路管理和外部设备配置选择可用的对端入口。
func PickPeerEndpoint(from, to *models.WireGuard, preferred *models.Endpoint) *models.Endpoint {
	return pickPeerEndpoint(from, to, preferred)
}

func EndpointTransportName(ep *models.Endpoint) string {
	return endpointTransportName(ep)
}
