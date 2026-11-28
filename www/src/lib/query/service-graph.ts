import { useQuery } from "@tanstack/react-query"
import type { FRPClientInfo, FRPClientProxyInfo } from "../pb/types_frp"
import {
  getServiceRuntimeDisplay,
  getServiceRuntimeStatus,
  type ServiceRuntimeDisplay,
} from "../service-runtime"
import type { ResourceStatus } from "../resource-status"
import { agentDetailOptions } from "./agent"
import { frpClientReportOptions } from "./frp"
import { usePageVisible } from "./visibility"

export function useServiceGraphRuntime(
  proxy: FRPClientProxyInfo,
  client: FRPClientInfo | undefined,
  active: boolean,
  provided?: ServiceRuntimeDisplay
): {
  display: ServiceRuntimeDisplay | undefined
  status: ResourceStatus
  runtimeError: Error | null
  agentError: Error | null
} {
  const visible = usePageVisible()
  const enabled = active && visible && !!client?.agentId && !provided
  const agent = useQuery({
    ...agentDetailOptions(client?.agentId ?? ""),
    enabled,
  })
  const runtime = useQuery(
    frpClientReportOptions(
      client?.agentId ?? "",
      client?.frpClientId ?? "",
      agent,
      enabled
    )
  )
  const display =
    provided ??
    (client
      ? getServiceRuntimeDisplay(
          proxy,
          client,
          runtime.data,
          agent.data?.agent,
          !active || !visible || !!runtime.error || !!agent.error
        )
      : undefined)
  return {
    display,
    status: getServiceRuntimeStatus(display),
    runtimeError: runtime.error,
    agentError: agent.error,
  }
}
