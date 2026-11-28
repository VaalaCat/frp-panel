import { FRPRuntimeFreshness } from "./pb/api_frp"
import type {
  GetFRPClientRuntimeResponse,
  GetFRPServerRuntimeResponse,
} from "./pb/api_frp"
import { AgentDesiredState, type AgentConnectionInfo } from "./pb/types_agent"
import { FRPDesiredState } from "./pb/types_frp"
import type { ParseKeys } from "i18next"
import {
  nodeOfflineStatus,
  unknownStatus,
  type ResourceStatus,
} from "./resource-status"

export type FRPRuntimeResponse =
  GetFRPClientRuntimeResponse | GetFRPServerRuntimeResponse

/** 实例所在节点：连接决定报告新旧，期望状态为停止时实例也按期望停止。 */
export type FRPRuntimeAgent = {
  connection?: AgentConnectionInfo
  desiredState?: AgentDesiredState
}

export type FRPRuntimeDisplay = {
  freshness: "fresh" | "stale" | "unknown"
  running: boolean | undefined
  sync: "applied" | "pending" | "failed" | "unknown"
  /** response.agentConnection 存在且 online === false。 */
  nodeOffline: boolean
  /** 只在 freshness === "stale" 时有值。 */
  staleReasonKey: ParseKeys | undefined
  /** 报告里的期望状态是停止，或所在节点整体停止。 */
  desiredStopped: boolean
  /** 报告里的失败原文，见 getFRPRuntimeFailure。 */
  failure: string | undefined
}

/**
 * 报告里的失败原文。applyError 只在属于当前目标（sync 为 failed）时算：
 * 更新的目标还在等待同步时，旧版本的应用错误已被取代，只留在诊断里。
 * 没在运行时依次是 runError、restoreError、当前目标的 applyError；
 * 在运行时只有当前目标的 applyError（旧配置仍在运行）。
 */
export function getFRPRuntimeFailure(
  runtime: FRPRuntimeResponse["runtime"],
  sync: FRPRuntimeDisplay["sync"]
): string | undefined {
  if (!runtime) return undefined
  const applyError = sync === "failed" ? runtime.applyError : ""
  if (runtime.running) return applyError || undefined
  return runtime.runError || runtime.restoreError || applyError || undefined
}

/** 报告里全部非空的错误原文，用于详情和关系图的诊断。 */
export function getFRPRuntimeDiagnostics(
  runtime: FRPRuntimeResponse["runtime"]
): string[] {
  return [runtime?.applyError, runtime?.restoreError, runtime?.runError].filter(
    (error): error is string => !!error
  )
}

export function getFRPRuntimeDisplay(
  response: FRPRuntimeResponse | undefined,
  agent: FRPRuntimeAgent | undefined,
  updateFailed = false,
  expectedVersion = 0n
): FRPRuntimeDisplay {
  const connection = agent?.connection
  const nodeOffline = response?.agentConnection?.online === false
  const runtime = response?.runtime
  const desiredStopped =
    agent?.desiredState === AgentDesiredState.STOPPED ||
    runtime?.desiredState === FRPDesiredState.FRP_DESIRED_STATE_STOPPED
  if (!response || !runtime)
    return {
      freshness: "unknown",
      running: undefined,
      sync: "unknown",
      nodeOffline,
      staleReasonKey: undefined,
      desiredStopped,
      failure: undefined,
    }
  const fresh =
    !updateFailed &&
    response.freshness === FRPRuntimeFreshness.FRP_RUNTIME_FRESHNESS_FRESH &&
    !!connection?.online &&
    !!response.agentConnection?.online &&
    !!connection.sessionId &&
    response.agentConnection.sessionId === connection.sessionId
  const targetVersion =
    response.targetVersion > expectedVersion
      ? response.targetVersion
      : expectedVersion
  const sync = fresh
    ? targetVersion === runtime.appliedVersion
      ? "applied"
      : runtime.attemptedVersion === targetVersion && runtime.applyError
        ? "failed"
        : "pending"
    : "unknown"
  return {
    freshness: fresh ? "fresh" : "stale",
    running: runtime.running,
    sync,
    nodeOffline,
    staleReasonKey: fresh
      ? undefined
      : getStaleReasonKey(response, connection, updateFailed),
    desiredStopped,
    failure: getFRPRuntimeFailure(runtime, sync),
  }
}

function getStaleReasonKey(
  response: FRPRuntimeResponse,
  connection: AgentConnectionInfo | undefined,
  updateFailed: boolean
): ParseKeys {
  if (updateFailed) return "agent.runtime.refreshFailed"
  if (
    connection?.online === false ||
    response.agentConnection?.online === false
  )
    return "agent.runtime.nodeOffline"
  const sessionId = connection?.sessionId
  const reportSessionId = response.agentConnection?.sessionId
  if (!sessionId || !reportSessionId)
    return "agent.runtime.connectionUnconfirmed"
  if (sessionId !== reportSessionId) return "agent.runtime.connectionChanged"
  return "agent.runtime.reportOutdated"
}

const syncDetailKeys: Partial<Record<FRPRuntimeDisplay["sync"], ParseKeys>> = {
  applied: "agent.runtime.applied",
  pending: "agent.runtime.pending",
  failed: "agent.runtime.failed",
}

export function getFRPRuntimeStatus(
  display: FRPRuntimeDisplay
): ResourceStatus {
  if (display.nodeOffline) return nodeOfflineStatus
  if (display.freshness === "unknown")
    return {
      ...unknownStatus,
      detailKeys: ["agent.runtime.missingReport"],
      failures: [],
    }
  if (display.freshness === "stale")
    return {
      tone: "warning",
      confirmed: false,
      labelKey:
        display.running === undefined
          ? "common.unknown"
          : display.running
            ? "agent.runtime.previousRunning"
            : "agent.runtime.stopped",
      detailKeys: display.staleReasonKey
        ? ["agent.runtime.staleReport", display.staleReasonKey]
        : ["agent.runtime.staleReport"],
      failures: [],
    }
  const syncKey = syncDetailKeys[display.sync]
  const syncDetails = syncKey ? [syncKey] : []
  const failures = display.failure ? [display.failure] : []
  // 当前目标应用失败，旧配置还在运行：不算确认在运行。
  if (display.running && display.failure)
    return {
      tone: "warning",
      confirmed: false,
      labelKey: "agent.runtime.previousRunning",
      detailKeys: syncDetails,
      failures,
    }
  // 按期望停止时，残留的失败不再算失败。
  if (display.failure && !display.desiredStopped)
    return {
      tone: "destructive",
      confirmed: true,
      labelKey: "agent.runtime.stopped",
      detailKeys: syncDetails,
      failures,
    }
  if (display.sync === "pending")
    return {
      tone: "warning",
      confirmed: true,
      labelKey: "agent.runtime.pending",
      detailKeys: [],
      failures: [],
    }
  if (display.running === undefined)
    return {
      ...unknownStatus,
      detailKeys: syncDetails,
      failures: [],
    }
  if (display.running)
    return {
      tone: "success",
      confirmed: true,
      labelKey: "agent.runtime.running",
      detailKeys: syncDetails,
      failures: [],
    }
  // 没在运行：按期望停止是灰色，否则是该运行却没在运行。
  return {
    tone: display.desiredStopped ? "neutral" : "destructive",
    confirmed: true,
    labelKey: "agent.runtime.stopped",
    detailKeys: syncDetails,
    failures: [],
  }
}
