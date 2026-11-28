import {
  useQueries,
  type QueryKey,
  type UseQueryOptions,
} from "@tanstack/react-query"
import {
  readDeleteImpact,
  willReclaimConnector,
  type DeleteDependentGroup,
  type DeleteImpact,
} from "../delete-impact"
import type { ListQuery } from "../list-query"
import type { FRPClientInfo, FRPClientProxyInfo } from "../pb/types_frp"
import type { WireGuardConfig } from "../pb/types_wg"
import { memberName, memberURL } from "../wireguard-connections"
import { endpointURI } from "../wireguard-configuration"
import { visitorEditorPath } from "../frp-visitor"
import {
  frpClientListOptions,
  frpClientProxiesOptions,
  frpClientVisitorsOptions,
} from "./frp-client"
import { frpServerListOptions } from "./frp-server"
import {
  interfaceEndpointsOptions,
  networkLinksOptions,
  networkMembersOptions,
} from "./wireguard"
import { workerAgentListOptions, workerIngressOptions } from "./worker"

export type DeleteTarget =
  | { kind: "agent"; id: string }
  | { kind: "gateway"; id: string }
  | { kind: "connector"; client: FRPClientInfo }
  | { kind: "service"; client: FRPClientInfo } // 所属连接器
  | { kind: "worker"; id: string }
  | { kind: "wgNetwork"; id: string } // network uuid
  | { kind: "wgInterface"; config: WireGuardConfig }
export type DeleteImpactState = {
  impact?: DeleteImpact
  reclaimedConnector?: string // 删除服务时会被一并回收的连接器名称
  isPending: boolean
  error: unknown
  refetch(): void
}

// ListQuery 只允许 10/20/50/100；弹窗只显示前 5 个名称，数量取响应里的 total
const firstPage: ListQuery = { page: 1, pageSize: 10, keyword: "" }

function detail(path: string, id: string) {
  return `${path}?id=${encodeURIComponent(id)}`
}
function connectorGroup(response: {
  clients: FRPClientInfo[]
  total: bigint
}): DeleteDependentGroup {
  return {
    kind: "connector",
    items: response.clients.map((client) => ({
      name: client.name,
      to: detail("/frp/clients/detail", client.frpClientId),
    })),
    total: Number(response.total),
  }
}
function serviceGroup(response: {
  proxies: FRPClientProxyInfo[]
}): DeleteDependentGroup {
  return {
    kind: "service",
    items: response.proxies.map((proxy) => ({
      name: proxy.name,
      to: detail("/services/detail", proxy.frpClientProxyId),
    })),
    total: response.proxies.length,
  }
}
function interfaceGroup(members: WireGuardConfig[]): DeleteDependentGroup {
  return {
    kind: "wgInterface",
    items: members.map((member) => ({
      name: memberName(member),
      to: memberURL(member.uuid),
    })),
    total: members.length,
  }
}

// 各来源的原始数据类型不同；select 把它们读成同一种依赖分组后，
// 擦掉原始数据类型，一次 useQueries 就能取完
function dependents<TQueryFnData, TQueryKey extends QueryKey>(
  options: UseQueryOptions<TQueryFnData, Error, TQueryFnData, TQueryKey>,
  select: (data: TQueryFnData) => DeleteDependentGroup
) {
  return { ...options, select } as UseQueryOptions<
    unknown,
    Error,
    DeleteDependentGroup
  >
}

