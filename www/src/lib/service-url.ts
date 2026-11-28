import { parseAddress, formatAddress, validateAddress } from "./address"
import type { AddressError, AddressValue, AddressSuggestion } from "./address"
import type { FRPServerInfo } from "./pb/types_frp"
import type { ProxyFormPatch } from "./service-config"
import { serviceProtocolPatch, serviceTargetScheme } from "./service-config"
import { decodeConfigJson } from "./api/frp/config"

export type ServiceURLError =
  | AddressError
  | "address.errors.unsupportedProtocol"
  | "address.errors.targetPath"
  | "address.errors.host"
  | "address.errors.httpPort"
  | "address.errors.httpDisabled"
  | "address.errors.httpsDisabled"

export function readServiceEntry(server?: FRPServerInfo) {
  let hostname = "",
    httpPort: number | undefined,
    httpsPort: number | undefined,
    subDomainHost = "",
    bindHost = "0.0.0.0"
  try {
    hostname = new URL(server?.connectUrls[0] ?? "").hostname
  } catch {
    /* 入口未选择。 */
  }
  try {
    const config = decodeConfigJson(
      server?.serverConfigJson ?? new Uint8Array()
    ) as Record<string, unknown>
    if (typeof config.proxyBindAddr === "string" && config.proxyBindAddr)
      bindHost = config.proxyBindAddr
    else if (typeof config.bindAddr === "string" && config.bindAddr)
      bindHost = config.bindAddr
    if (typeof config.vhostHTTPPort === "number")
      httpPort = config.vhostHTTPPort
    else if (server?.agentId) httpPort = 0
    if (typeof config.vhostHTTPSPort === "number")
      httpsPort = config.vhostHTTPSPort
    else if (server?.agentId) httpsPort = 0
    if (typeof config.subDomainHost === "string")
      subDomainHost = config.subDomainHost
  } catch {
    /* 外部入口可能未提供监听配置。 */
  }
  return { hostname, httpPort, httpsPort, subDomainHost, bindHost }
}
export function validateServiceListener(
  protocol: string,
  server?: FRPServerInfo
) {
  if (!server?.agentId) return
  const entry = readServiceEntry(server)
  if (protocol === "http" && entry.httpPort === 0)
    return "address.errors.httpDisabled" as const
  if (protocol === "https" && entry.httpsPort === 0)
    return "address.errors.httpsDisabled" as const
}
export function readServiceHTTPPort(
  config: Record<string, unknown>,
  server?: FRPServerInfo
) {
  const entry = readServiceEntry(server)
  const port = config.type === "https" ? entry.httpsPort : entry.httpPort
  if (port === 0 && server?.agentId) return
  const declared = Number(
    (config.metadatas as Record<string, unknown> | undefined)?.[
      httpListenerPortKey
    ]
  )
  return (
    (port || undefined) ??
    (Number.isInteger(declared) && declared > 0 && declared <= 65535
      ? declared
      : undefined)
  )
}
export function readServiceURLs(
  config: Record<string, unknown>,
  server?: FRPServerInfo,
  publicURL = ""
) {
  const draft = readServiceAddressDraft(config, server)
  const access = publicURL ? parseAddress(publicURL) : draft.access
  return {
    targetURL:
      !config.plugin &&
      typeof config.localPort === "number" &&
      !draft.target.host.includes("{{")
        ? formatAddress(draft.target)
        : undefined,
    publicURL: !validateAddress(
      access,
      ["tcp", "udp", "http", "https"],
      ["http", "https"].includes(access.scheme)
    )
      ? formatAddress(access)
      : undefined,
  }
}

export type ServiceAddressDraft = {
  access: AddressValue
  target: AddressValue
  listenerProtocol: "tcp" | "udp" | "http" | "https"
  customDomain: string
  subdomain: string
  listenerPort: string
  domainMode: "custom" | "subdomain"
  domain: string
  routePath: string
}
export const httpListenerPortKey = "frp-panel.http-listen-port"

