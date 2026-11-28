import { request } from "../request"
import type { RequestOptions } from "../request"
import { GetFRPTrafficRequest, GetFRPTrafficResponse } from "../../pb/api_frp"

export function getFRPTraffic(
  req: GetFRPTrafficRequest,
  options?: RequestOptions
): Promise<GetFRPTrafficResponse> {
  return request(
    "/api/v2/frp/traffic/history",
    "POST",
    GetFRPTrafficRequest,
    GetFRPTrafficResponse,
    req,
    options
  )
}
