import assert from "node:assert/strict"
import { test } from "node:test"
import type { TFunction } from "i18next"
import { AgentDesiredState } from "./pb/types_agent"
import { FRPDesiredState } from "./pb/types_frp"
import {
  desiredStateKey,
  nodeOfflineStatus,
  statusLines,
  type ResourceStatus,
} from "./resource-status"

test("status lines list the label, then the details, then the raw backend failures", () => {
  const t = ((key: string) => `t:${key}`) as unknown as TFunction
  const status: ResourceStatus = {
    tone: "destructive",
    confirmed: true,
    labelKey: "agent.runtime.failed",
    detailKeys: ["agent.runtime.lastKnown"],
    failures: ["dial tcp: refused"],
  }
  assert.deepEqual(statusLines(status, t), [
    "t:agent.runtime.failed",
    "t:agent.runtime.lastKnown",
    "dial tcp: refused",
  ])
  assert.deepEqual(
    statusLines({ ...status, detailKeys: [], failures: [] }, t),
    ["t:agent.runtime.failed"]
  )
})

test("node offline is a confirmed destructive status without details", () => {
  assert.deepEqual(nodeOfflineStatus, {
    tone: "destructive",
    confirmed: true,
    labelKey: "agent.runtime.nodeOffline",
    detailKeys: [],
    failures: [],
  })
})

test("node and FRP desired states share their wording", () => {
  for (const [state, key] of [
    [AgentDesiredState.RUNNING, "agent.desiredState.running"],
    [AgentDesiredState.STOPPED, "agent.desiredState.stopped"],
    [AgentDesiredState.UNSPECIFIED, "common.unknown"],
    [FRPDesiredState.FRP_DESIRED_STATE_RUNNING, "agent.desiredState.running"],
    [FRPDesiredState.FRP_DESIRED_STATE_STOPPED, "agent.desiredState.stopped"],
    [FRPDesiredState.FRP_DESIRED_STATE_UNSPECIFIED, "common.unknown"],
  ] as const)
    assert.equal(desiredStateKey(state), key)
})
