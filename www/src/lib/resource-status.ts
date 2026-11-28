import type { ParseKeys, TFunction } from "i18next"
import { AgentDesiredState } from "./pb/types_agent"
import type { FRPDesiredState } from "./pb/types_frp"

export type StatusTone = "success" | "warning" | "destructive" | "neutral"

export type ResourceStatus = {
  tone: StatusTone
  /** false：未确认或只是历史值，画空心点。 */
  confirmed: boolean
  /** 徽标文字。 */
  labelKey: ParseKeys
  /** tooltip 或详情明细。 */
  detailKeys: readonly ParseKeys[]
  /** 后端原文错误，不翻译。 */
  failures: readonly string[]
}

/** 没有运行报告的实体（访问者）和还没算出状态的资源。 */
export const unknownStatus: ResourceStatus = Object.freeze({
  tone: "warning",
  confirmed: false,
  labelKey: "common.unknown",
  detailKeys: Object.freeze([]),
  failures: Object.freeze([]),
})

/** 所属节点已确认离线：运行状态读不到，也不再请求。 */
export const nodeOfflineStatus: ResourceStatus = Object.freeze({
  tone: "destructive",
  confirmed: true,
  labelKey: "agent.runtime.nodeOffline",
  detailKeys: Object.freeze([]),
  failures: Object.freeze([]),
})

/** 状态的完整文字：徽标文字在前，接着是明细和后端原文错误。 */
export function statusLines(status: ResourceStatus, t: TFunction): string[] {
  return [
    t(status.labelKey),
    ...status.detailKeys.map((key) => t(key)),
    ...status.failures,
  ]
}

/** AgentDesiredState 和 FRPDesiredState 的取值相同。 */
export function desiredStateKey(
  state: AgentDesiredState | FRPDesiredState
):
  | "agent.desiredState.running"
  | "agent.desiredState.stopped"
  | "common.unknown" {
  if (state === AgentDesiredState.RUNNING) return "agent.desiredState.running"
  if (state === AgentDesiredState.STOPPED) return "agent.desiredState.stopped"
  return "common.unknown"
}
