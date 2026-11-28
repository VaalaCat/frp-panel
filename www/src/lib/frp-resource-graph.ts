import type { TFunction } from "i18next"
import { ListFRPClientProxiesRequest } from "./pb/api_frp"
import type { Worker } from "./pb/common"
import type { AgentInfo } from "./pb/types_agent"
import { connectorProxiesPath } from "./frp-visitor"
import {
  FRPConfigMode,
  type FRPClientInfo,
  type FRPClientProxyInfo,
  type FRPServerInfo,
} from "./pb/types_frp"

export type RuntimeGraphCurrent = {
  kind: "agent" | "gateway" | "connector" | "service" | "worker"
  id: string
}

export type RuntimeGraphWorkerPlacement = {
  /** `worker:${workerId}@${agentId}`：同一个 Worker 在每个部署节点里各画一次。 */
  id: string
  worker: Worker
  /** 没有部署节点的 Worker 没有；它画在任何节点框外。 */
  agentId?: string
  known?: AgentInfo
}

function placement(
  worker: Worker,
  agentId?: string,
  known?: AgentInfo
): RuntimeGraphWorkerPlacement {
  return {
    id: `worker:${worker.workerId}${agentId ? `@${agentId}` : ""}`,
    worker,
    agentId,
    known,
  }
}

/**
 * 节点详情：当前节点上的每个 Worker 各一个，known 为当前节点；
 * Worker 详情：当前 Worker 的每个部署节点各一个，按 worker.agentIds 生成，不等节点详情返回；
 * 没有部署节点时仍画一个不属于任何节点的 Worker；
 * 其他详情：空。
 */
export function runtimeGraphWorkerPlacements(
  current: RuntimeGraphCurrent,
  workers: readonly Worker[],
  agent?: AgentInfo
): RuntimeGraphWorkerPlacement[] {
  if (current.kind === "agent")
    return agent
      ? workers.map((worker) => placement(worker, agent.agentId, agent))
      : []
  if (current.kind === "worker") {
    const worker = workers.find(
      (candidate) => candidate.workerId === current.id
    )
    if (!worker) return []
    return worker.agentIds.length
      ? worker.agentIds.map((agentId) => placement(worker, agentId))
      : [placement(worker)]
  }
  return []
}

/** Worker 服务转发到同一个 Worker、服务所属连接器的节点上的那一个。 */
export function findWorkerPlacement(
  placements: readonly RuntimeGraphWorkerPlacement[],
  workerId: string | undefined,
  agentId: string | undefined
) {
  if (!workerId || !agentId) return undefined
  return placements.find(
    (candidate) =>
      candidate.worker.workerId === workerId && candidate.agentId === agentId
  )
}

export type RuntimeGraphServiceScope =
  | {
      kind: "connector"
      id: string
      name: string
      request: ListFRPClientProxiesRequest
    }
  | { kind: "gateway"; id: string; request: ListFRPClientProxiesRequest }

/**
 * 没有直接给出服务时，每个非原文连接器查一页；每个关联网关查一页。
 * 都是第 1 页、每页 10 个，图里最多画前 6 个。
 */
export function runtimeGraphServiceScopes(
  connectors: readonly FRPClientInfo[],
  gatewayIds: readonly string[],
  servicesProvided: boolean
): RuntimeGraphServiceScope[] {
  return [
    ...(servicesProvided
      ? []
      : connectors
          .filter(
            (client) => client.configMode !== FRPConfigMode.FRP_CONFIG_MODE_RAW
          )
          .map((client): RuntimeGraphServiceScope => ({
            kind: "connector",
            id: client.frpClientId,
            name: client.name,
            request: ListFRPClientProxiesRequest.create({
              frpClientId: client.frpClientId,
              page: 1,
              pageSize: 10,
            }),
          }))),
    ...gatewayIds.map((id): RuntimeGraphServiceScope => ({
      kind: "gateway",
      id,
      request: ListFRPClientProxiesRequest.create({
        frpServerIds: [id],
        page: 1,
        pageSize: 10,
      }),
    })),
  ]
}

/**
 * 覆盖提示的开头「类型：名称」和「查看全部」的去向：
 * 连接器去服务页签，网关去按网关筛选的服务列表。网关详情还没返回时，名称用 ID 前 8 位。
 */
