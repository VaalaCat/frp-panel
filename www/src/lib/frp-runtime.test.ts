import assert from "node:assert/strict"
import { test } from "node:test"
import {
  GetFRPClientRuntimeResponse,
  GetFRPServerRuntimeResponse,
  FRPRuntimeFreshness,
} from "./pb/api_frp"
import { AgentConnectionInfo, AgentDesiredState } from "./pb/types_agent"
import { FRPDesiredState } from "./pb/types_frp"
import {
  getFRPRuntimeDiagnostics,
  getFRPRuntimeDisplay,
  getFRPRuntimeFailure,
  getFRPRuntimeStatus,
} from "./frp-runtime"

test("new configuration errors can coexist with a running old FRP instance", () => {
  const connection = AgentConnectionInfo.create({
    online: true,
    sessionId: "session-a",
  })
  for (const codec of [
    GetFRPClientRuntimeResponse,
    GetFRPServerRuntimeResponse,
  ]) {
    const response = codec.create({
      targetVersion: 9007199254740993n,
      freshness: FRPRuntimeFreshness.FRP_RUNTIME_FRESHNESS_FRESH,
      agentConnection: connection,
      receivedAtMs: 1000n,
      runtime: {
        running: true,
        attemptedVersion: 9007199254740993n,
        appliedVersion: 9007199254740992n,
        applyError: "invalid new configuration",
      },
    })
    assert.deepEqual(getFRPRuntimeDisplay(response, { connection }), {
      freshness: "fresh",
      running: true,
      sync: "failed",
      nodeOffline: false,
      staleReasonKey: undefined,
      desiredStopped: false,
      failure: "invalid new configuration",
    })
    assert.equal(
      getFRPRuntimeDisplay(response, { connection }, true).freshness,
      "stale"
    )
    assert.equal(
      getFRPRuntimeDisplay(response, {
        connection: { ...connection, sessionId: "session-b" },
      }).freshness,
      "stale"
    )
    assert.equal(
      getFRPRuntimeDisplay(response, {
        connection: { ...connection, online: false },
      }).sync,
      "unknown"
    )
  }
})
test("missing or stale reports do not become a currently healthy instance", () => {
  const connection = AgentConnectionInfo.create({
    online: true,
    sessionId: "session-a",
  })
  assert.deepEqual(getFRPRuntimeDisplay(undefined, { connection }), {
    freshness: "unknown",
    running: undefined,
    sync: "unknown",
    nodeOffline: false,
    staleReasonKey: undefined,
    desiredStopped: false,
    failure: undefined,
  })
  const response = GetFRPServerRuntimeResponse.create({
    targetVersion: 4n,
    agentConnection: connection,
    freshness: FRPRuntimeFreshness.FRP_RUNTIME_FRESHNESS_STALE,
    runtime: { running: false, appliedVersion: 4n },
  })
  assert.deepEqual(getFRPRuntimeDisplay(response, { connection }), {
    freshness: "stale",
    running: false,
    sync: "unknown",
    nodeOffline: false,
    staleReasonKey: "agent.runtime.reportOutdated",
    desiredStopped: false,
    failure: undefined,
  })
  response.freshness = FRPRuntimeFreshness.FRP_RUNTIME_FRESHNESS_FRESH
  assert.equal(getFRPRuntimeDisplay(response, { connection }).sync, "applied")
})

test("runtime status follows freshness, sync and failures", () => {
  const connection = AgentConnectionInfo.create({
    online: true,
    sessionId: "session-a",
  })
  const response = GetFRPClientRuntimeResponse.create({
    targetVersion: 4n,
    agentConnection: connection,
    freshness: FRPRuntimeFreshness.FRP_RUNTIME_FRESHNESS_FRESH,
    runtime: { running: true, appliedVersion: 4n },
  })
  const status = (...args: Parameters<typeof getFRPRuntimeDisplay>) =>
    getFRPRuntimeStatus(getFRPRuntimeDisplay(...args))

  assert.deepEqual(status(response, { connection }), {
    tone: "success",
    confirmed: true,
    labelKey: "agent.runtime.running",
    detailKeys: ["agent.runtime.applied"],
    failures: [],
  })

  response.runtime!.running = false
  response.runtime!.desiredState = FRPDesiredState.FRP_DESIRED_STATE_STOPPED
  const stopped = status(response, { connection })
  assert.equal(stopped.tone, "neutral")
  assert.equal(stopped.confirmed, true)
  assert.equal(stopped.labelKey, "agent.runtime.stopped")
  response.runtime!.desiredState = FRPDesiredState.FRP_DESIRED_STATE_RUNNING

  response.runtime!.running = true
  response.freshness = FRPRuntimeFreshness.FRP_RUNTIME_FRESHNESS_STALE
  const stale = status(response, { connection })
  assert.equal(stale.tone, "warning")
  assert.equal(stale.confirmed, false)
  assert.equal(stale.labelKey, "agent.runtime.previousRunning")
  assert.equal(stale.detailKeys[0], "agent.runtime.staleReport")
  assert.equal(stale.detailKeys[1], "agent.runtime.reportOutdated")
  response.freshness = FRPRuntimeFreshness.FRP_RUNTIME_FRESHNESS_FRESH

  const missing = status(undefined, { connection })
  assert.equal(missing.tone, "warning")
  assert.equal(missing.confirmed, false)
  assert.equal(missing.labelKey, "common.unknown")
  assert.deepEqual(missing.detailKeys, ["agent.runtime.missingReport"])

  const pending = status(response, { connection }, false, 5n)
  assert.equal(pending.tone, "warning")
  assert.equal(pending.confirmed, true)
  assert.equal(pending.labelKey, "agent.runtime.pending")

  response.runtime!.running = false
  response.runtime!.runError = "port already in use"
  const failed = status(response, { connection })
  assert.equal(failed.tone, "destructive")
  assert.equal(failed.confirmed, true)
  assert.equal(failed.labelKey, "agent.runtime.stopped")
  assert.deepEqual(failed.failures, ["port already in use"])
})

