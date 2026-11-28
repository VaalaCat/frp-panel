import type { FRPServerInfo } from "./pb/types_frp"
import type { ProxyFormPatch, ServiceProtocol } from "./service-config"
import {
  serviceAccessMode,
  serviceFormPatch,
  serviceProtocolFields,
  serviceProtocolPatch,
  serviceTargetScheme,
} from "./service-config"
import {
  readServicePlugin,
  servicePluginTypes,
  servicePluginErrors,
} from "./service-plugin"
import type { AddressError, AddressValue } from "./address"
import { parseAddress, formatAddress, validateAddress } from "./address"
import {
  readServiceAddressDraft,
  readServiceAccessAddress,
  readServiceEntry,
  validateServiceListener,
  serviceAddressPatch,
} from "./service-url"
import type { ServiceURLError } from "./service-url"

export const serviceSchemes = ["tcp", "udp", "http", "https"] as const
// 公网地址的协议必须和服务协议一致；HTTP 与 HTTPS 共用同一个 vhost 入口。
// TCPMUX 和私有协议没有公网地址。
export function publicUrlSchemes(protocol: string): readonly string[] {
  if (!protocol) return serviceSchemes
  if (serviceAccessMode(protocol) !== "address") return []
  return protocol === "http" || protocol === "https"
    ? ["http", "https"]
    : [protocol]
}
// 提交的公网地址按最终协议决定；TCPMUX 和私有服务不带地址，原文模式改成这些协议时也一样。
export function submittedPublicUrl(protocol: string, publicUrl: string) {
  return serviceAccessMode(protocol) === "address" ? publicUrl : ""
}
export function publicUrlIssue(
  protocol: string,
  url: string
): AddressError | "address.errors.publicProtocol" | undefined {
  const address = parseAddress(url)
  const schemes = publicUrlSchemes(protocol)
  if (protocol && !schemes.length)
    return url ? "address.errors.publicProtocol" : undefined
  if (protocol && !schemes.includes(address.scheme))
    return "address.errors.publicProtocol"
  return validateAddress(
    address,
    schemes,
    ["http", "https"].includes(address.scheme)
  )
}
function serviceSubdomainHost(prefix: string, root: string) {
  return prefix ? `${prefix}.${root}` : ""
}
export type ServiceFormDraft = {
  sourceJSON: string
  edits: ProxyFormPatch
  listener?: { text: string; serverId?: string }
  target?: string
  domainMode: "custom" | "subdomain"
  // 切换域名方式时保留另一种方式的输入，不参与当前校验或提交。
  customDomain?: string
  subdomain?: string
  // 在协议开关上选了没有监听地址的协议；undefined 表示协议由监听地址（或原配置的 type）决定。
  protocol?: ServiceProtocol
}
// 由服务器决定、不能在服务里修改的监听地址部分。
export const listenerFieldLabels = {
  host: "address.host",
  port: "address.port",
} as const
export type ServiceListenerError = {
  code: ServiceURLError | "address.controlledPart" | "address.requiredSuffix"
  field?: keyof typeof listenerFieldLabels
  value?: string
  suffix?: string
  protocols?: string
}
function isServiceScheme(
  value: string
): value is (typeof serviceSchemes)[number] {
  return (serviceSchemes as readonly string[]).includes(value)
}
export function readServiceFormDraft(sourceJSON: string): ServiceFormDraft {
  const config = JSON.parse(sourceJSON) as Record<string, unknown>
  return {
    sourceJSON,
    edits: {},
    domainMode: config.subdomain ? "subdomain" : "custom",
  }
}
function readServiceFormAddresses(
  draft: ServiceFormDraft,
  server?: FRPServerInfo
) {
  const fields = { ...JSON.parse(draft.sourceJSON), ...draft.edits } as Record<
    string,
    unknown
  >
  const original = readServiceAddressDraft(fields, server)
  const entry = readServiceEntry(server)
  const originalListener: AddressValue = {
    scheme: original.listenerProtocol,
    host: ["http", "https"].includes(original.listenerProtocol)
      ? original.domainMode === "subdomain" && entry.subDomainHost
        ? serviceSubdomainHost(original.domain, entry.subDomainHost)
        : original.domain
      : entry.bindHost,
    port: original.listenerPort,
    path: original.listenerProtocol === "http" ? original.routePath : "",
  }
  let listenerText = draft.listener?.text ?? formatAddress(originalListener)
  let listener = parseAddress(listenerText)
  // 换入口只重新绑定该入口拥有的段；同一入口的无效原文始终保留。
  if (
    draft.listener &&
    draft.listener.serverId !== server?.frpServerId &&
    isServiceScheme(listener.scheme)
  ) {
    const web = ["http", "https"].includes(listener.scheme)
    listener = {
      ...listener,
      host: web ? listener.host : entry.bindHost,
      port:
        web &&
        (server?.agentId ||
          (listener.scheme === "https" ? entry.httpsPort : entry.httpPort))
          ? String(
              (listener.scheme === "https"
                ? entry.httpsPort
                : entry.httpPort) || ""
            )
          : listener.port,
    }
    listenerText = formatAddress(listener)
  }
  const targetText = draft.target ?? formatAddress(original.target)
  return {
    fields,
    original,
    entry,
    originalListener,
    listenerText,
    listener,
    targetText,
    target: parseAddress(targetText),
  }
}
function readServiceListenerError(
  listener: AddressValue,
  mode: ServiceFormDraft["domainMode"],
  server?: FRPServerInfo,
  protocols: readonly string[] = serviceSchemes
): ServiceListenerError | undefined {
  if (!isServiceScheme(listener.scheme))
    return { code: "address.errors.protocol" }
  if (!protocols.includes(listener.scheme))
    return {
      code: "address.errors.unsupportedProtocol",
      protocols: protocols.join(", ").toUpperCase(),
    }
  const disabled = validateServiceListener(listener.scheme, server)
  if (disabled) return { code: disabled }
  const entry = readServiceEntry(server)
  const web = ["http", "https"].includes(listener.scheme)
  if (!web && listener.host !== entry.bindHost)
    return {
      code: "address.controlledPart",
      field: "host",
      value: entry.bindHost,
    }
  const port = listener.scheme === "https" ? entry.httpsPort : entry.httpPort
  if (web && (server?.agentId || port) && listener.port !== String(port || ""))
    return {
      code: "address.controlledPart",
      field: "port",
      value: String(port || ""),
    }
  if (
    web &&
    mode === "subdomain" &&
    listener.host &&
    (!entry.subDomainHost ||
      !listener.host
        .toLowerCase()
        .endsWith(`.${entry.subDomainHost.toLowerCase()}`))
  )
    return { code: "address.requiredSuffix", suffix: entry.subDomainHost }
  if (
    web &&
    mode === "subdomain" &&
    listener.host.length <= entry.subDomainHost.length + 1
  )
    return { code: "address.errors.host" }
  const issue = validateAddress(
    listener,
    serviceSchemes,
    listener.scheme === "http"
  )
  if (issue) return { code: issue }
}
// 显式输入的目标地址跟随新协议的传输协议；无法识别的原文保持不动。
function alignTargetScheme(
  draft: ServiceFormDraft,
  protocol: ServiceProtocol
): ServiceFormDraft {
  if (draft.target === undefined) return draft
  const target = parseAddress(draft.target)
  const scheme = serviceTargetScheme(protocol)
  return isServiceScheme(target.scheme) && target.scheme !== scheme
    ? { ...draft, target: formatAddress({ ...target, scheme }) }
    : draft
}
function changeServiceProtocol(
  draft: ServiceFormDraft,
  next: ServiceProtocol,
  server?: FRPServerInfo
): ServiceFormDraft {
  const current = evaluateServiceFormDraft(draft, server).protocol
  if (current === next) return draft
  if (isServiceScheme(current) && isServiceScheme(next)) {
    const { listener } = readServiceFormAddresses(draft, server)
    return changeServiceFormDraft(
      draft,
      "listener",
      formatAddress({ ...listener, scheme: next }),
      server,
      "scheme"
    )
  }
  // 配置里实际的 type 才决定要清掉哪些字段；未应用的监听地址草稿不改配置。
  const { fields } = readServiceFormAddresses(draft, server)
  // 之前换协议清掉、新协议拥有的字段换回来时恢复已保存的值。
  const owned = Object.entries(serviceProtocolFields)
    .filter(([, owners]) => owners.includes(next))
    .map(([field]) => field)
  const edits: ProxyFormPatch = {
    ...(Object.fromEntries(
      Object.entries(draft.edits).filter(
        ([field, value]) => value !== null || !owned.includes(field)
      )
    ) as ProxyFormPatch),
    ...serviceProtocolPatch(String(fields.type ?? "tcp"), next),
  }
  if (!isServiceScheme(next))
    return alignTargetScheme(
      { ...draft, edits, protocol: next, listener: undefined },
      next
    )
  // 没有监听地址的协议换回有监听地址的协议：从空地址换协议段，补出主机和受管端口。
  const empty = { host: "", port: "", path: "" }
  const restored = { ...draft, edits, protocol: undefined }
  const { original } = readServiceFormAddresses(restored, server)
  return alignTargetScheme(
    changeServiceFormDraft(
      {
        ...restored,
        listener: {
          text: formatAddress({ ...empty, scheme: current }),
          serverId: server?.frpServerId,
        },
      },
      "listener",
      formatAddress({ ...empty, port: original.listenerPort, scheme: next }),
      server,
      "scheme"
    ),
    next
  )
}
export function changeServiceFormDraft(
  draft: ServiceFormDraft,
  field:
    "listener" | "target" | "pluginType" | "domainMode" | "other" | "protocol",
  value: string | ProxyFormPatch,
  server?: FRPServerInfo,
  segment?: keyof AddressValue
): ServiceFormDraft {
  if (field === "other")
    return { ...draft, edits: { ...draft.edits, ...(value as ProxyFormPatch) } }
  if (field === "target") return { ...draft, target: String(value) }
  if (field === "protocol")
    return changeServiceProtocol(draft, value as ServiceProtocol, server)
  const before = readServiceFormAddresses(draft, server)
  if (field === "pluginType") {
    const kind = String(value)
    if (!kind) return { ...draft, edits: { ...draft.edits, plugin: null } }
    if (!(servicePluginTypes as readonly string[]).includes(kind)) return draft
    const plugin = readServicePlugin(before.fields.plugin)
    if (plugin?.type === kind) return draft
    return {
      ...draft,
      target: draft.target ?? before.targetText,
      edits: {
        ...draft.edits,
        plugin: { type: kind },
      },
    }
  }
  if (field === "domainMode") {
    const mode = value as ServiceFormDraft["domainMode"]
    if (
      mode === draft.domainMode ||
      (mode === "subdomain" && !before.entry.subDomainHost)
    )
      return draft
    const oldHost =
      draft.domainMode === "subdomain"
        ? before.listener.host.slice(
            0,
            -(before.entry.subDomainHost.length + 1)
          )
        : before.listener.host
    const host =
      mode === "subdomain"
        ? serviceSubdomainHost(
            draft.subdomain ?? before.original.subdomain,
            before.entry.subDomainHost
          )
        : (draft.customDomain ?? before.original.customDomain)
    return {
      ...draft,
      domainMode: mode,
      ...(draft.domainMode === "custom"
        ? { customDomain: oldHost }
        : { subdomain: oldHost }),
      listener: {
        text: formatAddress({ ...before.listener, host }),
        serverId: server?.frpServerId,
      },
    }
  }
  let text = String(value)
  let parsed = parseAddress(text)
  let target = draft.target
  // 协议候选携带明确的片段意图；粘贴和普通输入保持原文，不猜测转换。
  if (
    isServiceScheme(parsed.scheme) &&
    segment === "scheme" &&
    parsed.scheme !== before.listener.scheme
  ) {
    const web = ["http", "https"].includes(parsed.scheme)
    const wasWeb = ["http", "https"].includes(before.listener.scheme)
    const host = web
      ? wasWeb
        ? parsed.host
        : draft.domainMode === "subdomain"
          ? serviceSubdomainHost(
              draft.subdomain ?? before.original.subdomain,
              before.entry.subDomainHost
            )
          : (draft.customDomain ?? before.original.customDomain)
      : before.entry.bindHost
    parsed = {
      ...parsed,
      host,
      port:
        web &&
        (server?.agentId ||
          (parsed.scheme === "https"
            ? before.entry.httpsPort
            : before.entry.httpPort))
          ? String(
              (parsed.scheme === "https"
                ? before.entry.httpsPort
                : before.entry.httpPort) || ""
            )
          : parsed.port,
      path:
        parsed.scheme === "http"
          ? wasWeb
            ? parsed.path
            : before.original.routePath
          : "",
    }
    text = formatAddress(parsed)
  }
  // 修复受管段冲突也重新计算联动；前一次被拒绝的协议不能阻断恢复。
  const conflict = readServiceListenerError(parsed, draft.domainMode, server)
  if (
    isServiceScheme(parsed.scheme) &&
    isServiceScheme(before.target.scheme) &&
    parsed.scheme !== before.target.scheme &&
    (!conflict || conflict.code === "address.errors.invalid")
  )
    target = formatAddress({ ...before.target, scheme: parsed.scheme })
  return { ...draft, listener: { text, serverId: server?.frpServerId }, target }
}
// 名称还是换协议前那个协议的默认名（用户没改过）时，名称跟着换成新协议的默认名。
export function changeServiceFormProtocol(
  draft: ServiceFormDraft,
  next: ServiceProtocol,
  server?: FRPServerInfo,
  defaultName?: (protocol: ServiceProtocol) => string
): ServiceFormDraft {
  const changed = changeServiceFormDraft(draft, "protocol", next, server)
  if (!defaultName || changed === draft) return changed
  const before = evaluateServiceFormDraft(draft, server)
  return String(before.fields.name ?? "") === defaultName(before.protocol)
    ? changeServiceFormDraft(
        changed,
        "other",
        { name: defaultName(next) },
        server
      )
    : changed
}
export function evaluateServiceFormDraft(
  draft: ServiceFormDraft,
  server?: FRPServerInfo,
  protocols: readonly string[] = serviceSchemes,
  targetLocked = false
) {
  const addresses = readServiceFormAddresses(draft, server)
  const { fields, original, entry, listener, target } = addresses
  const source = JSON.parse(draft.sourceJSON) as Record<string, unknown>
  const configured = draft.protocol ?? String(fields.type ?? "tcp")
  const accessMode = serviceAccessMode(configured)
  const addressMode = accessMode === "address"
  const protocol = (
    addressMode
      ? isServiceScheme(listener.scheme)
        ? listener.scheme
        : original.listenerProtocol
      : configured
  ) as ServiceProtocol
  const web = addressMode && ["http", "https"].includes(listener.scheme)
  // 没有监听地址的协议只校验目标地址，协议约束来自目标的传输协议。
  const targetScheme = serviceTargetScheme(protocol)
  const listenerError = addressMode
    ? readServiceListenerError(listener, draft.domainMode, server, protocols)
    : undefined
  const targetError =
    targetLocked || fields.plugin
      ? undefined
      : validateAddress(
          target,
          addressMode
            ? isServiceScheme(listener.scheme)
              ? [listener.scheme]
              : serviceSchemes
            : [targetScheme],
          false
        )
  const plugin = readServicePlugin(fields.plugin)
  const pluginEdited =
    JSON.stringify(fields.plugin) !== JSON.stringify(source.plugin) ||
    (addressMode ? listener.scheme : protocol) !== String(source.type ?? "tcp")
  const pluginErrors =
    !targetLocked && plugin && pluginEdited
      ? servicePluginErrors(
          plugin,
          addressMode ? listener.scheme : targetScheme
        )
      : {}
  const bandwidth = String(
    (fields.transport as Record<string, unknown> | undefined)?.bandwidthLimit ??
      ""
  )
  const bandwidthInvalid =
    bandwidth !==
      String(
        (source.transport as Record<string, unknown> | undefined)
          ?.bandwidthLimit ?? ""
      ) &&
    !!bandwidth &&
    !/^(?:\d+(?:\.\d*)?|\.\d+)(?:e[+-]?\d+)?[KM]B$/i.test(bandwidth.trim())
  const addressDraft = {
    ...original,
    target,
    listenerProtocol: listener.scheme as typeof original.listenerProtocol,
    listenerPort: listener.port,
    domainMode: draft.domainMode,
    domain:
      web && draft.domainMode === "subdomain" && entry.subDomainHost
        ? listener.host.slice(0, -(entry.subDomainHost.length + 1))
        : listener.host,
    routePath: listener.path,
  }
  const targetDirty =
    !targetLocked &&
    !fields.plugin &&
    addresses.targetText !== formatAddress(original.target)
  const addressDirty = addressMode
    ? addresses.listenerText !== formatAddress(addresses.originalListener) ||
      targetDirty ||
      draft.domainMode !== original.domainMode
    : targetDirty
  let patch: ProxyFormPatch | undefined
  if (
    !listenerError &&
    !targetError &&
    !bandwidthInvalid &&
    !Object.keys(pluginErrors).length
  ) {
    patch = serviceFormPatch(draft.sourceJSON, {
      ...draft.edits,
      ...(!addressDirty
        ? {}
        : addressMode
          ? serviceAddressPatch(
              { ...source, plugin: fields.plugin },
              addressDraft,
              server
            )
          : { localIP: target.host, localPort: Number(target.port) }),
    })
  }
  return {
    ...addresses,
    web,
    protocol,
    accessMode,
    domainMode: draft.domainMode,
    listenerError,
    targetError,
    pluginErrors,
    bandwidthInvalid,
    controlledListener: {
      ...listener,
      host: web ? listener.host : entry.bindHost,
      port:
        web &&
        (server?.agentId ||
          (listener.scheme === "https" ? entry.httpsPort : entry.httpPort))
          ? String(
              (listener.scheme === "https"
                ? entry.httpsPort
                : entry.httpPort) || ""
            )
          : listener.port,
    },
    generated:
      addressMode && !listenerError
        ? readServiceAccessAddress(addressDraft, server)
        : undefined,
    patch,
    valid: !!patch,
    dirty:
      addressDirty ||
      Object.keys(serviceFormPatch(draft.sourceJSON, draft.edits)).length > 0,
  }
}
