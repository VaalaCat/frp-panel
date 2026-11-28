import {
  CreateFRPClientProxyRequest,
  UpdateFRPClientProxyRequest,
} from "./pb/api_frp"
import type { GetFRPClientProxyResponse } from "./pb/api_frp"
import { FRPConfigFormat } from "./pb/types_frp"
import type { FRPClientInfo, FRPServerInfo } from "./pb/types_frp"
import { decodeConfigText, encodeConfigText } from "./api/frp/config"

export type ServiceDraft = {
  agentId: string
  serverId: string
  connectUrl: string
  publicUrl: string
  rawConfig: string
  configFormat: FRPConfigFormat
}
export const servicePublicProtocols = [
  "tcp",
  "udp",
  "http",
  "https",
  "tcpmux",
] as const
export const servicePrivateProtocols = ["stcp", "xtcp", "sudp"] as const
export const serviceProtocols = [
  ...servicePublicProtocols,
  ...servicePrivateProtocols,
] as const
export type ServiceProtocol = (typeof serviceProtocols)[number]
// Worker 发布的服务只支持这两种协议（表单、原文提交和后端校验一致）。
export const workerServiceProtocols = [
  "tcp",
  "http",
] as const satisfies readonly ServiceProtocol[]
export function isPrivateServiceProtocol(
  type: string
): type is (typeof servicePrivateProtocols)[number] {
  return (servicePrivateProtocols as readonly string[]).includes(type)
}
// address：在网关上有监听地址；tcpmux：经网关 TCPMUX 端口按域名转发；private：经访问者访问。
export function serviceAccessMode(
  type: string
): "address" | "tcpmux" | "private" {
  if (type === "tcpmux") return "tcpmux"
  return isPrivateServiceProtocol(type) ? "private" : "address"
}
// 目标地址用的传输协议，不是隧道协议。
export function serviceTargetScheme(
  type: string
): "tcp" | "udp" | "http" | "https" {
  if (type === "http" || type === "https") return type
  return type === "udp" || type === "sudp" ? "udp" : "tcp"
}
export type ProxyFormPatch = {
  name?: string
  type?: ServiceProtocol
  localIP?: string | null
  localPort?: number | null
  remotePort?: number | null
  customDomains?: string[] | null
  subdomain?: string | null
  locations?: string[] | null
  httpUser?: string | null
  httpPassword?: string | null
  secretKey?: string | null
  allowUsers?: string[] | null
  multiplexer?: string | null
  metadatas?: Record<string, unknown>
  transport?: Record<string, unknown>
  plugin?: Record<string, unknown> | null
}
type PlacementFields = Pick<ServiceDraft, "agentId" | "serverId" | "connectUrl">
function isSamePlacement(a: PlacementFields, b: PlacementFields) {
  return (
    a.agentId === b.agentId &&
    a.serverId === b.serverId &&
    a.connectUrl === b.connectUrl
  )
}
export function validateServiceConnection(
  placement: PlacementFields,
  server?: FRPServerInfo,
  original?: PlacementFields
): "missing" | "unavailable" | undefined {
  if (!server) return
  // 原连接快照不随入口登记变化；创建或换绑才需选取当前地址。
  if (original && isSamePlacement(placement, original)) return
  const selected = placement.connectUrl || server.connectUrls[0]
  if (!selected) return "missing"
  if (!server.connectUrls.includes(selected)) return "unavailable"
}
// 没有原位置（新建且没有固定连接器）或位置变了（换绑）时，节点和网关都要有值；
// 位置没变的服务（含没有节点或网关的外部连接器下的服务）不要求。
export function servicePlacementMissing(
  placement: PlacementFields,
  original?: PlacementFields
): boolean {
  if (original && isSamePlacement(placement, original)) return false
  return !placement.agentId || !placement.serverId
}
export function defaultServiceDraft(): ServiceDraft {
  return {
    agentId: "",
    serverId: "",
    connectUrl: "",
    publicUrl: "",
    configFormat: FRPConfigFormat.FRP_CONFIG_FORMAT_TOML,
    rawConfig:
      '[[proxies]]\nname = ""\ntype = "tcp"\nlocalIP = "127.0.0.1"\nlocalPort = 8080\nremotePort = 6000\n',
  }
}
export function readServiceDraft(
  response: GetFRPClientProxyResponse
): ServiceDraft {
  if (!response.proxy || !response.client)
    throw Error("Missing service placement")
  const proxy = response.proxy
  return {
    agentId: response.client.agentId ?? "",
    serverId: response.client.frpServerId ?? "",
    connectUrl: readServiceConnection(response.client.commonConfigJson),
    publicUrl: proxy.publicUrl,
    rawConfig: proxy.rawConfig.length
      ? decodeConfigText(proxy.rawConfig)
      : JSON.stringify(
          { proxies: [JSON.parse(decodeConfigText(proxy.typedConfigJson))] },
          null,
          2
        ),
    configFormat: proxy.rawConfig.length
      ? proxy.configFormat
      : FRPConfigFormat.FRP_CONFIG_FORMAT_JSON,
  }
}
// 在固定连接器下创建只带连接器和它的版本：后端拒绝同时给出节点、网关、隧道地址和 Worker。
export function serviceCreateRequest(
  draft: ServiceDraft,
  target: { connector?: FRPClientInfo; workerId?: string }
) {
  return CreateFRPClientProxyRequest.create({
    publicUrl: draft.publicUrl,
    rawConfig: encodeConfigText(draft.rawConfig),
    configFormat: draft.configFormat,
    ...(target.connector
      ? {
          frpClientId: target.connector.frpClientId,
          expectedVersion: target.connector.version,
        }
      : {
          agentId: draft.agentId,
          frpServerId: draft.serverId,
          serverConnectUrl: draft.connectUrl || undefined,
          workerId: target.workerId,
        }),
  })
}
// 响应的 version 属于父连接器，连同父连接器和公开地址一起相同才算同一份已保存快照。
export function isSameServiceSnapshot(
  a: GetFRPClientProxyResponse,
  b: GetFRPClientProxyResponse
) {
  return (
    a.version === b.version &&
    a.client!.frpClientId === b.client!.frpClientId &&
    a.proxy!.publicUrl === b.proxy!.publicUrl
  )
}
// 请求始终使用编辑器读入时的父身份和版本，不随运行轮询升级提交基线。
export function serviceUpdateRequest(
  response: GetFRPClientProxyResponse,
  draft: ServiceDraft
) {
  const original = readServiceDraft(response)
  const sourceChanged =
    original.rawConfig !== draft.rawConfig ||
    original.configFormat !== draft.configFormat
  const moved =
    original.agentId !== draft.agentId ||
    original.serverId !== draft.serverId ||
    original.connectUrl !== draft.connectUrl
  return UpdateFRPClientProxyRequest.create({
    frpClientId: response.client!.frpClientId,
    frpClientProxyId: response.proxy!.frpClientProxyId,
    expectedVersion: response.version,
    publicUrl:
      original.publicUrl !== draft.publicUrl ? draft.publicUrl : undefined,
    agentId: moved ? draft.agentId : undefined,
    frpServerId: moved ? draft.serverId : undefined,
    serverConnectUrl: moved && draft.connectUrl ? draft.connectUrl : undefined,
    rawConfig: sourceChanged ? encodeConfigText(draft.rawConfig) : undefined,
    configFormat: draft.configFormat,
  })
}
export function serviceFormPatch(
  proxyJSON: string,
  patch: ProxyFormPatch
): ProxyFormPatch {
  const source = JSON.parse(proxyJSON) as Record<string, unknown>
  return Object.fromEntries(
    Object.entries(patch).filter(([key, value]) =>
      value === null
        ? source[key] != null
        : // 给原配置没有的字段写空值（输入后又清空），和没有这个字段一样。
          !(source[key] == null && isEmptyFieldValue(value)) &&
          JSON.stringify(source[key]) !== JSON.stringify(value)
    )
  ) as ProxyFormPatch
}
function isEmptyFieldValue(value: unknown) {
  return value === "" || (Array.isArray(value) && value.length === 0)
}