export function runtimeGraphScopeCoverage(
  scope: RuntimeGraphServiceScope,
  servers: readonly FRPServerInfo[],
  returnTo: string,
  t: TFunction
): { label: string; to: string } {
  if (scope.kind === "connector") {
    const search = returnTo.indexOf("?")
    return {
      label: `${t("runtimeGraph.entityLabel", { type: t("connector.singular") })}${scope.name}`,
      to: connectorProxiesPath(
        search < 0
          ? { pathname: returnTo, search: "" }
          : {
              pathname: returnTo.slice(0, search),
              search: returnTo.slice(search),
            },
        scope.id
      ),
    }
  }
  const name =
    servers.find((server) => server.frpServerId === scope.id)?.name ||
    scope.id.slice(0, 8)
  return {
    label: `${t("runtimeGraph.entityLabel", { type: t("service.ingress") })}${name}`,
    to: `/services?serverId=${encodeURIComponent(scope.id)}&returnTo=${encodeURIComponent(returnTo)}`,
  }
}

/**
 * 作为主服务画出的服务：详情页给出了服务就用给出的；
 * 连接器详情只画自己的服务，网关范围的服务只用于覆盖提示；其余每个范围画前 6 个。
 */
export function runtimeGraphPrimaryServices(
  current: RuntimeGraphCurrent,
  provided: readonly FRPClientProxyInfo[] | undefined,
  listed: readonly {
    scope: RuntimeGraphServiceScope
    proxies: readonly FRPClientProxyInfo[]
  }[]
): FRPClientProxyInfo[] {
  if (provided) return [...provided]
  return [
    ...new Map(
      listed
        .filter(
          ({ scope }) =>
            current.kind !== "connector" || scope.kind === "connector"
        )
        .flatMap(({ proxies }) => proxies.slice(0, 6))
        .map((proxy) => [proxy.frpClientProxyId, proxy])
    ).values(),
  ]
}

/**
 * 覆盖提示里「图中展示」的数量：这个范围的服务里实际画在图中的个数，
 * 包括因为访问者指向而补画的私有服务，不包括没画出来的列表项。
 * 网关范围里，所属连接器还没返回的服务靠它自己的查询结果归属。
 */
export function runtimeGraphScopeShown(
  scope: RuntimeGraphServiceScope,
  listed: readonly FRPClientProxyInfo[],
  drawn: readonly FRPClientProxyInfo[],
  clients: readonly FRPClientInfo[]
): number {
  if (scope.kind === "connector")
    return drawn.filter((service) => service.frpClientId === scope.id).length
  const listedIds = new Set(listed.map((service) => service.frpClientProxyId))
  return drawn.filter(
    (service) =>
      listedIds.has(service.frpClientProxyId) ||
      clients.find((client) => client.frpClientId === service.frpClientId)
        ?.frpServerId === scope.id
  ).length
}

/**
 * 服务访问地址要用带结构化投影的网关数据（和服务列表一样，见 serviceIngressOptions）：
 * 图里找不到的网关，以及页面给的原文模式网关（它的 serverConfigJson 没有端口），都要经这条查询取。
 * 页面给的结构化网关已经够用，不再多发一次。
 */
export function runtimeGraphGatewayIdsToLoad(
  gatewayIds: readonly string[],
  given: readonly FRPServerInfo[]
): string[] {
  return [...new Set(gatewayIds)].filter((id) => {
    const server = given.find((candidate) => candidate.frpServerId === id)
    return !server || server.configMode === FRPConfigMode.FRP_CONFIG_MODE_RAW
  })
}

/** 查到的网关数据替换页面给的同一个网关；查询还没返回或失败时仍用页面给的。 */
export function mergeRuntimeGraphGateways(
  given: readonly FRPServerInfo[],
  loaded: readonly FRPServerInfo[]
): FRPServerInfo[] {
  const loadedById = new Map(
    loaded.map((server) => [server.frpServerId, server])
  )
  const merged = given.map(
    (server) => loadedById.get(server.frpServerId) ?? server
  )
  return [
    ...merged,
    ...loaded.filter(
      (server) => !given.some((item) => item.frpServerId === server.frpServerId)
    ),
  ]
}
