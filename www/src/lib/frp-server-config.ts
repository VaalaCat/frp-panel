import { CreateFRPServerRequest, UpdateFRPServerRequest } from "./pb/api_frp"
import { FRPConfigMode, FRPConfigFormat, FRPDesiredState } from "./pb/types_frp"
import type { FRPServerInfo } from "./pb/types_frp"
import { isEmptyAddress } from "./address"
import {
  encodeConfigJson,
  encodeConfigText,
  decodeConfigJson,
  decodeConfigText,
} from "./api/frp/config"

export type FRPServerFormValues = {
  executionMode: "node" | "external"
  name: string
  agentId: string
  connectUrls: string[]
  accessHosts: string[]
  platformAuth: boolean
  configMode: FRPConfigMode
  configFormat: FRPConfigFormat
  rawText: string
  configJSON?: Uint8Array
  bindAddr: string
  bindPort: number
  proxyBindAddr: string
  kcpBindPort: number
  quicBindPort: number
  allowPorts: { single?: number; start?: number; end?: number }[]
  vhostHTTPPort: number
  vhostHTTPSPort: number
  subDomainHost: string
  authToken: string
}
type ServerConfig = Record<string, unknown> & {
  bindAddr?: string
  bindPort?: number
  proxyBindAddr?: string
  kcpBindPort?: number
  quicBindPort?: number
  allowPorts?: FRPServerFormValues["allowPorts"]
  vhostHTTPPort?: number
  vhostHTTPSPort?: number
  subDomainHost?: string
  auth?: Record<string, unknown> & { token?: string }
}
function readServerConfig(server?: FRPServerInfo): ServerConfig {
  return server?.serverConfigJson.length
    ? (decodeConfigJson(server.serverConfigJson) as ServerConfig)
    : {}
}
export function readFRPServerForm(server?: FRPServerInfo): FRPServerFormValues {
  const config = readServerConfig(server)
  return {
    executionMode: !server || server.agentId ? "node" : "external",
    name: server?.name ?? "",
    agentId: server?.agentId ?? "",
    connectUrls: [...(server?.connectUrls ?? [])],
    accessHosts: [...(server?.accessHosts ?? [])],
    platformAuth: server ? server.platformAuth : true,
    configMode: server?.configMode ?? FRPConfigMode.FRP_CONFIG_MODE_STRUCTURED,
    configFormat:
      server?.configFormat ?? FRPConfigFormat.FRP_CONFIG_FORMAT_JSON,
    rawText: server ? decodeConfigText(server.rawConfig) : "",
    configJSON: server?.serverConfigJson.length
      ? server.serverConfigJson
      : undefined,
    bindAddr: config.bindAddr ?? "0.0.0.0",
    bindPort: config.bindPort || 7000,
    proxyBindAddr: config.proxyBindAddr ?? "",
    kcpBindPort: config.kcpBindPort ?? 0,
    quicBindPort: config.quicBindPort ?? 0,
    allowPorts: structuredClone(config.allowPorts ?? []),
    vhostHTTPPort: config.vhostHTTPPort ?? 0,
    vhostHTTPSPort: config.vhostHTTPSPort ?? 0,
    subDomainHost: config.subDomainHost ?? "",
    authToken: config.auth?.token ?? "",
  }
}
// 只覆盖表单拥有的字段，其他 FRPS 参数保留在完整基线中。
export function buildFRPServerFormConfig(
  values: FRPServerFormValues,
  server?: FRPServerInfo
): Uint8Array {
  const config = values.configJSON
    ? (decodeConfigJson(values.configJSON) as ServerConfig)
    : readServerConfig(server)
  Object.assign(config, {
    vhostHTTPPort: values.vhostHTTPPort,
    vhostHTTPSPort: values.vhostHTTPSPort,
    subDomainHost: values.subDomainHost,
  })
  if (values.executionMode === "node")
    Object.assign(config, {
      bindAddr: values.bindAddr,
      bindPort: values.bindPort,
      proxyBindAddr: values.proxyBindAddr,
      kcpBindPort: values.kcpBindPort,
      quicBindPort: values.quicBindPort,
      allowPorts: values.allowPorts,
      vhostHTTPPort: values.vhostHTTPPort,
      vhostHTTPSPort: values.vhostHTTPSPort,
      subDomainHost: values.subDomainHost,
    })
  const priorToken = config.auth?.token ?? ""
  config.auth = { ...config.auth, token: values.authToken }
  if (!config.auth.method || values.authToken !== priorToken)
    config.auth.method = "token"
  return encodeConfigJson(config)
}
export function validateFRPServerForm(
  values: FRPServerFormValues
): "name" | "node" | "address" | "raw" | "ports" | undefined {
  const length = Array.from(values.name.trim()).length
  if (length < 1 || length > 255) return "name"
  if (values.executionMode === "node" && !values.agentId) return "node"
  if (validateFRPServerAddresses(values)) return "address"
  if (validateFRPServerPorts(values)) return "ports"
  if (
    values.configMode === FRPConfigMode.FRP_CONFIG_MODE_RAW &&
    !values.rawText.trim()
  )
    return "raw"
}
export type FRPServerAddressRowError = "empty" | "invalid" | "duplicate"
// 空行（含只有协议前缀的新行）优先；其次与前面某一行相同的后出现行为 duplicate；其余按各自的规则判 invalid。
function validateAddressRows(
  texts: readonly string[],
  valid: (text: string) => boolean
): (FRPServerAddressRowError | undefined)[] {
  return texts.map((text, index) => {
    if (isEmptyAddress(text)) return "empty"
    if (texts.indexOf(text) < index) return "duplicate"
    return valid(text) ? undefined : "invalid"
  })
}
function isConnectUrl(connectUrl: string) {
  try {
    const url = new URL(connectUrl)
    const explicitPort = connectUrl.match(
      /^[a-z]+:\/\/(?:\[[^\]]+\]|[^/:?#]+):(\d+)$/i
    )?.[1]
    const port = Number(explicitPort)
    return !(
      !["tcp:", "kcp:", "quic:", "websocket:", "wss:"].includes(
        url.protocol
      ) ||
      !url.hostname ||
      !explicitPort ||
      port < 1 ||
      port > 65535 ||
      url.username ||
      url.password ||
      (url.pathname && url.pathname !== "/") ||
      url.search ||
      url.hash ||
      connectUrl.endsWith("/")
    )
  } catch {
    return false
  }
}
export function validateFRPServerAddressRows(urls: readonly string[]) {
  const rows = validateAddressRows(urls, isConnectUrl)
  // 隧道地址必填，唯一的一行删不掉：它为空时和没有地址同一个提示，而不是「删除这一行」。
  return urls.length === 1 && rows[0] === "empty" ? ["invalid" as const] : rows
}
export function validateFRPServerAccessHostRows(hosts: readonly string[]) {
  return validateAddressRows(
    hosts,
    (host) =>
      !/[\s/?#@[\]]/.test(host) && host !== "0.0.0.0" && host !== "::"
  )
}
export function validateFRPServerAddresses(
  values: FRPServerFormValues
): "connect" | "access" | undefined {
  if (
    values.connectUrls.length === 0 ||
    validateFRPServerAddressRows(values.connectUrls).some(Boolean)
  )
    return "connect"
  if (validateFRPServerAccessHostRows(values.accessHosts).some(Boolean))
    return "access"
}
export function validateFRPServerPorts(
  values: FRPServerFormValues
): "ports" | undefined {
  if (values.configMode === FRPConfigMode.FRP_CONFIG_MODE_STRUCTURED) {
    const validPort = (port: number, min: number) =>
      Number.isInteger(port) && port >= min && port <= 65535
    if (
      [values.vhostHTTPPort, values.vhostHTTPSPort].some(
        (port) => !validPort(port, 0)
      )
    )
      return "ports"
    if (
      values.executionMode === "node" &&
      (!validPort(values.bindPort, 1) ||
        [values.kcpBindPort, values.quicBindPort].some(
          (port) => !validPort(port, 0)
        ))
    )
      return "ports"
    for (const range of values.executionMode === "node"
      ? values.allowPorts
      : []) {
      if (
        range.single !== undefined
          ? !validPort(range.single, 1)
          : !validPort(range.start ?? NaN, 1) ||
            !validPort(range.end ?? NaN, 1) ||
            range.start! > range.end!
      )
        return "ports"
    }
  }
}
function assertServerForm(values: FRPServerFormValues) {
  const error = validateFRPServerForm(values)
  if (error) throw new Error(`Invalid public ingress ${error}`)
}
export function buildFRPServerCreateRequest(
  values: FRPServerFormValues
): CreateFRPServerRequest {
  assertServerForm(values)
  const raw = values.configMode === FRPConfigMode.FRP_CONFIG_MODE_RAW
  return CreateFRPServerRequest.create({
    name: values.name.trim(),
    agentId: values.executionMode === "node" ? values.agentId : undefined,
    connectUrls: values.connectUrls,
    accessHosts: values.accessHosts,
    platformAuth: values.executionMode === "node" && values.platformAuth,
    desiredState:
      values.executionMode === "node"
        ? FRPDesiredState.FRP_DESIRED_STATE_RUNNING
        : FRPDesiredState.FRP_DESIRED_STATE_STOPPED,
    configMode: values.configMode,
    configFormat: raw
      ? values.configFormat
      : FRPConfigFormat.FRP_CONFIG_FORMAT_JSON,
    rawConfig: raw ? encodeConfigText(values.rawText) : undefined,
    serverConfigJson: raw ? undefined : buildFRPServerFormConfig(values),
  })
}
export function buildFRPServerUpdateRequest(
  server: FRPServerInfo,
  values: FRPServerFormValues
): UpdateFRPServerRequest {
  assertServerForm(values)
  const raw = values.configMode === FRPConfigMode.FRP_CONFIG_MODE_RAW
  return UpdateFRPServerRequest.create({
    frpServerId: server.frpServerId,
    expectedVersion: server.version,
    configMode: values.configMode,
    name: values.name.trim(),
    connectUrls:
      JSON.stringify(values.connectUrls) === JSON.stringify(server.connectUrls)
        ? undefined
        : { values: values.connectUrls },
    accessHosts:
      JSON.stringify(values.accessHosts) === JSON.stringify(server.accessHosts)
        ? undefined
        : { values: values.accessHosts },
    platformAuth: values.executionMode === "node" && values.platformAuth,
    rawConfig: raw ? encodeConfigText(values.rawText) : undefined,
    configFormat: raw ? values.configFormat : undefined,
    serverConfigJson: raw
      ? undefined
      : buildFRPServerFormConfig(values, server),
  })
}
