import type { ParseKeys } from "i18next"
import { WorkerRuntimeFreshness } from "./pb/api_worker"
import type { GetWorkerRuntimeResponse } from "./pb/api_worker"
import { nodeOfflineStatus, type ResourceStatus } from "./resource-status"

/** 看不到当前运行状态：只剩原因，点画空心。 */
function unconfirmed(reasonKey: ParseKeys): ResourceStatus {
  return {
    tone: "warning",
    confirmed: false,
    labelKey: "worker.status.unknown",
    detailKeys: [reasonKey],
    failures: [],
  }
}

function known(
  tone: ResourceStatus["tone"],
  labelKey: ParseKeys,
  failures: readonly string[] = []
): ResourceStatus {
  return { tone, confirmed: true, labelKey, detailKeys: [], failures }
}

export function getWorkerRuntimeStatus(
  report: GetWorkerRuntimeResponse | undefined,
  savedVersion: bigint,
  queryFailed = false,
  connection?: { online: boolean; sessionId: string }
): ResourceStatus {
  if (connection?.online === false || report?.agentConnection?.online === false)
    return nodeOfflineStatus
  if (queryFailed) return unconfirmed("agent.runtime.refreshFailed")
  const runtime = report?.runtime
  if (!report || !runtime) return unconfirmed("agent.runtime.missingReport")
  if (
    (connection &&
      connection.sessionId !== report.agentConnection?.sessionId) ||
    report.freshness !== WorkerRuntimeFreshness.FRESH
  )
    return unconfirmed("agent.runtime.staleReport")
  const target =
    report.targetVersion > savedVersion ? report.targetVersion : savedVersion
  if (runtime.attemptedVersion === target && runtime.applyError)
    return known("destructive", "worker.status.failed", [runtime.applyError])
  if (runtime.appliedVersion !== target)
    return known("warning", "worker.status.pending")
  return runtime.running
    ? known("success", "worker.status.running")
    : known("neutral", "worker.status.stopped")
}
