import {
  mutationOptions,
  queryOptions,
  useQuery,
  type QueryClient,
  type UseQueryResult,
} from "@tanstack/react-query"
import { listAgents } from "../api/agent"
import { ListAgentsRequest } from "../pb/api_agent"
import type { AgentConnectionInfo, AgentInfo } from "../pb/types_agent"
import * as api from "../api/wireguard"
import * as message from "../pb/api_wg"
import type {
  Endpoint,
  Network,
  WGDeviceRuntimeInfo,
  WireGuardConfig,
  WireGuardLink,
} from "../pb/types_wg"
import type { ListQuery } from "../list-query"
import { $session, isSessionCurrent } from "../api/session"
import { ApiError } from "../api/request"
import { agentDetailOptions } from "./agent"

function requireResource<T>(value: T | undefined): T {
  if (!value)
    throw new ApiError("Missing WireGuard resource", {
      kind: "decode",
      localMessage: { key: "common.errors.emptyResponse" },
    })
  return value
}
export function networkAgentsOptions() {
  return queryOptions({
    queryKey: ["wireguard", "agentDirectory"],
    gcTime: 0,
    staleTime: 5000,
    queryFn: async ({ signal }) => {
      const agents: AgentInfo[] = []
      for (let page = 1; ; page++) {
        const response = await listAgents(
          ListAgentsRequest.create({
            page,
            pageSize: 100,
            includeHidden: true,
          }),
          { signal }
        )
        agents.push(...response.agents)
        if (!response.agents.length && BigInt(agents.length) < response.total)
          throw new ApiError("Incomplete node list", {
            kind: "decode",
            localMessage: { key: "wg.incompleteList" },
          })
        if (BigInt(agents.length) >= response.total) return agents
      }
    },
  })
}
export function networkListOptions(query: ListQuery) {
  return queryOptions({
    queryKey: ["wireguard", "networks", query],
    gcTime: 0,
    queryFn: ({ signal }) =>
      api.listNetworks(message.ListNetworksRequest.create(query), { signal }),
  })
}
export function networkDetailOptions(id: string) {
  return queryOptions({
    queryKey: ["wireguard", "network", id],
    gcTime: 0,
    enabled: !!id,
    queryFn: async ({ signal }) =>
      requireResource(
        (
          await api.getNetwork(message.GetNetworkRequest.create({ uuid: id }), {
            signal,
          })
        ).network
      ),
  })
}
export function networkMembersOptions(networkId?: string, agentId?: string) {
  return queryOptions({
    queryKey: ["wireguard", "members", networkId, agentId],
    gcTime: 0,
    queryFn: async ({ signal }) => {
      const members: WireGuardConfig[] = []
      for (let page = 1; ; page++) {
        const response = await api.listWireGuards(
          message.ListWireGuardsRequest.create({
            networkUuid: networkId,
            agentId,
            page,
            pageSize: 100,
          }),
          { signal }
        )
        members.push(...response.wireguardConfigs)
        if (
          !response.wireguardConfigs.length &&
          response.total !== undefined &&
          members.length < response.total
        )
          throw new ApiError("Incomplete WireGuard pagination", {
            kind: "decode",
            localMessage: { key: "wg.incompleteList" },
          })
        if (
          !response.wireguardConfigs.length ||
          members.length >= (response.total ?? members.length)
        )
          return members
      }
    },
  })
}
export function networkLinksOptions(networkId: string) {
  return queryOptions({
    queryKey: ["wireguard", "links", networkId],
    gcTime: 0,
    enabled: !!networkId,
    queryFn: async ({ signal }) => {
      const links: WireGuardLink[] = []
      for (let page = 1; ; page++) {
        const response = await api.listWireGuardLinks(
          message.ListWireGuardLinksRequest.create({
            networkUuid: networkId,
            page,
            pageSize: 100,
          }),
          { signal }
        )
        links.push(...response.wireguardLinks)
        if (
          !response.wireguardLinks.length &&
          response.total !== undefined &&
          links.length < response.total
        )
          throw new ApiError("Incomplete WireGuard pagination", {
            kind: "decode",
            localMessage: { key: "wg.incompleteList" },
          })
        if (
          !response.wireguardLinks.length ||
          links.length >= (response.total ?? links.length)
        )
          return links
      }
    },
  })
}
export function networkTopologyOptions(id: string, spf: boolean) {
  return queryOptions({
    queryKey: ["wireguard", "topology", id, spf],
    gcTime: 0,
    enabled: !!id,
    queryFn: ({ signal }) =>
      api.getNetworkTopology(
        message.GetNetworkTopologyRequest.create({ uuid: id, spf }),
        { signal }
      ),
  })
}
export function interfaceDetailOptions(id: string) {
  return queryOptions({
    queryKey: ["wireguard", "interface", id],
    gcTime: 0,
    enabled: !!id,
    queryFn: async ({ signal }) =>
      requireResource(
        (
          await api.getWireGuard(
            message.GetWireGuardRequest.create({ uuid: id }),
            {
              signal,
            }
          )
        ).wireguardConfig
      ),
  })
}
function interfaceRuntimeOptions(id: string) {
  return queryOptions({
    queryKey: ["wireguard", "runtime", id],
    gcTime: 0,
    staleTime: 5000,
    enabled: !!id,
    retry: false,
    queryFn: async ({ signal }) =>
      requireResource(
        (
          await api.getWireGuardRuntimeInfo(
            message.GetWireGuardRuntimeInfoRequest.create({ uuid: id }),
            { signal }
          )
        ).wgDeviceRuntimeInfo
      ),
  })
}
function isManagedInterface(
  config: Pick<WireGuardConfig, "agentId" | "memberKind"> | undefined
) {
  return !!config?.agentId && config.memberKind !== "external"
}
/**
 * 托管接口所在节点离线时读不到运行信息，所以先查节点：只在节点在线时请求，
 * 节点详情返回之前也不请求。外部成员没有所属节点，enabled 时直接请求。
 */
