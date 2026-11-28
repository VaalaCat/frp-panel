import { useQuery } from "@tanstack/react-query"
import type { FRPClientInfo, FRPServerInfo } from "../pb/types_frp"
import {
  getFRPRuntimeDiagnostics,
  getFRPRuntimeDisplay,
  getFRPRuntimeStatus,
  type FRPRuntimeDisplay,
  type FRPRuntimeResponse,
} from "../frp-runtime"
import type { ResourceStatus } from "../resource-status"
import { agentDetailOptions } from "./agent"
import { frpClientReportOptions } from "./frp"
import { frpServerReportOptions } from "./frp-server"
import { usePageVisible } from "./visibility"

export type FRPRuntimeState = {
  /** 报告原文：版本、接收时间。 */
  response: FRPRuntimeResponse | undefined
  display: FRPRuntimeDisplay
  status: ResourceStatus
  /** applyError、restoreError、runError 中非空的。 */
  diagnostics: string[]
  runtimeError: Error | null
  agentError: Error | null
  isFetching: boolean
}

/** 网关和连接器共用：列表行、详情页和关系图挂载同一个 key，只发一次请求。 */
export function useFRPRuntime(
  instance: FRPClientInfo | FRPServerInfo,
  active: boolean
): FRPRuntimeState {
  const client = "frpClientId" in instance
  const id = client ? instance.frpClientId : instance.frpServerId
  const agentId = instance.agentId ?? ""
  const visible = usePageVisible()
  const enabled = active && visible && !!agentId
  const agent = useQuery({
    ...agentDetailOptions(agentId),
    enabled,
  })
  const clientRuntime = useQuery(
    frpClientReportOptions(agentId, id, agent, enabled && client)
  )
  const serverRuntime = useQuery(
    frpServerReportOptions(id, agentId, agent, enabled && !client)
  )
  const runtime = client ? clientRuntime : serverRuntime
  const response = runtime.data
  const display = getFRPRuntimeDisplay(
    response,
    agent.data?.agent,
    !active || !visible || !!runtime.error || !!agent.error,
    instance.version
  )
  return {
    response,
    display,
    status: getFRPRuntimeStatus(display),
    diagnostics: getFRPRuntimeDiagnostics(response?.runtime),
    runtimeError: runtime.error,
    agentError: agent.error,
    isFetching: runtime.isFetching,
  }
}
