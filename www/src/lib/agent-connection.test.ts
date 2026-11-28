import assert from "node:assert/strict"
import { test } from "node:test"
import type { TFunction } from "i18next"
import { formatTimestamp } from "@/i18n"
import { AgentInfo } from "./pb/types_agent"
import {
  formatAgentLastSeen,
  getAgentConnectionStatus,
} from "./agent-connection"

test("connection status distinguishes online, offline, waiting and unknown", () => {
  const online = AgentInfo.create({
    connection: { online: true, sessionId: "s" },
  })
  assert.deepEqual(getAgentConnectionStatus(online), {
    tone: "success",
    confirmed: true,
    labelKey: "agent.connection.online",
    detailKeys: [],
    failures: [],
  })

  const offline = AgentInfo.create({
    connection: { online: false },
    lastSeenAtMs: 1700000000000n,
  })
  const offlineStatus = getAgentConnectionStatus(offline)
  assert.equal(offlineStatus.tone, "destructive")
  assert.equal(offlineStatus.confirmed, true)
  assert.equal(offlineStatus.labelKey, "agent.connection.offline")

  const waiting = AgentInfo.create({
    connection: { online: false },
    lastSeenAtMs: 0n,
  })
  const waitingStatus = getAgentConnectionStatus(waiting)
  assert.equal(waitingStatus.tone, "warning")
  assert.equal(waitingStatus.confirmed, false)
  assert.equal(waitingStatus.labelKey, "agent.connection.waiting")

  for (const agent of [AgentInfo.create(), undefined]) {
    const status = getAgentConnectionStatus(agent)
    assert.equal(status.tone, "warning")
    assert.equal(status.confirmed, false)
    assert.equal(status.labelKey, "common.unknown")
  }
})

test("last seen shows never connected for a node that never connected", () => {
  const t = ((key: string) => key) as unknown as TFunction
  assert.equal(
    formatAgentLastSeen(AgentInfo.create({ lastSeenAtMs: 0n }), "en", t),
    "agent.neverConnected"
  )
  assert.equal(
    formatAgentLastSeen(
      AgentInfo.create({ lastSeenAtMs: 1700000000000n }),
      "en",
      t
    ),
    formatTimestamp(1700000000000n, "en")
  )
})