test("an offline node is reported before report freshness", () => {
  const connection = AgentConnectionInfo.create({
    online: true,
    sessionId: "session-a",
  })
  const offline = AgentConnectionInfo.create({
    online: false,
    sessionId: "session-a",
  })
  const withoutReport = GetFRPClientRuntimeResponse.create({
    agentConnection: offline,
  })
  const display = getFRPRuntimeDisplay(withoutReport, { connection })
  assert.equal(display.nodeOffline, true)
  const expected = {
    tone: "destructive",
    confirmed: true,
    labelKey: "agent.runtime.nodeOffline",
    detailKeys: [],
    failures: [],
  }
  assert.deepEqual(getFRPRuntimeStatus(display), expected)

  const withStaleReport = GetFRPClientRuntimeResponse.create({
    agentConnection: offline,
    freshness: FRPRuntimeFreshness.FRP_RUNTIME_FRESHNESS_STALE,
    runtime: { running: true },
  })
  assert.deepEqual(
    getFRPRuntimeStatus(getFRPRuntimeDisplay(withStaleReport, { connection })),
    expected
  )
})

test("stale reports name why they are stale", () => {
  const connection = AgentConnectionInfo.create({
    online: true,
    sessionId: "session-a",
  })
  const response = GetFRPClientRuntimeResponse.create({
    targetVersion: 4n,
    agentConnection: connection,
    freshness: FRPRuntimeFreshness.FRP_RUNTIME_FRESHNESS_FRESH,
    runtime: { running: true, appliedVersion: 4n },
  })
  assert.equal(
    getFRPRuntimeDisplay(response, {
      connection: { ...connection, sessionId: "session-b" },
    }).staleReasonKey,
    "agent.runtime.connectionChanged"
  )
  assert.equal(
    getFRPRuntimeDisplay(response, { connection }, true).staleReasonKey,
    "agent.runtime.refreshFailed"
  )
  response.freshness = FRPRuntimeFreshness.FRP_RUNTIME_FRESHNESS_STALE
  assert.equal(
    getFRPRuntimeDisplay(response, { connection }).staleReasonKey,
    "agent.runtime.reportOutdated"
  )
})

test("a report names why the instance is not running", () => {
  const report = (
    running: boolean,
    runError = "",
    restoreError = "",
    applyError = ""
  ) =>
    GetFRPClientRuntimeResponse.create({
      runtime: { running, runError, restoreError, applyError },
    }).runtime

  assert.equal(getFRPRuntimeFailure(undefined, "unknown"), undefined)
  assert.equal(
    getFRPRuntimeFailure(report(true, "port in use"), "applied"),
    undefined
  )
  assert.equal(getFRPRuntimeFailure(report(false), "applied"), undefined)
  assert.equal(
    getFRPRuntimeFailure(
      report(false, "port in use", "restore failed", "bad port"),
      "failed"
    ),
    "port in use"
  )
  assert.equal(
    getFRPRuntimeFailure(
      report(false, "", "restore failed", "bad port"),
      "failed"
    ),
    "restore failed"
  )
  assert.equal(
    getFRPRuntimeFailure(report(false, "", "", "bad port"), "failed"),
    "bad port"
  )
  // 旧版本的应用错误不算当前失败；实例确实停了的原因仍然算。
  assert.equal(
    getFRPRuntimeFailure(report(false, "", "", "bad port"), "pending"),
    undefined
  )
  assert.equal(
    getFRPRuntimeFailure(
      report(false, "port in use", "", "bad port"),
      "pending"
    ),
    "port in use"
  )
})

test("a running instance only fails when the current target failed to apply", () => {
  const runtime = GetFRPClientRuntimeResponse.create({
    runtime: { running: true, applyError: "bad port" },
  }).runtime
  assert.equal(getFRPRuntimeFailure(runtime, "failed"), "bad port")
  // 更新的目标还在等待同步：旧的应用错误已经被取代。
  assert.equal(getFRPRuntimeFailure(runtime, "pending"), undefined)
})