// 字段只属于下面列出的协议；换协议时清掉上一个协议拥有、新协议不拥有的字段。
export const serviceProtocolFields: Record<
  | "remotePort"
  | "customDomains"
  | "subdomain"
  | "locations"
  | "secretKey"
  | "allowUsers"
  | "multiplexer",
  readonly string[]
> = {
  remotePort: ["tcp", "udp"],
  customDomains: ["http", "https", "tcpmux"],
  subdomain: ["http", "https", "tcpmux"],
  locations: ["http"],
  secretKey: servicePrivateProtocols,
  allowUsers: servicePrivateProtocols,
  multiplexer: ["tcpmux"],
}
export function serviceProtocolPatch(
  previous: string,
  next: ServiceProtocol
): ProxyFormPatch {
  const patch: ProxyFormPatch = { type: next }
  for (const [field, owners] of Object.entries(serviceProtocolFields) as [
    keyof typeof serviceProtocolFields,
    readonly string[],
  ][])
    if (owners.includes(previous) && !owners.includes(next)) patch[field] = null
  if (next === "tcpmux" && previous !== next) patch.multiplexer = "httpconnect"
  return patch
}

export function readServiceConnection(raw: Uint8Array): string {
  if (!raw.length) return ""
  const common = JSON.parse(decodeConfigText(raw)) as {
    serverAddr?: string
    serverPort?: number
    transport?: { protocol?: string }
  }
  if (!common.serverAddr || !common.serverPort) return ""
  const host = common.serverAddr.includes(":")
    ? `[${common.serverAddr}]`
    : common.serverAddr
  return `${common.transport?.protocol || "tcp"}://${host}:${common.serverPort}`
}
