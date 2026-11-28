import type { GetNetworkTopologyResponse } from "./pb/api_wg"
import type {
  WireGuardConfig,
  WireGuardLink,
  WGDeviceRuntimeInfo,
} from "./pb/types_wg"

export type ConnectionDirection = {
  localId: number
  peerId: number
  saved?: WireGuardLink
  planned?: WireGuardLink
  observed?: WireGuardLink
}
export type ConnectionPair = {
  id: string
  source: "manual" | "automatic" | "external"
  used: boolean
  directions: [ConnectionDirection, ConnectionDirection]
}
export function pairConnections(
  members: readonly WireGuardConfig[],
  planned: GetNetworkTopologyResponse,
  candidates: GetNetworkTopologyResponse,
  saved: readonly WireGuardLink[]
): ConnectionPair[] {
  const pairs = new Map<string, ConnectionPair>()
  const memberMap = new Map(members.map((member) => [member.id, member]))
  for (const [kind, links] of [
    ["saved", saved],
    ["observed", Object.values(candidates.adjs).flatMap((adj) => adj.links)],
    ["planned", Object.values(planned.adjs).flatMap((adj) => adj.links)],
  ] as const) {
    for (const link of links) {
      const a = Math.min(link.fromWireguardId, link.toWireguardId)
      const b = Math.max(link.fromWireguardId, link.toWireguardId)
      if (!a || a === b) continue
      const id = `${a}:${b}`
      let pair = pairs.get(id)
      if (!pair) {
        pair = {
          id,
          source: [a, b].some(
            (id) => memberMap.get(id)?.memberKind === "external"
          )
            ? "external"
            : "automatic",
          used: false,
          directions: [
            { localId: a, peerId: b },
            { localId: b, peerId: a },
          ],
        }
        pairs.set(id, pair)
      }
      const direction = pair.directions.find(
        (row) => row.localId === link.fromWireguardId
      )!
      direction[kind] = link
      if (kind === "saved") pair.source = "manual"
      if (kind === "planned" && link.inUse) pair.used = true
    }
  }
  return [...pairs.values()]
}
export function memberName(config?: WireGuardConfig): string {
  return (
    config?.displayName ||
    config?.agentId ||
    config?.interfaceName ||
    config?.uuid ||
    "—"
  )
}
export function memberURL(id: string): string {
  return `/wireguard/interfaces/detail?id=${id}`
}
export function normalizeWGKey(key: string): string {
  if (!/^[a-f\d]{64}$/i.test(key)) return key
  return btoa(
    String.fromCharCode(...key.match(/../g)!.map((byte) => parseInt(byte, 16)))
  )
}
export function findRuntimePeer(
  runtime: WGDeviceRuntimeInfo | undefined,
  peer: WireGuardConfig | undefined
) {
  if (!runtime || !peer) return undefined
  return runtime.peers.find((record) => {
    const key = normalizeWGKey(record.publicKey)
    return (
      (peer.publicKey && key === normalizeWGKey(peer.publicKey)) ||
      Object.entries(runtime.peerConfigMap).some(
        ([publicKey, config]) =>
          config.id === peer.id && normalizeWGKey(publicKey) === key
      )
    )
  })
}
export function connectionLatency(link?: WireGuardLink) {
  if (!link) return "—"
  return link.latencyMs === 4294967295 ? "∞" : `${link.latencyMs} ms`
}

export function connectionLatencyTone(latency?: number, unreachable = false) {
  if (unreachable || latency === 4294967295) return "destructive"
  if (latency === undefined) return "muted-foreground"
  if (latency < 50) return "success"
  if (latency < 150) return "warning"
  return "destructive"
}