const node = AgentConnectionInfo.create({ online: true, sessionId: "session" })
/** 网关和连接器各一份同样的当前报告，目标版本是 3。 */
const freshReports = (runtime: {
  running: boolean
  attemptedVersion: bigint
  appliedVersion: bigint
  applyError?: string
  runError?: string
  desiredState: FRPDesiredState
}) =>
  [GetFRPClientRuntimeResponse, GetFRPServerRuntimeResponse].map((codec) =>
    codec.create({
      targetVersion: 3n,
      freshness: FRPRuntimeFreshness.FRP_RUNTIME_FRESHNESS_FRESH,
      agentConnection: node,
      runtime,
    })
  )

test("a first configuration that failed to apply is a failure, not a stop", () => {
  for (const response of freshReports({
    running: false,
    attemptedVersion: 3n,
    appliedVersion: 0n,
    applyError: "bad port",
    desiredState: FRPDesiredState.FRP_DESIRED_STATE_RUNNING,
  })) {
    const status = getFRPRuntimeStatus(
      getFRPRuntimeDisplay(response, { connection: node })
    )
    assert.equal(status.tone, "destructive")
    assert.equal(status.confirmed, true)
    assert.equal(status.labelKey, "agent.runtime.stopped")
    assert.ok(status.detailKeys.includes("agent.runtime.failed"))
    assert.deepEqual(status.failures, ["bad port"])
  }
})

test("a new configuration that failed while the old one runs stays unconfirmed", () => {
  for (const response of freshReports({
    running: true,
    attemptedVersion: 3n,
    appliedVersion: 2n,
    applyError: "bad port",
    desiredState: FRPDesiredState.FRP_DESIRED_STATE_RUNNING,
  }))
    assert.deepEqual(
      getFRPRuntimeStatus(getFRPRuntimeDisplay(response, { connection: node })),
      {
        tone: "warning",
        confirmed: false,
        labelKey: "agent.runtime.previousRunning",
        detailKeys: ["agent.runtime.failed"],
        failures: ["bad port"],
      }
    )
})

test("a crashed instance is a failure with its exit error", () => {
  for (const response of freshReports({
    running: false,
    attemptedVersion: 3n,
    appliedVersion: 3n,
    runError: "connection refused",
    desiredState: FRPDesiredState.FRP_DESIRED_STATE_RUNNING,
  })) {
    const status = getFRPRuntimeStatus(
      getFRPRuntimeDisplay(response, { connection: node })
    )
    assert.equal(status.tone, "destructive")
    assert.equal(status.confirmed, true)
    assert.equal(status.labelKey, "agent.runtime.stopped")
    assert.deepEqual(status.failures, ["connection refused"])
  }
})

test("only a desired stop is grey; an instance that should run but does not is red", () => {
  const stopped = (
    desiredState: FRPDesiredState,
    nodeState = AgentDesiredState.RUNNING,
    runError = ""
  ) =>
    freshReports({
      running: false,
      attemptedVersion: 3n,
      appliedVersion: 3n,
      runError,
      desiredState,
    }).map((response) =>
      getFRPRuntimeStatus(
        getFRPRuntimeDisplay(response, {
          connection: node,
          desiredState: nodeState,
        })
      )
    )

  for (const status of stopped(FRPDesiredState.FRP_DESIRED_STATE_STOPPED))
    assert.deepEqual(status, {
      tone: "neutral",
      confirmed: true,
      labelKey: "agent.runtime.stopped",
      detailKeys: ["agent.runtime.applied"],
      failures: [],
    })
  for (const status of stopped(FRPDesiredState.FRP_DESIRED_STATE_RUNNING))
    assert.deepEqual(status, {
      tone: "destructive",
      confirmed: true,
      labelKey: "agent.runtime.stopped",
      detailKeys: ["agent.runtime.applied"],
      failures: [],
    })
  // 节点整体停止时，期望运行的实例也按期望停止。
  for (const status of stopped(
    FRPDesiredState.FRP_DESIRED_STATE_RUNNING,
    AgentDesiredState.STOPPED
  ))
    assert.equal(status.tone, "neutral")
  // 停止前残留的退出错误不让按期望停止的实例变红。
  for (const status of stopped(
    FRPDesiredState.FRP_DESIRED_STATE_STOPPED,
    AgentDesiredState.RUNNING,
    "connection refused"
  )) {
    assert.equal(status.tone, "neutral")
    assert.deepEqual(status.failures, [])
  }
})

test("a fixed configuration waiting to sync is pending, not the old apply error", () => {
  for (const response of freshReports({
    running: false,
    attemptedVersion: 2n,
    appliedVersion: 0n,
    applyError: "bad port",
    desiredState: FRPDesiredState.FRP_DESIRED_STATE_RUNNING,
  })) {
    const display = getFRPRuntimeDisplay(response, { connection: node })
    assert.equal(display.sync, "pending")
    assert.deepEqual(getFRPRuntimeStatus(display), {
      tone: "warning",
      confirmed: true,
      labelKey: "agent.runtime.pending",
      detailKeys: [],
      failures: [],
    })
    // 旧版本的错误原文仍在诊断里。
    assert.deepEqual(getFRPRuntimeDiagnostics(response.runtime), ["bad port"])
  }
})
