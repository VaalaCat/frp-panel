import type { TFunction } from "i18next"
import { formatTimestamp, type Locale } from "@/i18n"
import type { AgentInfo } from "./pb/types_agent"
import { unknownStatus, type ResourceStatus } from "./resource-status"

/** agent 未加载、查询失败或关系图非活动时传 undefined，按没有 connection 处理。 */
export function getAgentConnectionStatus(
  agent: AgentInfo | undefined
): ResourceStatus {
  const connection = agent?.connection
  if (!agent || !connection) return unknownStatus
  if (connection.online)
    return {
      tone: "success",
      confirmed: true,
      labelKey: "agent.connection.online",
      detailKeys: [],
      failures: [],
    }
  if (agent.lastSeenAtMs === 0n)
    return {
      tone: "warning",
      confirmed: false,
      labelKey: "agent.connection.waiting",
      detailKeys: [],
      failures: [],
    }
  return {
    tone: "destructive",
    confirmed: true,
    labelKey: "agent.connection.offline",
    detailKeys: [],
    failures: [],
  }
}

export function formatAgentLastSeen(
  agent: AgentInfo,
  language: Locale,
  t: TFunction
): string {
  if (agent.lastSeenAtMs === 0n) return t("agent.neverConnected")
  return formatTimestamp(agent.lastSeenAtMs, language) ?? t("common.unknown")
}
