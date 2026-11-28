import { useTranslation } from "react-i18next"
import { useQuery } from "@tanstack/react-query"
import type { AgentInfo } from "@/lib/pb/types_agent"
import { frpClientListOptions } from "@/lib/query/frp-client"
import { frpServerListOptions } from "@/lib/query/frp-server"
import { workerAgentListOptions } from "@/lib/query/worker"
import { networkMembersOptions } from "@/lib/query/wireguard"
import { usePageVisible } from "@/lib/query/visibility"
import { FRPResourceGraph } from "@/components/frp/frp-resource-graph"
import { RuntimeGraphCoverage } from "@/components/base/runtime-graph"
import { RequestError } from "@/components/base/request-error"
import { Skeleton } from "@/components/ui/skeleton"

export function AgentRuntimeGraph({
  agent,
  active,
}: {
  agent: AgentInfo
  active: boolean
}) {
  const { t } = useTranslation()
  const visible = usePageVisible()
  const query = { page: 1, pageSize: 10 as const, keyword: "" }
  const clients = useQuery({
    ...frpClientListOptions(query, [agent.agentId]),
    enabled: active && visible,
    refetchInterval: 5000,
  })
  const servers = useQuery({
    ...frpServerListOptions(query, [agent.agentId]),
    enabled: active && visible,
    refetchInterval: 5000,
  })
  const workers = useQuery({
    ...workerAgentListOptions(agent.agentId),
    enabled: active && visible,
    refetchInterval: 5000,
  })
  const interfaces = useQuery({
    ...networkMembersOptions(undefined, agent.agentId),
    enabled: active && visible,
    refetchInterval: 5000,
  })
  const connectors = clients.data?.clients.slice(0, 6) ?? []
  const gateways = servers.data?.servers.slice(0, 6) ?? []
  const functions = workers.data?.slice(0, 6) ?? []
  const members = interfaces.data?.slice(0, 6) ?? []
  const queries = [clients, servers, workers, interfaces]
  return (
    <div className="flex min-w-0 flex-col gap-2">
      <FRPResourceGraph
        connectors={connectors}
        gateways={gateways}
        workers={functions}
        interfaces={members}
        workersFresh={workers.isSuccess}
        interfacesFresh={interfaces.isSuccess}
        current={{ kind: "agent", id: agent.agentId }}
        agent={agent}
        active={active}
      />
      {queries.some((query) => query.isPending) && active && (
        <Skeleton className="h-8 w-full" />
      )}
      {!!clients.error && <RequestError error={clients.error} />}
      {!!servers.error && <RequestError error={servers.error} />}
      {!!workers.error && <RequestError error={workers.error} />}
      {!!interfaces.error && <RequestError error={interfaces.error} />}
      {queries.every((query) => query.isSuccess) &&
        !connectors.length &&
        !gateways.length &&
        !functions.length &&
        !members.length && (
          <p className="text-ui color-muted">{t("runtimeGraph.empty")}</p>
        )}
      <RuntimeGraphCoverage
        shown={
          connectors.length +
          gateways.length +
          functions.length +
          members.length
        }
        total={
          (clients.data?.total ?? 0n) +
          (servers.data?.total ?? 0n) +
          BigInt((workers.data?.length ?? 0) + (interfaces.data?.length ?? 0))
        }
      />
    </div>
  )
}
