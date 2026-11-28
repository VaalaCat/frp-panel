import { mutationOptions, queryOptions } from "@tanstack/react-query"
import type { QueryClient } from "@tanstack/react-query"
import {
  getFRPClientProxy,
  listFRPClientProxies,
  createFRPClientProxy,
  updateFRPClientProxy,
  deleteFRPClientProxy,
  validateFRPClientProxyRawConfig,
  previewFRPClientProxyConfig,
} from "../api/frp/proxy"
import { frpClientDetailOptions } from "./frp-client"
import { previewFRPServerConfigConversion } from "../api/frp/server"
import { frpServerDetailOptions } from "./frp-server"
import { FRPConfigMode } from "../pb/types_frp"
import {
  GetFRPClientProxyRequest,
  PreviewFRPServerConfigConversionRequest,
} from "../pb/api_frp"
import type {
  ListFRPClientProxiesRequest,
  CreateFRPClientProxyRequest,
  UpdateFRPClientProxyRequest,
  DeleteFRPClientProxyRequest,
  ValidateFRPClientProxyRawConfigRequest,
  PreviewFRPClientProxyConfigRequest,
} from "../pb/api_frp"
import { ApiError } from "../api/request"
import { decodeConfigText } from "../api/frp/config"
const missingService = () =>
  new ApiError("Missing service", {
    kind: "decode",
    localMessage: { key: "common.errors.emptyResponse" },
  })
export function serviceDetailOptions(id: string, clientId = "") {
  return queryOptions({
    queryKey: ["services", id, "detail", ...(clientId ? [clientId] : [])],
    queryFn: async ({ signal }) => {
      const response = await getFRPClientProxy(
        GetFRPClientProxyRequest.create({
          frpClientProxyId: id,
          frpClientId: clientId,
        }),
        { signal }
      )
      if (!response.proxy?.frpClientProxyId || !response.client?.frpClientId)
        throw missingService()
      return response
    },
    gcTime: 0,
    staleTime: 5000,
  })
}
export function serviceListOptions(request: ListFRPClientProxiesRequest) {
  return queryOptions({
    queryKey: ["services", "list", request],
    queryFn: ({ signal }) =>
      listFRPClientProxies({ ...request, serviceOnly: true }, { signal }),
    gcTime: 0,
  })
}
// 原文入口由后端 FRP 解析器投影，只供访问地址展示，不改变原文或配置方式。
// 网关详情经同一个 key 读取：页面已有的详情直接复用，正在进行的请求会合并，不另发一次。
export function serviceIngressOptions(id: string) {
  const detail = frpServerDetailOptions(id)
  return queryOptions({
    ...detail,
    queryKey: ["frpServers", id, "serviceAddress"],
    queryFn: async (context) => {
      const response = await context.client.fetchQuery(detail)
      const server = response.server!
      if (server.configMode !== FRPConfigMode.FRP_CONFIG_MODE_RAW)
        return response
      const projection = await previewFRPServerConfigConversion(
        PreviewFRPServerConfigConversionRequest.create({
          frpServerId: id,
          expectedVersion: server.version,
          targetMode: FRPConfigMode.FRP_CONFIG_MODE_STRUCTURED,
        }),
        { signal: context.signal }
      )
      return {
        ...response,
        server: { ...server, serverConfigJson: projection.serverConfigJson },
      }
    },
  })
}
function invalidateServiceReads(client: QueryClient) {
  return Promise.all(
    ["services", "frp", "agents", "frpServers", "platform", "workers"].map(
      (key) => client.invalidateQueries({ queryKey: [key] })
    )
  ).then(() => undefined)
}
export const serviceCreateKey = ["services", "create"] as const
export const serviceMutationKey = (id: string) =>
  ["services", id, "mutate"] as const
export function serviceCreateOptions(client: QueryClient) {
  return mutationOptions({
    mutationKey: serviceCreateKey,
    retry: false,
    mutationFn: async (request: CreateFRPClientProxyRequest) => {
      const response = await createFRPClientProxy(request)
      if (!response.proxy?.frpClientProxyId) throw missingService()
      return response
    },
    onSettled: () => invalidateServiceReads(client),
  })
}
export type ServiceMutation =
  | { action: "update"; request: UpdateFRPClientProxyRequest }
  | { action: "delete"; request: DeleteFRPClientProxyRequest }
export function serviceMutationOptions(client: QueryClient, id: string) {
  return mutationOptions({
    mutationKey: serviceMutationKey(id),
    retry: false,
    onMutate: () => client.cancelQueries({ queryKey: ["services", id] }),
    mutationFn: (mutation: ServiceMutation) =>
      mutation.action === "update"
        ? updateFRPClientProxy(mutation.request)
        : deleteFRPClientProxy(mutation.request),
    onSettled: () => invalidateServiceReads(client),
  })
}
export const serviceValidationOptions = mutationOptions({
  mutationKey: ["services", "validate"],
  retry: false,
  mutationFn: (request: ValidateFRPClientProxyRawConfigRequest) =>
    validateFRPClientProxyRawConfig(request),
})
export const servicePreviewOptions = mutationOptions({
  mutationKey: ["services", "preview"],
  retry: false,
  mutationFn: (request: PreviewFRPClientProxyConfigRequest) =>
    previewFRPClientProxyConfig(request),
})

// 文件生成只读取配置；来源、补丁和格式共同标识结果，旧请求可随编辑取消。
export function serviceConfigPreviewOptions(
  request: PreviewFRPClientProxyConfigRequest
) {
  return queryOptions({
    queryKey: [
      "services",
      "configPreview",
      decodeConfigText(request.rawConfig),
      request.configFormat,
      decodeConfigText(request.formPatchJson),
      request.targetFormat,
    ],
    queryFn: ({ signal }) => previewFRPClientProxyConfig(request, { signal }),
    gcTime: 0,
    staleTime: Infinity,
    retry: false,
  })
}

export function serviceParentOptions(id: string) {
  return frpClientDetailOptions(id)
}