export function interfaceRuntimeGate(
  config: Pick<WireGuardConfig, "agentId" | "memberKind"> | undefined,
  connection: Pick<AgentConnectionInfo, "online"> | undefined,
  enabled: boolean
) {
  const managed = isManagedInterface(config)
  return {
    enabled: enabled && !!config && (!managed || !!connection?.online),
    /** 托管接口所在节点已确认离线。 */
    nodeOffline: managed && connection?.online === false,
  }
}
export function useInterfaceRuntime(
  config: WireGuardConfig | undefined,
  enabled: boolean
): {
  runtime: UseQueryResult<WGDeviceRuntimeInfo, Error>
  connection: AgentConnectionInfo | undefined
  agentError: Error | null
  refetchAgent: () => void
  /** 托管接口所在节点已确认离线。 */
  nodeOffline: boolean
} {
  const agent = useQuery({
    ...agentDetailOptions(config?.agentId ?? ""),
    enabled: enabled && isManagedInterface(config),
  })
  const connection = agent.data?.agent?.connection
  const gate = interfaceRuntimeGate(config, connection, enabled)
  const runtime = useQuery({
    ...interfaceRuntimeOptions(config?.uuid ?? ""),
    enabled: gate.enabled,
  })
  return {
    runtime,
    connection,
    agentError: agent.error,
    refetchAgent: () => void agent.refetch(),
    nodeOffline: gate.nodeOffline,
  }
}
export function interfaceEndpointsOptions(wireguardId: string) {
  return queryOptions({
    queryKey: ["wireguard", "endpoints", wireguardId],
    gcTime: 0,
    enabled: !!wireguardId,
    queryFn: async ({ signal }) => {
      const endpoints: Endpoint[] = []
      for (let page = 1; ; page++) {
        const response = await api.listEndpoints(
          message.ListEndpointsRequest.create({
            wireguardUuid: wireguardId,
            page,
            pageSize: 100,
          }),
          { signal }
        )
        endpoints.push(...response.endpoints)
        if (
          !response.endpoints.length &&
          response.total !== undefined &&
          endpoints.length < response.total
        )
          throw new ApiError("Incomplete WireGuard pagination", {
            kind: "decode",
            localMessage: { key: "wg.incompleteList" },
          })
        if (
          !response.endpoints.length ||
          endpoints.length >= (response.total ?? endpoints.length)
        )
          return endpoints
      }
    },
  })
}
export function routeEventsOptions(networkId: string) {
  return queryOptions({
    queryKey: ["wireguard", "events", networkId],
    gcTime: 0,
    enabled: !!networkId,
    queryFn: ({ signal }) =>
      api.listRouteEvents(
        message.ListRouteEventsRequest.create({
          networkUuid: networkId,
          limit: 100,
        }),
        { signal }
      ),
  })
}
export type WireGuardMutation =
  | { action: "createNetwork" | "updateNetwork"; network: Network }
  | {
      action:
        | "deleteNetwork"
        | "deleteInterface"
        | "restartInterface"
        | "rotateKey"
        | "deleteEndpoint"
        | "deleteLink"
      id: string
    }
  | { action: "createInterface" | "updateInterface"; config: WireGuardConfig }
  | { action: "createEndpoint" | "updateEndpoint"; endpoint: Endpoint }
  | { action: "createLink" | "updateLink"; link: WireGuardLink }
