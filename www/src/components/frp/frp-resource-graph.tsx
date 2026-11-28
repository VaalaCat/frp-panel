import { useQueries, useQuery } from "@tanstack/react-query"
import { useLocation } from "react-router"
import { useTranslation } from "react-i18next"
import { entityIcons } from "@/lib/entity-icons"
import type { AgentInfo } from "@/lib/pb/types_agent"
import type { Worker } from "@/lib/pb/common"
import type { WireGuardConfig } from "@/lib/pb/types_wg"
import type {
  FRPClientInfo,
  FRPServerInfo,
  FRPClientProxyInfo,
  FRPClientVisitorInfo,
} from "@/lib/pb/types_frp"
import { FRPConfigMode } from "@/lib/pb/types_frp"
import { ListFRPClientProxiesRequest } from "@/lib/pb/api_frp"
import type {
  ServiceRuntimeDisplay,
  getServiceAccessPoints,
} from "@/lib/service-runtime"
import {
  frpClientAllOptions,
  frpClientDetailOptions,
  frpClientVisitorsOptions,
} from "@/lib/query/frp-client"
import { serviceIngressOptions, serviceListOptions } from "@/lib/query/service"
import { usePageVisible } from "@/lib/query/visibility"
import { runtimeGraphHostId } from "@/lib/runtime-graph-layout"
import {
  findWorkerPlacement,
  mergeRuntimeGraphGateways,
  runtimeGraphGatewayIdsToLoad,
  runtimeGraphPrimaryServices,
  runtimeGraphScopeCoverage,
  runtimeGraphScopeShown,
  runtimeGraphServiceScopes,
  runtimeGraphWorkerPlacements,
  type RuntimeGraphCurrent,
} from "@/lib/frp-resource-graph"
import {
  RuntimeGraph,
  RuntimeGraphNode,
  RuntimeGraphCoverage,
  type RuntimeGraphPath,
} from "@/components/base/runtime-graph"
import type {
  RuntimeFlowNode,
  RuntimeFlowEdge,
} from "@/components/base/runtime-flow"
import {
  AgentGraphHost,
  AgentGraphDetails,
} from "@/components/agent/agent-graph-node"
import {
  FRPClientGraphNode,
  FRPServerGraphNode,
  FRPGraphDetails,
  ConnectorTargetGraphNode,
} from "./frp-graph-node"
import {
  ServiceGraphNode,
  ServiceGraphDetails,
  ServiceAccessGraphNode,
  ServiceTargetGraphNode,
} from "@/components/service/service-graph-node"
import { RequestError } from "@/components/base/request-error"
import { Skeleton } from "@/components/ui/skeleton"
import { readFRPClientTunnelTarget } from "@/lib/frp-client-config"
import {
  readFRPVisitorConfig,
  readFRPVisitorTargetName,
  resolveFRPVisitorTarget,
} from "@/lib/frp-visitor"
import {
  FRPVisitorGraphNode,
  FRPVisitorGraphDetails,
  FRPVisitorAccessGraphNode,
} from "./frp-visitor-graph-node"
import {
  WorkerGraphNode,
  WorkerGraphDetails,
} from "@/components/worker/worker-graph-node"
import {
  InterfaceGraphNode,
  InterfaceGraphDetails,
} from "@/components/wireguard/interface-graph-node"
import { memberURL } from "@/lib/wireguard-connections"

