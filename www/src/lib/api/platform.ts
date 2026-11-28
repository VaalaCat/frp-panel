import {
  GetOverviewTrafficResponse,
  GetPlatformInfoResponse,
  GetPlatformOverviewResponse,
} from "../pb/api_user"
import type { OverviewRange } from "../platform-overview"
import { request } from "./request"
import type { RequestOptions } from "./request"

export function getPlatformInfo(
  options?: RequestOptions
): Promise<GetPlatformInfoResponse> {
  return request(
    "/api/v2/platform/baseinfo",
    "GET",
    undefined,
    GetPlatformInfoResponse,
    undefined,
    options
  )
}

// getOverviewTraffic 请求指定日期范围的流量概览。
export function getOverviewTraffic(
  range: OverviewRange,
  options?: RequestOptions
): Promise<GetOverviewTrafficResponse> {
  // 1. 编码日期参数并请求流量概览。
  const query = new URLSearchParams(range)
  return request(
    `/api/v2/platform/overview/traffic?${query}`,
    "GET",
    undefined,
    GetOverviewTrafficResponse,
    undefined,
    options
  )
}

// getPlatformOverview 请求当前运行快照。
export function getPlatformOverview(
  options?: RequestOptions
): Promise<GetPlatformOverviewResponse> {
  // 1. 请求当前账户的运行快照。
  return request(
    "/api/v2/platform/overview",
    "GET",
    undefined,
    GetPlatformOverviewResponse,
    undefined,
    options
  )
}
