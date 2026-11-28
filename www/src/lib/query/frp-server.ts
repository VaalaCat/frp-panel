import { mutationOptions, queryOptions } from "@tanstack/react-query"
import type { QueryClient } from "@tanstack/react-query"
import {
  listFRPServers,
  getFRPServer,
  getFRPServerRuntime,
  createFRPServer,
  updateFRPServer,
  deleteFRPServer,
  convertFRPServerConfigMode,
  validateFRPServerRawConfig,
  previewFRPServerConfigConversion,
} from "../api/frp/server"
import {
  ListFRPServersRequest,
  GetFRPServerRequest,
  GetFRPServerRuntimeRequest,
} from "../pb/api_frp"
import { frpReportGate, type AgentDetailState } from "./frp"
import type {
  CreateFRPServerRequest,
  UpdateFRPServerRequest,
  DeleteFRPServerRequest,
  ConvertFRPServerConfigModeRequest,
  ValidateFRPServerRawConfigRequest,
  PreviewFRPServerConfigConversionRequest,
  UpdateFRPServerResponse,
  DeleteFRPServerResponse,
  ConvertFRPServerConfigModeResponse,
} from "../pb/api_frp"
import type { ListQuery } from "../list-query"
import { ApiError } from "../api/request"

export function frpServerListOptions(
  query: ListQuery,
  agentIds: readonly string[] = [],
  external?: boolean
) {
  return queryOptions({
    queryKey: ["frpServers", "list", { query, agentIds, external }],
    queryFn: ({ signal }) =>
      listFRPServers(
        ListFRPServersRequest.create({
          ...query,
          agentIds: [...agentIds],
          external,
        }),
        { signal }
      ),
    gcTime: 0,
  })
}
export function frpServerDetailOptions(serverId: string) {
  return queryOptions({
    queryKey: ["frpServers", serverId, "detail"],
    queryFn: async ({ signal }) => {
      const response = await getFRPServer(
        GetFRPServerRequest.create({ frpServerId: serverId }),
        { signal }
      )
      if (!response.server)
        throw new ApiError("Missing public ingress", {
          kind: "decode",
          localMessage: { key: "common.errors.emptyResponse" },
        })
      return response
    },
    staleTime: 5000,
    gcTime: 0,
  })
}
function frpServerRuntimeOptions(
  serverId: string,
  agentId: string,
  sessionId: string
) {
  return queryOptions({
    queryKey: ["frpServers", serverId, "runtime", agentId, sessionId],
    queryFn: ({ signal }) =>
      getFRPServerRuntime(
        GetFRPServerRuntimeRequest.create({ frpServerId: serverId }),
        { signal }
      ),
    staleTime: 5000,
    refetchInterval: 5000,
    gcTime: 0,
  })
}
export function frpServerReportOptions(
  serverId: string,
  agentId: string,
  agentDetail: AgentDetailState | undefined,
  enabled: boolean
) {
  const gate = frpReportGate(agentId, agentDetail, enabled)
  return {
    ...frpServerRuntimeOptions(serverId, agentId, gate.sessionId),
    enabled: gate.enabled,
  }
}
function invalidateServerReads(client: QueryClient) {
  return Promise.all([
    client.invalidateQueries({ queryKey: ["frpServers"] }),
    client.invalidateQueries({ queryKey: ["agents"] }),
    client.invalidateQueries({ queryKey: ["platform"] }),
  ]).then(() => undefined)
}
export const frpServerCreateKey = ["frpServers", "create"] as const
export const frpServerMutationKey = (id: string) =>
  ["frpServers", id, "mutate"] as const
export function frpServerCreateOptions(client: QueryClient) {
  return mutationOptions({
    mutationKey: frpServerCreateKey,
    mutationFn: async (request: CreateFRPServerRequest) => {
      const response = await createFRPServer(request)
      if (!response.server?.frpServerId)
        throw new ApiError("Missing public ingress", {
          kind: "decode",
          localMessage: { key: "common.errors.emptyResponse" },
        })
      return response
    },
    onSettled: () => invalidateServerReads(client),
  })
}
export type FRPServerMutation =
  | { action: "update"; request: UpdateFRPServerRequest }
  | { action: "delete"; request: DeleteFRPServerRequest }
  | { action: "convert"; request: ConvertFRPServerConfigModeRequest }
export function frpServerMutationOptions(
  client: QueryClient,
  serverId: string
) {
  return mutationOptions({
    mutationKey: frpServerMutationKey(serverId),
    onMutate: () =>
      client.cancelQueries({ queryKey: ["frpServers", serverId] }),
    mutationFn: (
      mutation: FRPServerMutation
    ): Promise<
      | UpdateFRPServerResponse
      | DeleteFRPServerResponse
      | ConvertFRPServerConfigModeResponse
    > => {
      switch (mutation.action) {
        case "update":
          return updateFRPServer(mutation.request)
        case "delete":
          return deleteFRPServer(mutation.request)
        case "convert":
          return convertFRPServerConfigMode(mutation.request)
      }
    },
    onSettled: () => invalidateServerReads(client),
  })
}
export const frpServerValidationOptions = mutationOptions({
  mutationKey: ["frpServers", "validate"],
  mutationFn: (request: ValidateFRPServerRawConfigRequest) =>
    validateFRPServerRawConfig(request),
})
export const frpServerPreviewOptions = mutationOptions({
  mutationKey: ["frpServers", "preview"],
  mutationFn: (request: PreviewFRPServerConfigConversionRequest) =>
    previewFRPServerConfigConversion(request),
})