function impactSources(target: DeleteTarget) {
  switch (target.kind) {
    case "agent":
      return [
        dependents(
          frpServerListOptions(firstPage, [target.id]),
          (response): DeleteDependentGroup => ({
            kind: "gateway",
            items: response.servers.map((server) => ({
              name: server.name,
              to: detail("/frp/servers/detail", server.frpServerId),
            })),
            total: Number(response.total),
          })
        ),
        dependents(
          frpClientListOptions(firstPage, [target.id]),
          connectorGroup
        ),
        dependents(networkMembersOptions(undefined, target.id), interfaceGroup),
        dependents(
          workerAgentListOptions(target.id),
          (workers): DeleteDependentGroup => ({
            kind: "worker",
            items: workers.map((worker) => ({
              name: worker.name || worker.workerId!,
              to: detail("/workers/detail", worker.workerId!),
            })),
            total: workers.length,
          })
        ),
      ]
    case "gateway":
      return [
        dependents(
          frpClientListOptions(firstPage, [], [target.id]),
          connectorGroup
        ),
      ]
    case "connector":
    case "service": {
      const { frpClientId, version } = target.client
      return [
        dependents(frpClientProxiesOptions(frpClientId, version), serviceGroup),
        dependents(
          frpClientVisitorsOptions(frpClientId, version),
          (response): DeleteDependentGroup => ({
            kind: "visitor",
            items: response.visitors.map((visitor) => ({
              name: visitor.name,
              // 弹窗会补上 returnTo，所以以这个连接器自己的详情地址为当前页：只加 tab 和 visitorId
              to: visitorEditorPath(
                {
                  pathname: "/frp/clients/detail",
                  search: `?id=${encodeURIComponent(frpClientId)}`,
                },
                frpClientId,
                visitor.frpClientVisitorId
              ),
            })),
            total: response.visitors.length,
          })
        ),
      ]
    }
    case "worker":
      return [dependents(workerIngressOptions(target.id), serviceGroup)]
    case "wgNetwork":
      return [dependents(networkMembersOptions(target.id), interfaceGroup)]
    case "wgInterface": {
      const { uuid, networkUuid } = target.config
      const page = (tab: string) => `${memberURL(uuid)}&tab=${tab}`
      return [
        dependents(
          interfaceEndpointsOptions(uuid),
          (endpoints): DeleteDependentGroup => ({
            kind: "endpoint",
            items: endpoints.map((endpoint) => ({
              name: endpointURI(endpoint),
              to: page("access"),
            })),
            total: endpoints.length,
          })
        ),
        dependents(
          networkLinksOptions(networkUuid),
          (links): DeleteDependentGroup => {
            const own = links.filter(
              (link) =>
                link.fromWireguardUuid === uuid || link.toWireguardUuid === uuid
            )
            return {
              kind: "wgLink",
              items: own.map((link) => ({
                name: `${link.fromDisplayName} → ${link.toDisplayName}`,
                to: page("connections"),
              })),
              total: own.length,
            }
          }
        ),
      ]
    }
  }
}

const impactModes = {
  agent: "blocked",
  gateway: "blocked",
  connector: "cascade",
  worker: "cascade",
  wgNetwork: "cascade",
  wgInterface: "cascade",
} as const

// target 为 undefined 时不发请求，返回 { isPending: false, error: undefined }
export function useDeleteImpact(
  target: DeleteTarget | undefined
): DeleteImpactState {
  const results = useQueries({
    queries: target ? impactSources(target) : [],
  })
  // 未启用的查询（例如接口没有所属网络）不重试、不等待，也不计入依赖
  const enabled = results.filter((result) => result.isEnabled)
  const refetch = () => enabled.forEach((result) => void result.refetch())
  if (!target) return { isPending: false, error: undefined, refetch }
  const isPending = enabled.some((result) => result.isPending)
  const error = enabled.find((result) => result.error)?.error
  if (isPending || error) return { isPending, error, refetch }
  const groups = enabled.map((result) => result.data!)
  if (target.kind === "service") {
    const total = (kind: DeleteDependentGroup["kind"]) =>
      groups.find((group) => group.kind === kind)?.total ?? 0
    return {
      impact: { mode: "free", dependents: [], total: 0 },
      reclaimedConnector: willReclaimConnector(
        target.client,
        total("service"),
        total("visitor")
      )
        ? target.client.name
        : undefined,
      isPending,
      error,
      refetch,
    }
  }
  return {
    impact: readDeleteImpact(impactModes[target.kind], groups),
    isPending,
    error,
    refetch,
  }
}
