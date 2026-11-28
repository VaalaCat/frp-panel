import { queryOptions } from "@tanstack/react-query"
import { getFRPClientRuntime } from "../api/frp/client"
import { GetFRPClientRuntimeRequest } from "../pb/api_frp"
import type { AgentConnectionInfo } from "../pb/types_agent"

function frpRuntimeOptions(
  agentId: string,
  clientId: string,
  sessionId: string
) {
  return queryOptions({
    queryKey: ["frp", agentId, "client", "runtime", clientId, sessionId],
    queryFn: ({ signal }) =>
      getFRPClientRuntime(
        GetFRPClientRuntimeRequest.create({ frpClientId: clientId }),
        { signal }
      ),
    staleTime: 5000,
    refetchInterval: 5000,
    gcTime: 0,
  })
}

/** 节点详情查询的结果；运行报告只用到它的连接和是否已返回。 */
export type AgentDetailState = {
  data?: { agent?: { connection?: Pick<AgentConnectionInfo, "sessionId"> } }
  isPending: boolean
}

/**
 * 运行报告的 key 带节点当前连接的 sessionId：节点离线时为空，
 * 节点详情返回前不发查询。连接器、网关和服务共用这一条规则，key 才不会分叉。
 */
export function frpReportGate(
  agentId: string,
  agentDetail: AgentDetailState | undefined,
  enabled: boolean
) {
  return {
    sessionId: agentDetail?.data?.agent?.connection?.sessionId ?? "",
    enabled: enabled && !!agentId && !!agentDetail && !agentDetail.isPending,
  }
}

/** 连接器和它的服务读同一份运行报告：列表行、详情页和关系图挂载同一个 key，只发一次请求。 */
export function frpClientReportOptions(
  agentId: string,
  clientId: string,
  agentDetail: AgentDetailState | undefined,
  enabled: boolean
) {
  const gate = frpReportGate(agentId, agentDetail, enabled)
  return {
    ...frpRuntimeOptions(agentId, clientId, gate.sessionId),
    enabled: gate.enabled,
  }
}
