import type { ParseKeys, TFunction } from "i18next"
import {
  AclConfig,
  Endpoint,
  WireGuardConfig,
  WireGuardLink,
  WireGuardLinkDialMode,
  WGDeviceRuntimeInfo,
} from "./pb/types_wg"

export function parseNetworkAcl(text: string): AclConfig | undefined {
  if (!text.trim()) return undefined
  const json: unknown = JSON.parse(text)
  if (
    !json ||
    typeof json !== "object" ||
    !Array.isArray((json as { acls?: unknown }).acls)
  )
    throw new Error("wg.invalidAcl")
  const acl = AclConfig.fromJson(
    json as Parameters<typeof AclConfig.fromJson>[0]
  )
  if (acl.acls.some((rule) => !["accept", "deny"].includes(rule.action)))
    throw new Error("wg.invalidAcl")
  return acl
}
export function buildLinkPayload(
  draft: WireGuardLink,
  from: WireGuardConfig,
  to: WireGuardConfig
): WireGuardLink {
  if (
    !from.id ||
    !to.id ||
    from.id === to.id ||
    from.id !== draft.fromWireguardId ||
    to.id !== draft.toWireguardId ||
    !from.networkId ||
    from.networkId !== to.networkId ||
    [from, to].some((member) => member.memberKind === "external")
  )
    throw new Error("wg.invalidLink")
  const payload = WireGuardLink.clone(draft)
  payload.fromWireguardUuid = from.uuid
  payload.toWireguardUuid = to.uuid
  if (payload.dialMode !== WireGuardLinkDialMode.ACTIVE) {
    payload.toEndpoint = undefined
    payload.active = false
  } else {
    const endpoint = to.advertisedEndpoints.find(
      (ep) => ep.id === payload.toEndpoint?.id && ep.wireguardId === to.id
    )
    if (!endpoint) throw new Error("wg.selectEndpoint")
    if (
      (endpoint.type === "ws" || /^wss?:/.test(endpoint.uri)) &&
      [from, to].some((member) => member.backendType === "kernel")
    )
      throw new Error("wg.kernelUdpOnly")
    payload.toEndpoint = { ...endpoint, wireguardUuid: to.uuid }
    payload.active = true
  }
  return payload
}
// 留空的 WS 端口在后端被存成 UDP 端口。已保存的 WS 端口为 0 或等于 UDP 端口时，
// 接口跟随 UDP 端口，草稿里统一用 0 表示，提交 0 后端会换成新的 UDP 端口。
export function followUdpPort(saved: WireGuardConfig): WireGuardConfig {
  return saved.wsListenPort === saved.listenPort
    ? { ...saved, wsListenPort: 0 }
    : saved
}
const recreateFields = [
  "agentId",
  "id",
  "interfaceName",
  "privateKey",
  "localAddress",
  "listenPort",
  "wsListenPort",
  "useGvisorNet",
  "networkId",
  "advertisedRoutes",
  "advertisedRoutesMasquerade",
  "backendType",
] as const
type RecreateField = (typeof recreateFields)[number] | "interfaceMtu"
// 与表单上同一字段的标签一致；id 是固定的 "ID"，privateKey 不列出。
const recreateLabelKeys: Record<
  Exclude<RecreateField, "id" | "privateKey">,
  ParseKeys
