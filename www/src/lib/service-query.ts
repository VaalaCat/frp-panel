import { listSortFields, readListQuery, writeListQuery } from "./list-query"
import type { ListQuery } from "./list-query"
import { serviceProtocols } from "./service-config"
import type { ServiceProtocol } from "./service-config"
export type ServiceListQuery = ListQuery & {
  protocol: "" | ServiceProtocol
  clientId: string
  agentIds: string[]
  serverIds: string[]
}
export function readServiceListQuery(
  params: URLSearchParams,
  prefix = ""
): ServiceListQuery {
  const protocol = params.get(prefix + "protocol")
  return {
    ...readListQuery(params, prefix, listSortFields.services),
    protocol: (serviceProtocols as readonly (string | null)[]).includes(
      protocol
    )
      ? (protocol as ServiceProtocol)
      : "",
    clientId: params.get(prefix + "clientId") ?? "",
    agentIds: [...new Set(params.getAll(prefix + "agentId").filter(Boolean))],
    serverIds: [...new Set(params.getAll(prefix + "serverId").filter(Boolean))],
  }
}
export function writeServiceListQuery(
  params: URLSearchParams,
  query: ServiceListQuery,
  prefix = ""
): URLSearchParams {
  const old = readServiceListQuery(params, prefix)
  const changed =
    old.clientId !== query.clientId ||
    old.keyword !== query.keyword ||
    old.protocol !== query.protocol ||
    JSON.stringify(old.agentIds) !== JSON.stringify(query.agentIds) ||
    JSON.stringify(old.serverIds) !== JSON.stringify(query.serverIds)
  const result = writeListQuery(
    params,
    {
      ...query,
      page: changed ? 1 : query.page,
    },
    prefix
  )
  if (query.clientId) result.set(prefix + "clientId", query.clientId)
  else result.delete(prefix + "clientId")
  if (query.protocol) result.set(prefix + "protocol", query.protocol)
  else result.delete(prefix + "protocol")
  for (const [key, values] of [
    ["agentId", query.agentIds],
    ["serverId", query.serverIds],
  ] as const) {
    result.delete(prefix + key)
    for (const value of values) result.append(prefix + key, value)
  }
  return result
}
