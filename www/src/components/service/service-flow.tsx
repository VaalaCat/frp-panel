import type { GetFRPClientProxyResponse } from "@/lib/pb/api_frp"
import type { FRPServerInfo } from "@/lib/pb/types_frp"
import type {
  getServiceAccessPoints,
  ServiceRuntimeDisplay,
} from "@/lib/service-runtime"
import { FRPResourceGraph } from "@/components/frp/frp-resource-graph"

export function ServiceFlow({
  response,
  server,
  accessPoints,
  display,
  active,
}: {
  response: GetFRPClientProxyResponse
  server?: FRPServerInfo
  accessPoints: ReturnType<typeof getServiceAccessPoints>
  nodeName?: string
  display: ServiceRuntimeDisplay
  active: boolean
}) {
  return (
    <FRPResourceGraph
      gateways={server ? [server] : []}
      connectors={[response.client!]}
      services={[response.proxy!]}
      current={{ kind: "service", id: response.proxy!.frpClientProxyId }}
      active={active}
      serviceDisplay={display}
      accessPoints={accessPoints}
    />
  )
}
