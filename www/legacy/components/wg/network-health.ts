import { useQueries, useQuery } from '@tanstack/react-query'
import { getWireGuardRuntime, listRouteEvents, listWireGuards } from '@/api/wg'
import { GetWireGuardRuntimeInfoRequest, ListRouteEventsRequest, ListWireGuardsRequest } from '@/lib/pb/api_wg'
import {
	classifyMemberStatus,
	networkHealthAvailability,
} from './member-status'
import type { MemberRuntimeQueryResult, NetworkHealthAvailability } from './member-status'

const ROUTE_CHANGE_WINDOW_SEC = 24 * 60 * 60
// 与 network-members-table.tsx 状态列共用同一个 queryKey 前缀,两个 tab 切换时可以
// 复用彼此的缓存(staleTime 30s 内不重复发起相同请求)。
export const memberRuntimeQueryKey = (id?: number) => ['getWireGuardRuntime', 'members', id]

export type NetworkHealth = {
	memberCount: number
	onlineCount: number
	externalCount: number
	routeChanges24h: number
	status: NetworkHealthAvailability
}

// useNetworkHealth 给 overview tab 的健康摘要 Card 用:成员数/external 数直接来自
// listWireGuards 聚合,在线数复用 member-status.ts 的判定口径对每个成员并发查一次
// runtime(staleTime 30s,与 members tab 同 queryKey 便于命中缓存)。
// NetworkDetail 在组件顶层无条件调用本 hook(hooks 不能挂在 TabsContent 里条件调用),
// 用 enabled 把实际请求收紧到 overview tab 激活时,避免切到其它 tab 时后台仍在轮询。
export function useNetworkHealth(networkId?: number, enabled = true): NetworkHealth {
	const queryEnabled = enabled && !!networkId

	const membersQuery = useQuery({
		queryKey: ['listWireGuards', 'networkHealth', networkId],
		queryFn: () => listWireGuards(ListWireGuardsRequest.create({ page: 1, pageSize: 500, networkId })),
		enabled: queryEnabled,
	})
	const membersData = membersQuery.data
	const members = membersData?.wireguardConfigs ?? []

	const runtimeQueries = useQueries({
		queries: members.map((m) => ({
			queryKey: memberRuntimeQueryKey(m.id),
			queryFn: () => getWireGuardRuntime(GetWireGuardRuntimeInfoRequest.create({ id: m.id })),
			enabled: queryEnabled,
			staleTime: 30_000,
			retry: false,
		})),
	})

	const onlineCount = members.reduce((count, m, idx) => {
		const kind = m.memberKind === 'external' ? 'external' : 'managed'
		const result: MemberRuntimeQueryResult = runtimeQueries[idx] ?? { isError: false, data: undefined }
		return classifyMemberStatus(kind, result) === 'online' ? count + 1 : count
	}, 0)

	const routeEventsQuery = useQuery({
		queryKey: ['listRouteEvents', 'networkHealth', networkId],
		queryFn: () => listRouteEvents(ListRouteEventsRequest.create({ networkId, limit: 50 })),
		enabled: queryEnabled,
	})
	const routeEventsData = routeEventsQuery.data
	const nowSec = Date.now() / 1000
	const routeChanges24h = (routeEventsData?.events ?? []).filter((e) => {
		const t = Number(e.createdAtUnix ?? 0)
		return t > 0 && nowSec - t < ROUTE_CHANGE_WINDOW_SEC
	}).length
	const status = networkHealthAvailability({
		enabled: queryEnabled,
		members: {
			status: membersQuery.status,
			hasData: membersQuery.data !== undefined,
		},
		runtimes: runtimeQueries,
		routeEvents: {
			status: routeEventsQuery.status,
			hasData: routeEventsQuery.data !== undefined,
		},
	})

	return {
		memberCount: membersData?.total ?? members.length,
		onlineCount,
		externalCount: members.filter((m) => m.memberKind === 'external').length,
		routeChanges24h,
		status,
	}
}