export function wireguardMutationOptions(client: QueryClient) {
  return mutationOptions({
    mutationKey: ["wireguard", "mutate"],
    retry: false,
    gcTime: 0,
    mutationFn: async (mutation: WireGuardMutation) => {
      const origin = $session.get()
      const send = async () => {
        switch (mutation.action) {
          case "createNetwork":
            return api.createNetwork(
              message.CreateNetworkRequest.create({
                network: { ...mutation.network, id: 0 },
              })
            )
          case "updateNetwork":
            return api.updateNetwork(
              message.UpdateNetworkRequest.create({
                network: { ...mutation.network, id: 0 },
              })
            )
          case "deleteNetwork":
            return api.deleteNetwork(
              message.DeleteNetworkRequest.create({ uuid: mutation.id })
            )
          case "createInterface":
          case "updateInterface": {
            const wireguardConfig = {
              ...mutation.config,
              id: 0,
              networkId: 0,
              accessPointWgId: 0,
              advertisedEndpoints: mutation.config.advertisedEndpoints.map(
                (endpoint) => ({
                  ...endpoint,
                  id: 0,
                  wireguardId: 0,
                  wireguardUuid: mutation.config.uuid,
                })
              ),
            }
            return mutation.action === "createInterface"
              ? api.createWireGuard(
                  message.CreateWireGuardRequest.create({ wireguardConfig })
                )
              : api.updateWireGuard(
                  message.UpdateWireGuardRequest.create({ wireguardConfig })
                )
          }
          case "deleteInterface":
            return api.deleteWireGuard(
              message.DeleteWireGuardRequest.create({ uuid: mutation.id })
            )
          case "restartInterface":
            return api.restartWireGuard(
              message.RestartWireGuardRequest.create({ uuid: mutation.id })
            )
          case "rotateKey":
            return api.rotateWireGuardKey(
              message.RotateWireGuardKeyRequest.create({
                wireguardUuid: mutation.id,
              })
            )
          case "createEndpoint":
            return api.createEndpoint(
              message.CreateEndpointRequest.create({
                endpoint: { ...mutation.endpoint, id: 0, wireguardId: 0 },
              })
            )
          case "updateEndpoint":
            return api.updateEndpoint(
              message.UpdateEndpointRequest.create({
                endpoint: { ...mutation.endpoint, id: 0, wireguardId: 0 },
              })
            )
          case "deleteEndpoint":
            return api.deleteEndpoint(
              message.DeleteEndpointRequest.create({ uuid: mutation.id })
            )
          case "createLink":
          case "updateLink": {
            const wireguardLink = {
              ...mutation.link,
              id: 0,
              fromWireguardId: 0,
              toWireguardId: 0,
              toEndpoint: mutation.link.toEndpoint && {
                ...mutation.link.toEndpoint,
                id: 0,
                wireguardId: 0,
              },
            }
            return mutation.action === "createLink"
              ? api.createWireGuardLink(
                  message.CreateWireGuardLinkRequest.create({ wireguardLink })
                )
              : api.updateWireGuardLink(
                  message.UpdateWireGuardLinkRequest.create({ wireguardLink })
                )
          }
          case "deleteLink":
            return api.deleteWireGuardLink(
              message.DeleteWireGuardLinkRequest.create({ uuid: mutation.id })
            )
        }
      }
      const response = await send()
      if (!isSessionCurrent(origin))
        throw new DOMException("Session changed", "AbortError")
      return response
    },
    onMutate: async () => {
      const origin = $session.get()
      await client.cancelQueries({ queryKey: ["wireguard"] })
      return origin
    },
    onSettled: (_data, _error, _mutation, origin) => {
      if (origin && !isSessionCurrent(origin)) return
      return Promise.all([
        client.invalidateQueries({ queryKey: ["wireguard"] }),
        client.invalidateQueries({ queryKey: ["agents", "list"] }),
      ]).then(() => undefined)
    },
  })
}
