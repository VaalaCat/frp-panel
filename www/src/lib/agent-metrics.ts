import type { AgentInfo, AgentMetricsSample } from "./pb/types_agent"

export type AgentMetricsFreshness = "fresh" | "stale" | "missing" | "unknown"

const maxSampleAgeMs = 90_000

// getAgentMetricsFreshness 根据节点连接、样本会话和 Master 接收时间判定状态。
export function getAgentMetricsFreshness(
  agent: AgentInfo | undefined,
  sample: AgentMetricsSample | undefined,
  nowMs: number
): AgentMetricsFreshness {
  // 1. 区分没有连接信息与尚未上报。
  const connection = agent?.connection
  if (!connection) return "unknown"
  if (!sample?.metrics) return "missing"

  // 2. 离线、旧会话或超过三个采样周期的样本已过期。
  if (
    !connection.online ||
    sample.sessionId !== connection.sessionId ||
    nowMs - Number(sample.receivedAtMs) > maxSampleAgeMs
  )
    return "stale"
  return "fresh"
}
