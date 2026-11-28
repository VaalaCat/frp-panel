import type { WireGuardConfig } from "./pb/types_wg"
import type { GetNetworkTopologyResponse } from "./pb/api_wg"
type CIDR = { value: bigint; prefix: number; bits: number }
function parseCIDR(text: string): CIDR | undefined {
  const parts = text.trim().split("/")
  if (parts.length > 2 || !parts[0]) return
  const address = parts[0]
  let value = 0n
  const bits = address.includes(":") ? 128 : 32
  if (bits === 32) {
    const octets = address.split(".")
    if (
      octets.length !== 4 ||
      octets.some((octet) => !/^\d{1,3}$/.test(octet) || Number(octet) > 255)
    )
      return
    for (const octet of octets) value = (value << 8n) | BigInt(octet)
  } else {
    let normalized: string
    try {
      normalized = new URL(`http://[${address}]/`).hostname.slice(1, -1)
    } catch {
      return
    }
    const halves = normalized.split("::")
    const left = halves[0] ? halves[0].split(":") : []
    const right = halves[1] ? halves[1].split(":") : []
    const words =
      halves.length === 2
        ? [
            ...left,
            ...Array(8 - left.length - right.length).fill("0"),
            ...right,
          ]
        : left
    if (words.length !== 8) return
    for (const word of words) value = (value << 16n) | BigInt(`0x${word}`)
  }
  const prefix = parts[1] === undefined ? bits : Number(parts[1])
  if (
    !/^\d+$/.test(parts[1] ?? String(bits)) ||
    !Number.isInteger(prefix) ||
    prefix < 0 ||
    prefix > bits
  )
    return
  return { value, prefix, bits }
}
export function cidrContains(container: string, target: string): boolean {
  const outer = parseCIDR(container),
    inner = parseCIDR(target)
  if (
    !outer ||
    !inner ||
    outer.bits !== inner.bits ||
    outer.prefix > inner.prefix
  )
    return false
  const shift = BigInt(outer.bits - outer.prefix)
  return outer.value >> shift === inner.value >> shift
}
export function interfaceRoutes(member: WireGuardConfig): string[] {
  const address = member.localAddress.split("/")[0]
  return [
    ...(address ? [`${address}/${address.includes(":") ? 128 : 32}`] : []),
    ...member.advertisedRoutes,
  ]
}
export type RouteTrace = {
  interfaceIds: number[]
  targetId?: number
  status: "reached" | "missing" | "ambiguous" | "loop" | "unknown-target"
}
export function traceRoute(
  sourceId: number,
  targetCidr: string,
  members: readonly WireGuardConfig[],
  planned: GetNetworkTopologyResponse
): RouteTrace {
  const owners = members
    .flatMap((member) =>
      interfaceRoutes(member)
        .filter((route) => cidrContains(route, targetCidr))
        .map((route) => ({ id: member.id, prefix: parseCIDR(route)!.prefix }))
    )
    .sort((a, b) => b.prefix - a.prefix)
  const targetIds = [
    ...new Set(
      owners
        .filter((owner) => owner.prefix === owners[0]?.prefix)
        .map((owner) => owner.id)
    ),
  ]
  const trace: RouteTrace = {
    interfaceIds: members.some((member) => member.id === sourceId)
      ? [sourceId]
      : [],
    status: "missing",
    ...(targetIds.length === 1 ? { targetId: targetIds[0] } : {}),
  }
  if (targetIds.length > 1) return { ...trace, status: "ambiguous" }
  if (!targetIds.length) return { ...trace, status: "unknown-target" }
  const visited = new Set([sourceId])
  while (trace.interfaceIds.length) {
    const localId = trace.interfaceIds.at(-1)!
    if (localId === trace.targetId) return { ...trace, status: "reached" }
    const routes = (planned.adjs[localId]?.links ?? [])
      .filter((link) => link.inUse)
      .flatMap((link) =>
        link.routes
          .filter((route) => cidrContains(route, targetCidr))
          .map((route) => ({ link, prefix: parseCIDR(route)!.prefix }))
      )
      .sort((a, b) => b.prefix - a.prefix)
    const nextIds = [
      ...new Set(
        routes
          .filter((route) => route.prefix === routes[0]?.prefix)
          .map((route) => route.link.toWireguardId)
      ),
    ]
    if (nextIds.length > 1) return { ...trace, status: "ambiguous" }
    if (!nextIds.length || !members.some((member) => member.id === nextIds[0]))
      return trace
    if (visited.has(nextIds[0])) return { ...trace, status: "loop" }
    visited.add(nextIds[0])
    trace.interfaceIds.push(nextIds[0])
  }
  return trace
}
