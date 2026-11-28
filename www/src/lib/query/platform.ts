import { queryOptions } from "@tanstack/react-query"
import {
  getOverviewTraffic,
  getPlatformInfo,
  getPlatformOverview,
} from "../api/platform"
import type { OverviewRange } from "../platform-overview"

export const platformOptions = queryOptions({
  queryKey: ["platform"],
  queryFn: ({ signal }) => getPlatformInfo({ signal }),
  staleTime: 30_000,
})

const trafficInterval = 5 * 60_000
const snapshotInterval = 30_000

// overviewTrafficOptions 按起止日期缓存和刷新流量概览。
export function overviewTrafficOptions(range: OverviewRange, visible: boolean) {
  // 1. 使用日期查询键和可见时的刷新周期。
  return queryOptions({
    queryKey: ["platformOverviewTraffic", range.startDay, range.endDay],
    queryFn: ({ signal }) => getOverviewTraffic(range, { signal }),
    staleTime: trafficInterval,
    refetchInterval: visible ? trafficInterval : false,
    refetchOnWindowFocus: true,
  })
}

// overviewSnapshotOptions 独立缓存和刷新运行快照。
export function overviewSnapshotOptions(visible: boolean) {
  // 1. 使用固定查询键和可见时的刷新周期。
  return queryOptions({
    queryKey: ["platform", "overview"],
    queryFn: ({ signal }) => getPlatformOverview({ signal }),
    staleTime: snapshotInterval,
    refetchInterval: visible ? snapshotInterval : false,
    refetchOnWindowFocus: true,
  })
}
