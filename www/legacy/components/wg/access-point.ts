import type { Endpoint, WireGuardConfig } from '@/lib/pb/types_wg'

// 与后端 services/wg/node_capability.go 的 transportNameOf 判定口径对齐:
// type 含 "ws"(大小写不敏感)或 uri 为 ws(s):// 前缀视为 ws,其余一律 udp——
// 避免管理员把 endpoint type 填成 "UDP" 时前端误判"无可用接入点"(Task 19 审查结论)。
export const isUdpEndpoint = (e: Pick<Endpoint, 'type' | 'uri'>) => {
	const type = (e.type ?? '').toLowerCase()
	return !type.includes('ws') && !(e.uri ?? '').toLowerCase().startsWith('ws')
}

// external 设备只讲标准 WireGuard UDP,可作为接入点的候选者是:同结果集内的 managed
// 成员(排除 external 自身)且至少宣告了一个 UDP endpoint。是否 relay-capable 由后端
// validateAccessPoint 兜底校验,前端不重复判断。
export const filterAccessPointCandidates = (configs: WireGuardConfig[]): WireGuardConfig[] =>
	configs.filter((w) => w.memberKind !== 'external' && (w.advertisedEndpoints ?? []).some(isUdpEndpoint))