export function FRPResourceGraph({
  gateways = [],
  connectors = [],
  workers = [],
  interfaces = [],
  workersFresh = true,
  interfacesFresh = true,
  services: providedServices,
  current,
  agent,
  active,
  serviceDisplay,
  accessPoints,
}: {
  gateways?: FRPServerInfo[]
  connectors?: FRPClientInfo[]
  workers?: Worker[]
  interfaces?: WireGuardConfig[]
  workersFresh?: boolean
  interfacesFresh?: boolean
  services?: FRPClientProxyInfo[]
  current: RuntimeGraphCurrent
  agent?: AgentInfo
  active: boolean
  serviceDisplay?: ServiceRuntimeDisplay
  accessPoints?: ReturnType<typeof getServiceAccessPoints>
}) {
  const { t } = useTranslation()
  const location = useLocation()
  const visible = usePageVisible()
  const enabled = active && visible
  const relatedGatewayIds = [
    ...new Set([
      ...gateways.map((server) => server.frpServerId),
      ...connectors.flatMap((client) =>
        client.frpServerId ? [client.frpServerId] : []
      ),
    ]),
  ]
  const relatedConnectors = useQuery({
    ...frpClientAllOptions(),
    enabled: enabled && relatedGatewayIds.length > 0,
    refetchInterval: 5000,
  })
  const gatewayClients = (relatedConnectors.data?.clients ?? []).filter(
    (client) =>
      client.frpServerId && relatedGatewayIds.includes(client.frpServerId)
  )
  const knownClients = [
    ...new Map(
      [...gatewayClients.slice(0, 6), ...connectors].map((client) => [
        client.frpClientId,
        client,
      ])
    ).values(),
  ]
  const serviceScopes = runtimeGraphServiceScopes(
    connectors,
    relatedGatewayIds,
    !!providedServices
  )
  const serviceQueries = useQueries({
    queries: serviceScopes.map((scope) => ({
      ...serviceListOptions(scope.request),
      enabled,
      refetchInterval: 5000,
    })),
  })
  const listedServices = serviceScopes.map((scope, index) => ({
    scope,
    proxies: serviceQueries[index].data?.proxies ?? [],
  }))
  const availableServices = [
    ...new Map(
      [
        ...(providedServices ?? []),
        ...listedServices.flatMap(({ proxies }) => proxies.slice(0, 6)),
      ].map((proxy) => [proxy.frpClientProxyId, proxy])
    ).values(),
  ]
  const missingClientIds = [
    ...new Set(availableServices.map((proxy) => proxy.frpClientId)),
  ].filter((id) => !knownClients.some((client) => client.frpClientId === id))
  const clientQueries = useQueries({
    queries: missingClientIds.map((id) => ({
      ...frpClientDetailOptions(id),
      enabled,
      refetchInterval: 5000,
    })),
  })
  const displayClients = [
    ...knownClients,
    ...clientQueries.flatMap((query) =>
      query.data?.client ? [query.data.client] : []
    ),
  ]
  const clients = [
    ...new Map(
      [...gatewayClients, ...displayClients].map((client) => [
        client.frpClientId,
        client,
      ])
    ).values(),
  ]
  // 网关用服务列表同一条查询（serviceIngressOptions），服务访问地址才和列表一致。
  const gatewayQueries = useQueries({
    queries: runtimeGraphGatewayIdsToLoad(
      clients.flatMap((client) =>
        client.frpServerId ? [client.frpServerId] : []
      ),
      gateways
    ).map((id) => ({
      ...serviceIngressOptions(id),
      enabled,
      refetchInterval: 5000,
    })),
  })
  const servers = mergeRuntimeGraphGateways(
    gateways,
    gatewayQueries.flatMap((query) =>
      query.data?.server ? [query.data.server] : []
    )
  )
  const visitorClients = displayClients.filter(
    (client) => client.configMode !== FRPConfigMode.FRP_CONFIG_MODE_RAW
  )
  const visitorQueries = useQueries({
    queries: visitorClients.map((client) => ({
      ...frpClientVisitorsOptions(client.frpClientId, client.version),
      enabled,
      refetchInterval: 5000,
    })),
  })
  const availableVisitors = visitorQueries.flatMap(
    (query) => query.data?.visitors ?? []
  )
  const visitorTargetScope = (visitor: FRPClientVisitorInfo) => {
    const client = clients.find(
      (candidate) => candidate.frpClientId === visitor.frpClientId
    )
    const { serverName } = readFRPVisitorConfig(visitor)
    return client?.frpServerId && serverName
      ? {
          gatewayId: client.frpServerId,
          name: serverName,
          protocol: visitor.visitorType,
        }
      : undefined
  }
  const targetScopes = [
    ...new Map(
      availableVisitors.flatMap((visitor) => {
        const scope = visitorTargetScope(visitor)
        return scope ? [[JSON.stringify(scope), scope] as const] : []
      })
    ).values(),
  ]
  const targetQueries = useQueries({
    queries: targetScopes.map((scope) => ({
      ...serviceListOptions(
        ListFRPClientProxiesRequest.create({
          frpServerIds: [scope.gatewayId],
          keyword: scope.name,
          proxyType: scope.protocol,
          page: 1,
          pageSize: 100,
        })
      ),
      enabled,
      refetchInterval: 5000,
    })),
  })
  const visitorTargets = new Map(
    availableVisitors.map((visitor) => {
      const scope = visitorTargetScope(visitor)
      const query =
        targetQueries[
          targetScopes.findIndex(
            (candidate) =>
              candidate.gatewayId === scope?.gatewayId &&
              candidate.name === scope?.name &&
              candidate.protocol === scope?.protocol
          )
        ]
      // ponytail: 目标候选最多查 100 条；超限保持未确认，需要时再按目标分页。
      const complete =
        relatedConnectors.isSuccess &&
        visitorQueries[
          visitorClients.findIndex(
            (client) => client.frpClientId === visitor.frpClientId
          )
        ]?.isSuccess &&
        query?.isSuccess &&
        BigInt(query.data.proxies.length) >= query.data.total
      return [
        visitor.frpClientVisitorId,
        complete
          ? resolveFRPVisitorTarget(
              visitor,
              clients.find(
                (client) => client.frpClientId === visitor.frpClientId
              ),
              query.data.proxies,
              clients
            )
          : undefined,
      ] as const
    })
  )
  const primaryServices = runtimeGraphPrimaryServices(
    current,
    providedServices,
    listedServices
  )
  const primaryClientIds = new Set([
    ...connectors.map((client) => client.frpClientId),
    ...primaryServices.map((proxy) => proxy.frpClientId),
  ])
  // 服务和 Worker 详情只画指向图中服务的访问者，不画同一连接器下的其他访问者。
  const visitorsByConnector =
    current.kind !== "service" && current.kind !== "worker"
  const visitors = availableVisitors.filter(
    (visitor) =>
      (visitorsByConnector && primaryClientIds.has(visitor.frpClientId)) ||
      primaryServices.some(
        (service) =>
          service.frpClientProxyId ===
          visitorTargets.get(visitor.frpClientVisitorId)?.frpClientProxyId
      ) ||
      (current.kind === "gateway" &&
        clients.find((client) => client.frpClientId === visitor.frpClientId)
          ?.frpServerId === current.id)
  )
  const services = [
    ...new Map(
      [
        ...primaryServices,
        ...visitors.flatMap((visitor) =>
          visitorTargets.get(visitor.frpClientVisitorId)
            ? [visitorTargets.get(visitor.frpClientVisitorId)!]
            : []
        ),
      ].map((service) => [service.frpClientProxyId, service])
    ).values(),
  ]
  const workerPlacements = runtimeGraphWorkerPlacements(current, workers, agent)
  // Worker 详情的当前资源是第一个部署里的 Worker。
  const currentId =
    current.kind === "worker" && workerPlacements.length
      ? workerPlacements[0].id
      : `${current.kind}:${current.id}`
  const returnTo = encodeURIComponent(location.pathname + location.search)

  function assembleGraph(
    proxy?: FRPClientProxyInfo,
    visitor?: FRPClientVisitorInfo
  ): {
    nodes: RuntimeFlowNode[]
    edges: RuntimeFlowEdge[]
  } {
    const nodes: RuntimeFlowNode[] = [],
      edges: RuntimeFlowEdge[] = []
    const pathView = !!proxy || !!visitor
    const clientIds = pathView
      ? [
          ...new Set([
            ...(proxy ? [proxy.frpClientId] : []),
            ...(visitor ? [visitor.frpClientId] : []),
          ]),
        ]
      : [
          ...new Set([
            ...connectors.map((client) => client.frpClientId),
            ...services.map((service) => service.frpClientId),
            ...visitors.map((candidate) => candidate.frpClientId),
          ]),
        ]
    const graphClients = clients.filter((client) =>
      clientIds.includes(client.frpClientId)
    )
    const graphServices = proxy ? [proxy] : visitor ? [] : services
    const graphVisitors = visitor ? [visitor] : proxy ? [] : visitors
    const workerTarget =
      proxy &&
      findWorkerPlacement(
        workerPlacements,
        proxy.workerId,
        clients.find((client) => client.frpClientId === proxy.frpClientId)
          ?.agentId
      )
    const graphWorkers = pathView
      ? workerTarget
        ? [workerTarget]
        : []
      : workerPlacements
    const gatewayIds = pathView
      ? graphClients.flatMap((client) =>
          client.frpServerId ? [client.frpServerId] : []
        )
      : [
          ...new Set([
            ...servers.map((server) => server.frpServerId),
            ...graphClients.flatMap((client) =>
              client.frpServerId ? [client.frpServerId] : []
            ),
          ]),
        ]
    const addHost = (
      agentId: string | undefined,
      instanceId: string,
      column: number,
      unknown = false
    ) => {
      const id = runtimeGraphHostId(agentId, instanceId)
      const selected = id === currentId
      nodes.push({
        id,
        kind: "host",
        column,
        current: selected,
        external: !agentId && !unknown,
        label: t(
          agentId
            ? "runtimeGraph.node"
            : unknown
              ? "runtimeGraph.unresolved"
              : "runtimeGraph.external"
        ),
        content: (
          <AgentGraphHost
            agentId={agentId}
            active={active}
            known={agent?.agentId === agentId ? agent : undefined}
            unknown={unknown}
            selected={selected}
          />
        ),
        details: (
          <AgentGraphDetails
            agentId={agentId}
            active={active}
            known={agent?.agentId === agentId ? agent : undefined}
            unknown={unknown}
          />
        ),
      })
      return id
    }
    if (agent && !pathView) addHost(agent.agentId, agent.agentId, 0)
    const resourceNodes: RuntimeFlowNode[] = [
      ...graphWorkers.map((placement): RuntimeFlowNode => {
        const { worker, agentId, known } = placement
        const selected = placement.id === currentId
        const column = pathView ? (visitor ? 4 : 3) : 2
        // 没有部署节点的 Worker 不属于任何节点框。
        const parentId = agentId
          ? addHost(agentId, placement.id, column)
          : undefined
        return {
          id: placement.id,
          parentId,
          kind: "entity",
          column,
          current: selected,
          label: "Worker",
          content: (
            <WorkerGraphNode
              worker={worker}
              agentId={agentId}
              known={known}
              active={active && workersFresh}
              selected={selected}
              to={
                current.kind === "worker"
                  ? undefined
                  : `/workers/detail?id=${encodeURIComponent(worker.workerId!)}&returnTo=${returnTo}`
              }
            />
          ),
          details: (
            <WorkerGraphDetails
              worker={worker}
              agentId={agentId}
              known={known}
              active={active && workersFresh}
            />
          ),
        }
      }),
      ...(agent && !pathView
        ? interfaces.map((config): RuntimeFlowNode => {
            const id = `interface:${config.uuid}`
            const parentId = addHost(agent.agentId, id, 0)
            return {
              id,
              parentId,
              kind: "entity",
              column: 0,
              label: t("wg.interfaces"),
              content: (
                <InterfaceGraphNode
                  config={config}
                  agent={agent}
                  active={active && interfacesFresh}
                  to={`${memberURL(config.uuid)}&returnTo=${returnTo}`}
                />
              ),
              details: (
                <InterfaceGraphDetails
                  config={config}
                  agent={agent}
                  active={active && interfacesFresh}
                />
              ),
            }
          })
        : []),
    ]
    for (const gatewayId of gatewayIds) {
      const server = servers.find(
        (candidate) => candidate.frpServerId === gatewayId
      )
      const id = `gateway:${gatewayId}`,
        selected = id === currentId
      const column = pathView ? (visitor ? 2 : 1) : 0
      const parentId = addHost(server?.agentId, id, column, !server)
      nodes.push({
        id,
        parentId,
        kind: "entity",
        column,
        current: selected,
        label: t("service.ingress"),
        content: server ? (
          <FRPServerGraphNode
            server={server}
            active={active}
            selected={selected}
          />
        ) : (
          <RuntimeGraphNode
            icon={entityIcons.gateway}
            label={t("service.ingress")}
            name={t("common.unknown")}
            to={`/frp/servers/detail?id=${encodeURIComponent(gatewayId)}&returnTo=${returnTo}`}
          />
        ),
        details: server ? (
          <FRPGraphDetails instance={server} active={active} />
        ) : undefined,
      })
    }
    for (const clientId of clientIds) {
      const client = clients.find(
        (candidate) => candidate.frpClientId === clientId
      )
      const id = `connector:${clientId}`,
        selected = id === currentId
      const column = pathView
        ? visitor?.frpClientId === clientId
          ? 1
          : visitor
            ? 3
            : 2
        : 1
      const parentId = addHost(client?.agentId, id, column, !client)
      nodes.push({
        id,
        parentId,
        kind: "connector",
        column,
        current: selected,
        label: t("connector.singular"),
        content: client ? (
          <FRPClientGraphNode
            client={client}
            active={active}
            selected={selected}
          />
        ) : (
          <RuntimeGraphNode
            icon={entityIcons.connector}
            label={t("connector.singular")}
            name={t("common.unknown")}
            to={`/frp/clients/detail?id=${encodeURIComponent(clientId)}&returnTo=${returnTo}`}
          />
        ),
        details: client ? (
          <FRPGraphDetails
            instance={client}
            gateway={servers.find(
              (server) => server.frpServerId === client.frpServerId
            )}
            active={active}
          />
        ) : undefined,
      })
      const source = client?.frpServerId
        ? `gateway:${client.frpServerId}`
        : `tunnel:${clientId}`
      const knownTarget = client && readFRPClientTunnelTarget(client)
      // 资源关系只为具体地址创建端点；访问路径仍保留尚未解析的环节。
      if (client && !client.frpServerId && (knownTarget || pathView))
        nodes.push({
          id: source,
          kind: "endpoint",
          column: pathView ? (visitor ? 2 : 1) : 0,
          label: t("runtimeGraph.tunnelTarget"),
          content: client ? (
            <ConnectorTargetGraphNode client={client} />
          ) : (
            <RuntimeGraphNode label={t("runtimeGraph.tunnelTarget")}>
              {t("common.unknown")}
            </RuntimeGraphNode>
          ),
        })
      if (!pathView && client && (client.frpServerId || knownTarget))
        edges.push({
          source,
          target: id,
          kind: "configured",
          label: t("runtimeGraph.association"),
        })
    }
    for (const service of graphServices) {
      const client = clients.find(
        (candidate) => candidate.frpClientId === service.frpClientId
      )
      const server = servers.find(
        (candidate) => candidate.frpServerId === client?.frpServerId
      )
      const id = `service:${service.frpClientProxyId}`,
        selected = id === currentId
      const display = selected ? serviceDisplay : undefined
      nodes.push({
        id,
        parentId: `connector:${service.frpClientId}`,
        kind: "entity",
        column: pathView ? (visitor ? 3 : 2) : 1,
        current: selected,
        label: t("runtimeGraph.service"),
        content: (
          <ServiceGraphNode
            proxy={service}
            client={client}
            active={active}
            display={display}
            selected={selected}
            to={`/services/detail?id=${encodeURIComponent(service.frpClientProxyId)}&returnTo=${returnTo}`}
          />
        ),
        details: (
          <ServiceGraphDetails
            proxy={service}
            client={client}
            server={server}
            active={active}
            display={display}
          />
        ),
      })
      const workerPlacement = pathView
        ? undefined
        : findWorkerPlacement(graphWorkers, service.workerId, client?.agentId)
      if (workerPlacement)
        edges.push({
          source: id,
          target: workerPlacement.id,
          kind: "configured",
          label: t("worker.functionTarget"),
        })
    }
    for (const candidate of graphVisitors) {
      const owner = clients.find(
        (client) => client.frpClientId === candidate.frpClientId
      )
      const target = visitorTargets.get(candidate.frpClientVisitorId)
      const id = `visitor:${candidate.frpClientVisitorId}`
      const targetId = target
        ? `service:${target.frpClientProxyId}`
        : `visitor-target:${candidate.frpClientVisitorId}`
      nodes.push({
        id,
        parentId: `connector:${candidate.frpClientId}`,
        kind: "entity",
        column: 1,
        label: t("runtimeGraph.visitor"),
        content: <FRPVisitorGraphNode visitor={candidate} />,
        details: (
          <FRPVisitorGraphDetails
            visitor={candidate}
            client={owner}
            target={target}
          />
        ),
      })
      if (!target)
        nodes.push({
          id: targetId,
          kind: "endpoint",
          column: pathView ? 3 : 2,
          label: t("runtimeGraph.privateService"),
          content: (
            <RuntimeGraphNode
              label={t("runtimeGraph.privateService")}
              name={
                readFRPVisitorTargetName(candidate, owner) ||
                t("common.unknown")
              }
              protocol={candidate.visitorType.toUpperCase()}
            >
              <span className="text-ui color-muted">
                {t("runtimeGraph.visitorTargetHint")}
              </span>
            </RuntimeGraphNode>
          ),
        })
      if (!pathView)
        edges.push({
          source: id,
          target: targetId,
          kind: "configured",
          label: t("runtimeGraph.privateAssociation"),
        })
    }
    if (visitor) {
      const owner = clients.find(
        (client) => client.frpClientId === visitor.frpClientId
      )
      const visitorId = `visitor:${visitor.frpClientVisitorId}`
      const targetId = proxy
        ? `service:${proxy.frpClientProxyId}`
        : `visitor-target:${visitor.frpClientVisitorId}`
      const gatewayId = owner?.frpServerId
        ? `gateway:${owner.frpServerId}`
        : `tunnel:${visitor.frpClientId}`
      nodes.push({
        id: "access",
        kind: "endpoint",
        column: 0,
        label: t("runtimeGraph.visitorListener"),
        content: <FRPVisitorAccessGraphNode visitor={visitor} />,
      })
      edges.push({
        source: "access",
        target: visitorId,
        kind: "request",
        label: t("runtimeGraph.receives"),
      })
      if (visitor.visitorType === "xtcp") {
        if (nodes.some((node) => node.id === gatewayId))
          edges.push({
            source: visitorId,
            target: gatewayId,
            kind: "configured",
            label: t("runtimeGraph.negotiates"),
          })
        edges.push({
          source: visitorId,
          target: targetId,
          kind: "request",
          label: t("runtimeGraph.peerAccess"),
        })
      } else if (nodes.some((node) => node.id === gatewayId)) {
        edges.push(
          {
            source: visitorId,
            target: gatewayId,
            kind: "request",
            label: t("runtimeGraph.privateAssociation"),
          },
          {
            source: gatewayId,
            target: targetId,
            kind: "request",
            label: t("runtimeGraph.tunnelForwards"),
          }
        )
      }
      if (proxy) {
        if (!workerTarget)
          nodes.push({
            id: "target",
            kind: "endpoint",
            column: 4,
            label: t("service.target"),
            content: <ServiceTargetGraphNode proxy={proxy} />,
          })
        edges.push({
          source: targetId,
          target: workerTarget ? workerTarget.id : "target",
          kind: "request",
          label: t("runtimeGraph.forwards"),
        })
      }
    } else if (proxy) {
      const client = graphClients[0]
      const server = servers.find(
        (candidate) => candidate.frpServerId === client?.frpServerId
      )
      const gatewayId = client?.frpServerId
        ? `gateway:${client.frpServerId}`
        : `tunnel:${proxy.frpClientId}`
      const serviceId = `service:${proxy.frpClientProxyId}`
      const display =
        current.kind === "service" && current.id === proxy.frpClientProxyId
          ? serviceDisplay
          : undefined
      const access = (
        <ServiceAccessGraphNode
          proxy={proxy}
          client={client}
          server={server}
          active={active}
          display={display}
          accessPoints={display ? accessPoints : undefined}
        />
      )
      const target = <ServiceTargetGraphNode proxy={proxy} server={server} />
      nodes.push({
        id: "access",
        kind: "endpoint",
        column: 0,
        content: access,
        label: t("service.publicAccess"),
      })
      if (!workerTarget)
        nodes.push({
          id: "target",
          kind: "endpoint",
          column: 3,
          content: target,
          label: t("service.target"),
        })
      edges.push(
        {
          source: "access",
          target: gatewayId,
          kind: "request",
          label: t("runtimeGraph.receives"),
        },
        {
          source: gatewayId,
          target: serviceId,
          kind: "request",
          label: t("runtimeGraph.tunnelForwards"),
        },
        {
          source: serviceId,
          target: workerTarget ? workerTarget.id : "target",
          kind: "request",
          label: t("runtimeGraph.forwards"),
        }
      )
    }
    return { nodes: [...nodes, ...resourceNodes], edges }
  }
  const graph = assembleGraph()
  const paths: RuntimeGraphPath[] = services
    .filter(
      (proxy) =>
        !["stcp", "sudp", "xtcp"].includes(proxy.proxyType) &&
        clients.some((client) => client.frpClientId === proxy.frpClientId)
    )
    .map((proxy) => ({
      id: `service:${proxy.frpClientProxyId}`,
      entityLabel: t("runtimeGraph.service"),
      name: proxy.name || t("common.unknown"),
      protocol: proxy.proxyType.toUpperCase(),
      ...assembleGraph(proxy),
    }))
  paths.push(
    ...visitors.map((visitor) => ({
      id: `visitor:${visitor.frpClientVisitorId}`,
      entityLabel: t("runtimeGraph.visitor"),
      name: visitor.name || t("common.unknown"),
      protocol: visitor.visitorType.toUpperCase(),
      ...assembleGraph(visitorTargets.get(visitor.frpClientVisitorId), visitor),
    }))
  )
  const queries = [
    relatedConnectors,
    ...serviceQueries,
    ...clientQueries,
    ...gatewayQueries,
    ...visitorQueries,
    ...targetQueries,
  ]
  return (
    <div className="flex min-w-0 flex-col gap-2">
      <RuntimeGraph
        {...graph}
        paths={paths}
        currentId={currentId}
        defaultView={
          current.kind === "service" || current.kind === "worker"
            ? "flow"
            : "relations"
        }
        arrangement={current.kind === "worker" ? "deployment" : "linear"}
      />
      {queries.some(
        (query) => query.isPending && query.fetchStatus === "fetching"
      ) && <Skeleton className="h-8 w-full" />}
      {queries
        .filter((query) => query.error)
        .map((query, index) => (
          <RequestError key={index} error={query.error} />
        ))}
      {serviceQueries.map((query, index) => (
        <RuntimeGraphCoverage
          key={index}
          {...runtimeGraphScopeCoverage(
            serviceScopes[index],
            servers,
            location.pathname + location.search,
            t
          )}
          shown={runtimeGraphScopeShown(
            serviceScopes[index],
            query.data?.proxies ?? [],
            services,
            clients
          )}
          total={query.data?.total ?? 0n}
        />
      ))}
      <RuntimeGraphCoverage
        label={t("runtimeGraph.visitorConnectors")}
        shown={Math.min(6, gatewayClients.length)}
        total={BigInt(gatewayClients.length)}
      />
    </div>
  )
}
