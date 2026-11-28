import { useEffect } from "react"
import {
  mutationOptions,
  queryOptions,
  useQuery,
  useQueryClient,
  type QueryClient,
} from "@tanstack/react-query"
import {
  listFRPClients,
  getFRPClient,
  buildFRPClientConfig,
  createFRPClient,
  updateFRPClient,
  deleteFRPClient,
  updateFRPClientCommonConfig,
  validateFRPClientRawConfig,
} from "../api/frp/client"
import { listFRPClientProxies } from "../api/frp/proxy"
import {
  listFRPClientVisitors,
  createFRPClientVisitor,
  updateFRPClientVisitor,
  deleteFRPClientVisitor,
} from "../api/frp/visitor"
import {
  ListFRPClientsRequest,
  GetFRPClientRequest,
  BuildFRPClientConfigRequest,
  ListFRPClientProxiesRequest,
  ListFRPClientVisitorsRequest,
} from "../pb/api_frp"
import type {
  CreateFRPClientRequest,
  UpdateFRPClientRequest,
  DeleteFRPClientRequest,
  UpdateFRPClientCommonConfigRequest,
  ValidateFRPClientRawConfigRequest,
  CreateFRPClientVisitorRequest,
  UpdateFRPClientVisitorRequest,
  DeleteFRPClientVisitorRequest,
} from "../pb/api_frp"
import type { ListQuery } from "../list-query"
import { FRPConfigMode } from "../pb/types_frp"
import type { FRPClientInfo, FRPClientVisitorInfo } from "../pb/types_frp"
import type { Status } from "../pb/common"
import { ApiError } from "../api/request"
import { usePageVisible } from "./visibility"

export function frpClientListOptions(
  query: ListQuery,
  agentIds: readonly string[] = [],
  frpServerIds: readonly string[] = []
) {
  return queryOptions({
    queryKey: ["frp", "clients", "list", { query, agentIds, frpServerIds }],
    queryFn: ({ signal }) =>
      listFRPClients(
        ListFRPClientsRequest.create({
          ...query,
          agentIds: [...agentIds],
          frpServerIds: [...frpServerIds],
        }),
        { signal }
      ),
    gcTime: 0,
  })
}

async function listFRPClientsAll(
  agentId: string | undefined,
  signal: AbortSignal
) {
  const clients: FRPClientInfo[] = []
  let page = 1
  let total: bigint
  do {
    signal.throwIfAborted()
    const response = await listFRPClients(
      ListFRPClientsRequest.create({
        page,
        pageSize: 100,
        agentIds: agentId ? [agentId] : [],
      }),
      { signal }
    )
    clients.push(...response.clients)
    total = response.total
    page++
  } while (BigInt((page - 1) * 100) < total)
  return { clients, total }
}

export function frpClientAllOptions(agentId?: string) {
  return queryOptions({
    queryKey: ["frp", "clients", "all", { agentId }],
    queryFn: ({ signal }) => listFRPClientsAll(agentId, signal),
    staleTime: 5000,
    gcTime: 0,
  })
}

export type FRPClientVisitorRow = {
  client: FRPClientInfo
  visitor: FRPClientVisitorInfo
}

export function frpClientNodeVisitorsOptions(agentId: string) {
  return queryOptions({
    queryKey: ["frp", "agents", agentId, "visitors"],
    queryFn: async ({ signal }) => {
      const { clients } = await listFRPClientsAll(agentId, signal)
      const visitors = await Promise.all(
        clients
          .filter(
            (client) => client.configMode !== FRPConfigMode.FRP_CONFIG_MODE_RAW
          )
          .map(async (client): Promise<FRPClientVisitorRow[]> => {
            signal.throwIfAborted()
            const response = await listFRPClientVisitors(
              ListFRPClientVisitorsRequest.create({
                frpClientId: client.frpClientId,
              }),
              { signal }
            )
            return response.visitors.map((visitor) => ({ client, visitor }))
          })
      )
      return { clients, visitors: visitors.flat() }
    },
    staleTime: 5000,
    gcTime: 0,
  })
}

export type FRPVisitorScope = { agentId: string } | { client: FRPClientInfo }

// 节点范围：节点上全部连接器的访问者；连接器范围：这个连接器的访问者，
// 与编辑器、关系图共用同一个 key，不多发请求
export function useFRPVisitorRows(scope: FRPVisitorScope, active: boolean) {
  const queryClient = useQueryClient()
  const visible = usePageVisible()
  const enabled = active && visible
  const agentId = "agentId" in scope ? scope.agentId : undefined
  const client = "client" in scope ? scope.client : undefined
  const node = useQuery({
    ...frpClientNodeVisitorsOptions(agentId ?? ""),
    enabled: enabled && agentId !== undefined,
  })
  const connector = useQuery({
    ...frpClientVisitorsOptions(
      client?.frpClientId ?? "",
      client?.version ?? 0n
    ),
    enabled: enabled && !!client,
    select: (response): FRPClientVisitorRow[] =>
      client ? response.visitors.map((visitor) => ({ client, visitor })) : [],
  })
  // 节点范围的 key 只有这个列表用；连接器范围的 key 和关系图共用，不能在这里取消
  useEffect(() => {
    if (agentId !== undefined && !enabled)
      void queryClient.cancelQueries({
        queryKey: frpClientNodeVisitorsOptions(agentId).queryKey,
      })
  }, [agentId, enabled, queryClient])
  const state = client ? connector : node
  return {
    rows: client ? (connector.data ?? []) : (node.data?.visitors ?? []),
    clients: client ? [client] : (node.data?.clients ?? []),
    isPending: state.isPending,
    isFetching: state.isFetching,
    isSuccess: state.isSuccess,
    error: state.error,
    refetch() {
      void state.refetch()
    },
  }
}

