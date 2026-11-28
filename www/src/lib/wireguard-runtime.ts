import type {
  WGPeerRuntimeInfo,
  WireGuardConfig,
  WireGuardRuntimeSummary,
} from "./pb/types_wg"
import {
  nodeOfflineStatus,
  unknownStatus,
  type ResourceStatus,
} from "./resource-status"

export function getInterfaceRuntimeSummary(
  config: WireGuardConfig,
  connection: { online: boolean } | undefined,
  queryFailed = false
) {
  const summary = config.runtimeSummary
  return !queryFailed &&
    connection?.online &&
    summary &&
    Date.now() - Number(summary.reportedAtMs) <= 120_000
    ? summary
    : undefined
}

/** 接口没有「停用」操作，没在运行就是异常。 */
export function getInterfaceRuntimeStatus(
  summary: WireGuardRuntimeSummary | undefined,
  connection?: { online: boolean }
): ResourceStatus {
  if (connection?.online === false) return nodeOfflineStatus
  if (!summary)
    return {
      ...unknownStatus,
      labelKey: "wg.unknown",
      detailKeys: ["wg.runtimeOnDemand"],
    }
  return {
    tone: summary.running ? "success" : "destructive",
    confirmed: true,
    labelKey: summary.running ? "wg.running" : "wg.stopped",
    detailKeys: [],
    failures: [],
  }
}

export function runtimeBytes(bytes: bigint) {
  const units = ["B", "KiB", "MiB", "GiB", "TiB"]
  let unit = 0
  let divisor = 1n
  while (bytes >= divisor * 1024n && unit < units.length - 1) {
    divisor *= 1024n
    unit++
  }
  return `${bytes / divisor}.${(((bytes % divisor) * 100n) / divisor).toString().padStart(2, "0")} ${units[unit]}`
}
export function runtimeHandshake(peer: WGPeerRuntimeInfo) {
  return peer.lastHandshakeTimeSec
    ? new Date(
        Number(peer.lastHandshakeTimeSec) * 1000 +
          Number(peer.lastHandshakeTimeNsec / 1000000n)
      ).toLocaleString()
    : "—"
}