export function readServiceAddressDraft(
  config: Record<string, unknown>,
  server?: FRPServerInfo
): ServiceAddressDraft {
  const entry = readServiceEntry(server)
  const type = String(config.type ?? "tcp")
  const domainMode = config.subdomain ? "subdomain" : "custom"
  const domain = String(
    config.subdomain ||
      (Array.isArray(config.customDomains) && config.customDomains[0]) ||
      ""
  )
  const routePath = String(
    (Array.isArray(config.locations) && config.locations[0]) || ""
  )
  const listenerPort = String(
    type === "http" || type === "https"
      ? (readServiceHTTPPort(config, server) ?? "")
      : (config.remotePort ?? "")
  )
  const draft: ServiceAddressDraft = {
    access: { scheme: type, host: "", port: listenerPort, path: "" },
    target: {
      scheme: serviceTargetScheme(type),
      host: String(config.localIP || "127.0.0.1"),
      port: String(config.localPort ?? ""),
      path: "",
    },
    listenerProtocol: type as ServiceAddressDraft["listenerProtocol"],
    customDomain: String(
      config.subdomain && entry.subDomainHost
        ? `${config.subdomain}.${entry.subDomainHost}`
        : (Array.isArray(config.customDomains) && config.customDomains[0]) || ""
    ),
    subdomain: String(
      config.subdomain ||
        (domain.endsWith(`.${entry.subDomainHost}`) && entry.subDomainHost
          ? domain.slice(0, -(entry.subDomainHost.length + 1))
          : "")
    ),
    listenerPort,
    domainMode,
    domain,
    routePath,
  }
  draft.access = readServiceAccessAddress(draft, server)
  return draft
}

export function readServiceAccessAddress(
  draft: ServiceAddressDraft,
  server?: FRPServerInfo
): AddressValue {
  const entry = readServiceEntry(server)
  const web = ["http", "https"].includes(draft.listenerProtocol)
  const host = web
    ? draft.domainMode === "subdomain"
      ? draft.domain && entry.subDomainHost
        ? `${draft.domain}.${entry.subDomainHost}`
        : ""
      : draft.domain
    : ([...(server?.accessHosts ?? []), entry.hostname, entry.bindHost]
        .map((host) => host.replace(/^\[|\]$/g, ""))
        .find((host) => host && host !== "0.0.0.0" && host !== "::") ?? "")
  return {
    scheme: draft.listenerProtocol,
    host,
    port: draft.listenerPort,
    path: draft.listenerProtocol === "http" ? draft.routePath : "",
  }
}

