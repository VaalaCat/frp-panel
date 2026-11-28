import assert from "node:assert/strict"
import { test } from "node:test"
import { getAgentMetricsFreshness } from "./agent-metrics"
import { AgentInfo, AgentMetricsSample } from "./pb/types_agent"

test("节点样本按接收时间和连接会话判定新鲜度", () => {
  const online = AgentInfo.create({
    connection: { online: true, sessionId: "current" },
  })
  const offline = AgentInfo.create({ connection: { online: false } })
  const unknown = AgentInfo.create()
  const sample = AgentMetricsSample.create({
    receivedAtMs: 100_000n,
    sessionId: "current",
    metrics: { sampledAtMs: 1n, cpuPercent: 0 },
  })
  assert.equal(getAgentMetricsFreshness(online, sample, 190_000), "fresh")
  assert.equal(getAgentMetricsFreshness(online, sample, 190_001), "stale")
  assert.equal(getAgentMetricsFreshness(offline, sample, 110_000), "stale")
  assert.equal(
    getAgentMetricsFreshness(
      online,
      { ...sample, sessionId: "previous" },
      110_000
    ),
    "stale"
  )
  assert.equal(getAgentMetricsFreshness(online, undefined, 110_000), "missing")
  assert.equal(getAgentMetricsFreshness(offline, undefined, 110_000), "missing")
  assert.equal(getAgentMetricsFreshness(unknown, sample, 110_000), "unknown")
})
