import { decodeConfigJson } from "./api/frp/config"
import { FRPConfigMode } from "./pb/types_frp"
import type {
  FRPClientInfo,
  FRPClientProxyInfo,
  FRPClientVisitorInfo,
} from "./pb/types_frp"

export function readFRPVisitorConfig(visitor: FRPClientVisitorInfo) {
  try {
    const config = decodeConfigJson(visitor.typedConfigJson) as Record<
      string,
      unknown
    >
    return {
      serverName:
        typeof config.serverName === "string" ? config.serverName : undefined,
      serverUser:
        typeof config.serverUser === "string" ? config.serverUser : undefined,
      bindAddr:
        typeof config.bindAddr === "string" ? config.bindAddr : undefined,
      bindPort:
        typeof config.bindPort === "number" ? config.bindPort : undefined,
    }
  } catch {
    return {}
  }
}

export function readFRPVisitorAddress(visitor: FRPClientVisitorInfo) {
  const config = readFRPVisitorConfig(visitor)
  const port = config.bindPort
  if (!port || !Number.isInteger(port) || port < 1 || port > 65535)
    return undefined
  const host = config.bindAddr || "127.0.0.1"
  const protocol = visitor.visitorType === "sudp" ? "udp" : "tcp"
  return `${protocol}://${host.includes(":") && !host.startsWith("[") ? `[${host}]` : host}:${port}`
}

function readFRPClientUser(client: FRPClientInfo) {
  if (client.configMode === FRPConfigMode.FRP_CONFIG_MODE_RAW) return undefined
  try {
    const config = decodeConfigJson(client.commonConfigJson) as {
      user?: unknown
    }
    return config.user === undefined
      ? ""
      : typeof config.user === "string"
        ? config.user
        : undefined
  } catch {
    return undefined
  }
}

export function readFRPVisitorTargetName(
  visitor: FRPClientVisitorInfo,
  client?: FRPClientInfo
) {
  const config = readFRPVisitorConfig(visitor)
  if (!config.serverName) return undefined
  const user = config.serverUser || (client && readFRPClientUser(client))
  return user ? `${user}.${config.serverName}` : config.serverName
}

// FRP 的目标身份由网关、用户前缀、服务名及协议共同确定；同名配置不能推断成同一服务。
export function resolveFRPVisitorTarget(
  visitor: FRPClientVisitorInfo,
  client: FRPClientInfo | undefined,
  services: readonly FRPClientProxyInfo[],
  clients: readonly FRPClientInfo[]
) {
  const config = readFRPVisitorConfig(visitor)
  if (!client?.frpServerId || !config.serverName) return undefined
  const user = config.serverUser || readFRPClientUser(client)
  if (user === undefined) return undefined
  const matches: FRPClientProxyInfo[] = []
  for (const service of services) {
    if (
      service.name !== config.serverName ||
      service.proxyType !== visitor.visitorType
    )
      continue
    const owner = clients.find(
      (candidate) => candidate.frpClientId === service.frpClientId
    )
    if (!owner) return undefined
    if (owner.frpServerId !== client.frpServerId) continue
    const ownerUser = readFRPClientUser(owner)
    if (ownerUser === undefined) return undefined
    if (ownerUser === user) matches.push(service)
  }
  return matches.length === 1 ? matches[0] : undefined
}

const clientDetailPath = "/frp/clients/detail"

// 连接器详情的「服务与访问者」页签（tab=proxies）。
// 当前已在这个连接器的详情页：在当前地址上设 tab=proxies，其余参数（包括 returnTo）不变；
// 否则进入这个连接器的详情页，并把当前页面作为 returnTo。
// extra 在 tab 之后、returnTo 之前写入，值为 undefined 的参数会被删除
export function connectorProxiesPath(
  current: { pathname: string; search: string },
  clientId: string,
  extra: Record<string, string | undefined> = {}
) {
  const currentParams = new URLSearchParams(current.search)
  const here =
    current.pathname === clientDetailPath &&
    currentParams.get("id") === clientId
  const params = here ? currentParams : new URLSearchParams({ id: clientId })
  params.set("tab", "proxies")
  for (const [key, value] of Object.entries(extra)) {
    if (value === undefined) params.delete(key)
    else params.set(key, value)
  }
  if (!here) params.set("returnTo", current.pathname + current.search)
  return `${clientDetailPath}?${params}`
}

export const visitorProtocols = ["stcp", "xtcp", "sudp"] as const

// 新增访问者的初值：从服务详情点「添加访问者」进来时，带上服务的协议和名称
export type NewVisitorInitial = {
  visitorType?: string | null
  serverName?: string | null
}

export function newVisitorConfig(initial: NewVisitorInitial = {}) {
  return {
    name: "",
    type:
      visitorProtocols.find((type) => type === initial.visitorType) ?? "stcp",
    serverName: initial.serverName ?? "",
    secretKey: "",
    bindAddr: "127.0.0.1",
    bindPort: 9000,
  }
}

// 访问者编辑器在连接器详情的「服务与访问者」页签，由 visitorId（编辑）或 createVisitor=true（新增）打开。
// 新增时可以再带 visitorType、serverName 作为初值（见 newVisitorConfig）；编辑不带
export function visitorEditorPath(
  current: { pathname: string; search: string },
  clientId: string,
  visitorId?: string,
  initial?: NewVisitorInitial
) {
  return connectorProxiesPath(current, clientId, {
    visitorId,
    createVisitor: visitorId ? undefined : "true",
    visitorType: (!visitorId && initial?.visitorType) || undefined,
    serverName: (!visitorId && initial?.serverName) || undefined,
  })
}

// 按名称（不区分大小写，包含即可）、协议和所属连接器筛选；空条件不筛
export function filterFRPVisitorRows<
  T extends { client: FRPClientInfo; visitor: FRPClientVisitorInfo },
>(
  rows: readonly T[],
  filters: { keyword: string; protocol: string; clientId: string }
): T[] {
  const keyword = filters.keyword.toLocaleLowerCase()
  return rows.filter(
    ({ client, visitor }) =>
      (!filters.clientId || client.frpClientId === filters.clientId) &&
      (!filters.protocol || visitor.visitorType === filters.protocol) &&
      visitor.name.toLocaleLowerCase().includes(keyword)
  )
}