export function frpClientDetailOptions(id: string) {
  return queryOptions({
    queryKey: ["frp", "client", id, "detail"],
    queryFn: async ({ signal }) => {
      const response = await getFRPClient(
        GetFRPClientRequest.create({ frpClientId: id }),
        { signal }
      )
      if (!response.client)
        throw new ApiError("Missing connector", {
          kind: "decode",
          localMessage: { key: "common.errors.emptyResponse" },
        })
      return response
    },
    staleTime: 5000,
    gcTime: 0,
  })
}

export function frpClientConfigOptions(id: string, version: bigint) {
  return queryOptions({
    queryKey: ["frp", "client", id, "config", String(version)],
    queryFn: ({ signal }) =>
      buildFRPClientConfig(
        BuildFRPClientConfigRequest.create({ frpClientId: id }),
        { signal }
      ),
    gcTime: 0,
  })
}

export function frpClientProxiesOptions(id: string, version: bigint) {
  return queryOptions({
    queryKey: ["frp", "client", id, "proxies", String(version)],
    queryFn: ({ signal }) =>
      listFRPClientProxies(
        ListFRPClientProxiesRequest.create({ frpClientId: id }),
        { signal }
      ),
    gcTime: 0,
  })
}
export function frpClientVisitorsOptions(id: string, version: bigint) {
  return queryOptions({
    queryKey: ["frp", "client", id, "visitors", String(version)],
    queryFn: ({ signal }) =>
      listFRPClientVisitors(
        ListFRPClientVisitorsRequest.create({ frpClientId: id }),
        { signal }
      ),
    gcTime: 0,
  })
}
function invalidateFRPClientReads(client: QueryClient) {
  return Promise.all(
    ["frp", "services", "agents", "frpServers", "platform"].map((key) =>
      client.invalidateQueries({ queryKey: [key] })
    )
  ).then(() => undefined)
}
export const frpClientCreateKey = ["frp", "clients", "create"] as const
export const frpClientMutationKey = (id: string) =>
  ["frp", "client", id, "mutate"] as const
export function frpClientCreateOptions(client: QueryClient) {
  return mutationOptions({
    mutationKey: frpClientCreateKey,
    retry: false,
    mutationFn: async (request: CreateFRPClientRequest) => {
      const response = await createFRPClient(request)
      if (!response.client?.frpClientId)
        throw new ApiError("Missing connector", {
          kind: "decode",
          localMessage: { key: "common.errors.emptyResponse" },
        })
      return response
    },
    onSettled: () => invalidateFRPClientReads(client),
  })
}
export const frpClientValidationOptions = mutationOptions({
  mutationKey: ["frp", "clients", "validate"],
  retry: false,
  mutationFn: (request: ValidateFRPClientRawConfigRequest) =>
    validateFRPClientRawConfig(request),
})
export type FRPClientMutation =
  | { action: "update"; request: UpdateFRPClientRequest }
  | { action: "delete"; request: DeleteFRPClientRequest }
  | { action: "common"; request: UpdateFRPClientCommonConfigRequest }
  | { action: "visitorCreate"; request: CreateFRPClientVisitorRequest }
  | { action: "visitorUpdate"; request: UpdateFRPClientVisitorRequest }
  | { action: "visitorDelete"; request: DeleteFRPClientVisitorRequest }
export type FRPClientMutationResponse = {
  status?: Status
  client?: FRPClientInfo
  version?: bigint
}
export function frpClientMutationOptions(client: QueryClient, id: string) {
  return mutationOptions({
    mutationKey: frpClientMutationKey(id),
    retry: false,
    onMutate: () => client.cancelQueries({ queryKey: ["frp", "client", id] }),
    mutationFn: async (
      mutation: FRPClientMutation
    ): Promise<FRPClientMutationResponse> => {
      switch (mutation.action) {
        case "update":
          return updateFRPClient(mutation.request)
        case "delete":
          return deleteFRPClient(mutation.request)
        case "common":
          return updateFRPClientCommonConfig(mutation.request)
        case "visitorCreate":
          return createFRPClientVisitor(mutation.request)
        case "visitorUpdate":
          return updateFRPClientVisitor(mutation.request)
        case "visitorDelete":
          return deleteFRPClientVisitor(mutation.request)
      }
    },
    onSettled: () => invalidateFRPClientReads(client),
  })
}