> = {
  agentId: "ingress.node",
  interfaceName: "wg.interfaceName",
  localAddress: "wg.localAddress",
  listenPort: "wg.listenPort",
  wsListenPort: "wg.wsListenPort",
  useGvisorNet: "wg.networkStack",
  networkId: "wg.network",
  advertisedRoutes: "wg.advertisedRoutes",
  advertisedRoutesMasquerade: "wg.masquerade",
  backendType: "wg.backend",
  interfaceMtu: "wg.mtu",
}
export function interfaceRecreateChanges(
  baseline: WireGuardConfig,
  draft: WireGuardConfig
): RecreateField[] {
  const saved = followUdpPort(baseline)
  return [
    ...recreateFields.filter(
      (field) => JSON.stringify(saved[field]) !== JSON.stringify(draft[field])
    ),
    ...((saved.interfaceMtu || 1400) !== (draft.interfaceMtu || 1400)
      ? (["interfaceMtu"] as const)
      : []),
  ]
}
function recreateValue(
  field: RecreateField,
  config: WireGuardConfig,
  t: TFunction,
  nodeName: (agentId: string) => string
): string {
  switch (field) {
    case "agentId":
      return config.agentId ? nodeName(config.agentId) : "—"
    case "useGvisorNet":
      return t(config.useGvisorNet ? "wg.gvisor" : "wg.systemTun")
    case "backendType":
      return t(config.backendType === "kernel" ? "wg.kernel" : "wg.embedded")
    case "advertisedRoutesMasquerade":
      return t(config.advertisedRoutesMasquerade ? "common.on" : "common.off")
    case "wsListenPort":
      // 0 表示跟随 UDP 端口，表单里显示为空并以 UDP 端口作占位
      return String(config.wsListenPort || config.listenPort)
    case "interfaceMtu":
      return String(config.interfaceMtu || 1400)
    default: {
      const value = config[field]
      if (Array.isArray(value)) return value.length ? value.join(", ") : "—"
      return value === "" || value === undefined ? "—" : String(value)
    }
  }
}
// 重建确认里的变化行，字段集合由 interfaceRecreateChanges 决定。
export function interfaceRecreateRows(
  baseline: WireGuardConfig,
  draft: WireGuardConfig,
  t: TFunction,
  nodeName: (agentId: string) => string
): { label: string; before: string; after: string }[] {
  const saved = followUdpPort(baseline)
  return interfaceRecreateChanges(baseline, draft).flatMap((field) =>
    field === "privateKey"
      ? []
      : [
          {
            label: field === "id" ? "ID" : t(recreateLabelKeys[field]),
            before: recreateValue(field, saved, t, nodeName),
            after: recreateValue(field, draft, t, nodeName),
          },
        ]
  )
}
export function redactRuntime(info: WGDeviceRuntimeInfo): WGDeviceRuntimeInfo {
  const copy = WGDeviceRuntimeInfo.clone(info)
  copy.privateKey = ""
  copy.peers.forEach((peer) => {
    peer.presharedKey = ""
  })
  Object.values(copy.peerConfigMap).forEach((peer) => {
    peer.presharedKey = ""
  })
  return copy
}
export function parseEndpoint(
  text: string,
  wireguardId: number,
  agentId: string
) {
  let url: URL
  try {
    url = new URL(text.trim())
  } catch {
    throw new Error("wg.invalidEndpoint")
  }
  if (
    !["udp:", "ws:", "wss:"].includes(url.protocol) ||
    !url.hostname ||
    url.username ||
    url.password ||
    url.hash ||
    url.search ||
    (url.protocol === "udp:" && url.pathname && url.pathname !== "/")
  )
    throw new Error("wg.invalidEndpoint")
  const port = Number(
    url.port ||
      (url.protocol === "ws:" ? 80 : url.protocol === "wss:" ? 443 : 0)
  )
  if (!Number.isInteger(port) || port < 1 || port > 65535)
    throw new Error("wg.invalidEndpoint")
  return {
    host: url.hostname.replace(/^\[|\]$/g, ""),
    port,
    type: url.protocol === "udp:" ? "udp" : "ws",
    uri: url.protocol === "udp:" ? "" : url.href,
    wireguardId,
    agentId,
  }
}
export function endpointURI(endpoint?: Endpoint): string {
  if (!endpoint) return ""
  if (endpoint.uri) return endpoint.uri
  const host = endpoint.host.includes(":")
    ? `[${endpoint.host}]`
    : endpoint.host
  return `udp://${host}:${endpoint.port}`
}
