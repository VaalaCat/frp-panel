import type { GetWireGuardRuntimeInfoResponse } from '@/lib/pb/api_wg'

export type MemberKind = 'managed' | 'external'
export type MemberOnlineStatus = 'online' | 'offline' | 'noData'
export type NetworkHealthAvailability = 'loading' | 'unavailable' | 'ready'
export type QueryStatusState = { status: 'pending' | 'error' | 'success' }
export type GroundTruthQueryState = QueryStatusState & { hasData: boolean }

export type NetworkHealthQueryStates = {
	enabled: boolean
	members: GroundTruthQueryState
	runtimes: QueryStatusState[]
	routeEvents: GroundTruthQueryState
}

// spec §5.5:external 归户 peer 的最近握手距今 < 3 分钟视为在线。
export const HANDSHAKE_ONLINE_WINDOW_SEC = 180

export function networkHealthAvailability(states: NetworkHealthQueryStates): NetworkHealthAvailability {
	if (!states.enabled) return 'unavailable'
	if (
		(states.members.status === 'error' && !states.members.hasData) ||
		(states.routeEvents.status === 'error' && !states.routeEvents.hasData)
	) {
		return 'unavailable'
	}
	// Query v5 首次等待是 pending；后台刷新中保持 success，刷新失败会变成 error 但仍保留 data。
	// 上面的 hasData 判断保留缓存，本分支只等待真正尚无首个结果的查询。
	if (
		states.members.status === 'pending' ||
		states.routeEvents.status === 'pending' ||
		states.runtimes.some((runtime) => runtime.status === 'pending')
	) {
		return 'loading'
	}
	return 'ready'
}

// getWireGuardRuntime 逐行查询的最小结果形状:managed 与 external 分支都只用得到
// 是否报错(isError)与响应体(data),用同一个 shape 让行内 useQuery 结果和汇总用的
// useQueries 结果都能直接传入,不必额外包一层适配。
export type MemberRuntimeQueryResult = {
	isError: boolean
	data?: GetWireGuardRuntimeInfoResponse
}

// classifyMemberStatus 是成员在线状态的唯一判定入口,network-members-table 的状态列
// 与 network-detail 的健康摘要都调用它,避免两处判定口径漂移。
// - managed:runtime 查询是否成功返回(master 通过 rpc.CallClientWrapper 转发给 client,
//   client 离线则请求直接失败,见 biz/master/wg/get_wireguard_info.go)。
// - external:按归户到的 peer 的 last_handshake_time_sec 距今是否 < 3 分钟判定;
//   Peers 为空数组表示接入点尚无该设备的观测数据(biz/master/wg/external_runtime.go)。
export function classifyMemberStatus(kind: MemberKind, query: MemberRuntimeQueryResult): MemberOnlineStatus {
	if (kind === 'managed') {
		return query.isError ? 'offline' : 'online'
	}

	const peers = query.data?.wgDeviceRuntimeInfo?.peers ?? []
	if (peers.length === 0) return 'noData'

	const lastHandshakeSec = Number(peers[0].lastHandshakeTimeSec ?? 0)
	const isOnline = lastHandshakeSec > 0 && Date.now() / 1000 - lastHandshakeSec < HANDSHAKE_ONLINE_WINDOW_SEC
	return isOnline ? 'online' : 'offline'
}
