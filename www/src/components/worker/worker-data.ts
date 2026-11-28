import { useQueries, useQuery } from "@tanstack/react-query"
import type { Worker } from "@/lib/pb/common"
import { workerIngressOptions, workerRuntimeOptions } from "@/lib/query/worker"
import { agentDetailOptions } from "@/lib/query/agent"
import { frpClientDetailOptions } from "@/lib/query/frp-client"
import { frpClientReportOptions } from "@/lib/query/frp"
import { serviceIngressOptions } from "@/lib/query/service"
import { getServiceRuntimeDisplay } from "@/lib/service-runtime"
import { getWorkerRuntimeStatus } from "@/lib/worker-runtime"

export function useWorkerDeployments(worker: Worker, active: boolean) {
  const agents = useQueries({
    queries: worker.agentIds.map((id) => ({
      ...agentDetailOptions(id),
      enabled: active,
    })),
  })
  const reports = useQueries({
    queries: worker.agentIds.map((id) => ({
      ...workerRuntimeOptions(worker.workerId!, id),
      enabled: active,
    })),
  })
  return worker.agentIds.map((id, index) => ({
    id,
    agent: agents[index].data?.agent,
    agentError: agents[index].error,
    report: reports[index].data,
    status: getWorkerRuntimeStatus(
      reports[index].data,
      worker.version,
      reports[index].isError || agents[index].isError,
      agents[index].data?.agent?.connection
    ),
  }))
}
export function useWorkerServices(workerId: string, active: boolean) {
  const ingresses = useQuery({
    ...workerIngressOptions(workerId),
    enabled: active,
  })
  const proxies = ingresses.data?.proxies ?? []
  const clientIds = [...new Set(proxies.map((proxy) => proxy.frpClientId))]
  const clients = useQueries({
    queries: clientIds.map((id) => ({
      ...frpClientDetailOptions(id),
      enabled: active,
    })),
  })
  const clientRecords = clients.flatMap((query) =>
    query.data?.client ? [query.data.client] : []
  )
  const serverIds = [
    ...new Set(
      clientRecords.flatMap((client) =>
        client.frpServerId ? [client.frpServerId] : []
      )
    ),
  ]
  const servers = useQueries({
    queries: serverIds.map((id) => ({
      ...serviceIngressOptions(id),
      enabled: active,
    })),
  })
  const agentIds = [
    ...new Set(
      clientRecords.flatMap((client) =>
        client.agentId ? [client.agentId] : []
      )
    ),
  ]
  const agents = useQueries({
    queries: agentIds.map((id) => ({
      ...agentDetailOptions(id),
      enabled: active,
    })),
  })
  const reports = useQueries({
    queries: clientRecords.map((client) =>
      frpClientReportOptions(
        client.agentId ?? "",
        client.frpClientId,
        agents[agentIds.indexOf(client.agentId ?? "")],
        active
      )
    ),
  })
  return {
    ingresses,
    error:
      ingresses.error ||
      clients.find((q) => q.error)?.error ||
      servers.find((q) => q.error)?.error ||
      agents.find((q) => q.error)?.error ||
      reports.find((q) => q.error)?.error,
    loading:
      ingresses.isPending ||
      clients.some((q) => q.isPending) ||
      servers.some((q) => q.isPending) ||
      agents.some((q) => q.isPending),
    retry: async () => {
      await Promise.all(
        [ingresses, ...clients, ...servers, ...agents, ...reports]
          .filter((query) => query.isError)
          .map((query) => query.refetch())
      )
    },
    services: proxies.map((proxy) => {
      const clientIndex = clientRecords.findIndex(
        (client) => client.frpClientId === proxy.frpClientId
      )
      const client = clientRecords[clientIndex]
      const agentIndex = agentIds.indexOf(client?.agentId ?? "")
      const agent = agents[agentIndex]?.data?.agent
      const serverQuery = servers[serverIds.indexOf(client?.frpServerId ?? "")]
      const server = serverQuery?.isError
        ? undefined
        : serverQuery?.data?.server
      const report = reports[clientIndex]
      return {
        proxy,
        client,
        server,
        agent,
        display: client
          ? getServiceRuntimeDisplay(
              proxy,
              client,
              report?.data,
              agent,
              report?.isError ||
                agents[agentIndex]?.isError ||
                ingresses.isError ||
                clients[clientIds.indexOf(proxy.frpClientId)]?.isError
            )
          : undefined,
      }
    }),
  }
}