export function changeServiceAddressDraft(
  draft: ServiceAddressDraft,
  field:
    | "target"
    | "listenerProtocol"
    | "listenerPort"
    | "domainMode"
    | "domain"
    | "routePath",
  value: AddressValue | string,
  server?: FRPServerInfo
): ServiceAddressDraft {
  const next = { ...draft, target: { ...draft.target } }
  const entry = readServiceEntry(server)
  if (field === "target") next.target = value as AddressValue
  else if (field === "listenerProtocol") {
    next.listenerProtocol = value as ServiceAddressDraft["listenerProtocol"]
    next.target.scheme = next.listenerProtocol
    if (next.listenerProtocol === "http")
      next.listenerPort = String(entry.httpPort || "")
    else if (next.listenerProtocol === "https")
      next.listenerPort = String(entry.httpsPort || "")
  } else if (field === "listenerPort") next.listenerPort = String(value)
  else if (field === "domainMode") {
    if (value === "subdomain" && !entry.subDomainHost) return next
    if (draft.domainMode === "custom") next.customDomain = draft.domain
    else next.subdomain = draft.domain
    next.domainMode = value as "custom" | "subdomain"
    next.domain = value === "subdomain" ? next.subdomain : next.customDomain
  } else if (field === "domain") {
    next.domain = String(value)
    if (next.domainMode === "custom") next.customDomain = next.domain
    else next.subdomain = next.domain
  } else next.routePath = String(value)
  next.access = readServiceAccessAddress(next, server)
  return next
}
export function serviceAddressPatch(
  config: Record<string, unknown>,
  draft: ServiceAddressDraft,
  server?: FRPServerInfo
): ProxyFormPatch {
  const type = draft.listenerProtocol
  if (!["tcp", "udp", "http", "https"].includes(type))
    throw Error("address.errors.protocol")
  const listenerError = validateServiceListener(type, server)
  if (listenerError) throw Error(listenerError)
  const error = config.plugin
    ? undefined
    : validateAddress(draft.target, [type], false)
  if (error) throw Error(error)
  const patch: ProxyFormPatch = {
    ...serviceProtocolPatch(String(config.type ?? type), type),
    ...(!config.plugin
      ? { localIP: draft.target.host, localPort: Number(draft.target.port) }
      : {}),
  }
  if (type === "http" || type === "https") {
    if (
      !/^\d+$/.test(draft.listenerPort) ||
      Number(draft.listenerPort) < 1 ||
      Number(draft.listenerPort) > 65535
    )
      throw Error("address.errors.httpPort")
    const original = readServiceAddressDraft(config, server)
    if (!draft.domain) throw Error("address.errors.host")
    if (draft.domainMode === "subdomain") {
      if (
        !readServiceEntry(server).subDomainHost ||
        /[\s/:?#@]/.test(draft.domain)
      )
        throw Error("address.errors.host")
      patch.subdomain = draft.domain
      if (original.domainMode !== draft.domainMode) {
        const aliases = Array.isArray(config.customDomains)
          ? config.customDomains.slice(1)
          : []
        patch.customDomains = aliases.length ? (aliases as string[]) : null
      }
    } else {
      if (
        validateAddress(
          { scheme: "http", host: draft.domain, port: "80", path: "" },
          ["http"],
          false
        )
      )
        throw Error("address.errors.host")
      patch.customDomains = [
        ...new Set([
          draft.domain,
          ...(Array.isArray(config.customDomains)
            ? config.customDomains.slice(
                original.domainMode === "custom" ? 1 : 0
              )
            : []),
        ]),
      ] as string[]
      if (config.subdomain) patch.subdomain = null
    }
    if (
      type === "http" &&
      (draft.routePath !== original.routePath ||
        Array.isArray(config.locations))
    )
      patch.locations = [
        ...new Set([
          draft.routePath
            ? draft.routePath.startsWith("/")
              ? draft.routePath
              : `/${draft.routePath}`
            : "/",
          ...(Array.isArray(config.locations) ? config.locations.slice(1) : []),
        ]),
      ] as string[]
    if (
      !server?.agentId &&
      !(type === "https"
        ? readServiceEntry(server).httpsPort
        : readServiceEntry(server).httpPort)
    ) {
      if (
        !/^\d+$/.test(draft.listenerPort) ||
        Number(draft.listenerPort) < 1 ||
        Number(draft.listenerPort) > 65535
      )
        throw Error("address.errors.httpPort")
      patch.metadatas = {
        ...(config.metadatas as Record<string, unknown> | undefined),
        [httpListenerPortKey]: draft.listenerPort,
      }
    }
  } else {
    if (
      !/^\d+$/.test(draft.listenerPort) ||
      Number(draft.listenerPort) < 1 ||
      Number(draft.listenerPort) > 65535
    )
      throw Error("address.errors.port")
    patch.remotePort = Number(draft.listenerPort)
  }
  return patch
}
export function serviceAddressSuggestions(
  server: FRPServerInfo | undefined,
  config: Record<string, unknown>,
  keyword: string,
  publicURL = ""
): AddressSuggestion[] {
  const hosts = new Map<string, AddressSuggestion>()
  function add(host: string, description: string) {
    if (
      host &&
      host !== "0.0.0.0" &&
      host !== "::" &&
      !host.includes("{{") &&
      host.toLowerCase().includes(keyword.toLowerCase())
    )
      hosts.set(host, { value: host, description })
  }
  for (const address of server?.connectUrls ?? [])
    add(parseAddress(address).host, "service.suggestions.connection")
  for (const host of server?.accessHosts ?? [])
    add(host, "service.suggestions.entry")
  const root = readServiceEntry(server).subDomainHost
  if (root && keyword && !/[.:/]/.test(keyword))
    add(`${keyword}.${root}`, "service.suggestions.subdomain")
  if (root && config.subdomain)
    add(`${config.subdomain}.${root}`, "service.suggestions.subdomain")
  if (publicURL)
    add(parseAddress(publicURL).host, "service.suggestions.service")
  for (const host of Array.isArray(config.customDomains)
    ? config.customDomains
    : [])
    add(String(host), "service.suggestions.service")
  return [...hosts.values()]
}
