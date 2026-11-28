import assert from "node:assert/strict"
import { test } from "node:test"
import {
  GetWorkerRuntimeResponse,
  WorkerRuntimeFreshness,
} from "./pb/api_worker"
import { getWorkerRuntimeStatus } from "./worker-runtime"
const report = () =>
  GetWorkerRuntimeResponse.create({
    targetVersion: 4n,
    agentConnection: { online: true, sessionId: "current" },
    freshness: WorkerRuntimeFreshness.FRESH,
    runtime: { running: true, appliedVersion: 4n, attemptedVersion: 4n },
  })
const summary = (status: ReturnType<typeof getWorkerRuntimeStatus>) => ({
  tone: status.tone,
  confirmed: status.confirmed,
  labelKey: status.labelKey,
})
test("only a fresh running report for the saved target counts as running", () => {
  assert.deepEqual(summary(getWorkerRuntimeStatus(report(), 4n)), {
    tone: "success",
    confirmed: true,
    labelKey: "worker.status.running",
  })
  assert.deepEqual(summary(getWorkerRuntimeStatus(report(), 5n)), {
    tone: "warning",
    confirmed: true,
    labelKey: "worker.status.pending",
  })
})
test("offline, stale and failed reads never confirm a previous running report", () => {
  const offline = report()
  offline.agentConnection!.online = false
  assert.deepEqual(summary(getWorkerRuntimeStatus(offline, 4n)), {
    tone: "destructive",
    confirmed: true,
    labelKey: "agent.runtime.nodeOffline",
  })
  const stale = report()
  stale.freshness = WorkerRuntimeFreshness.STALE
  const staleStatus = getWorkerRuntimeStatus(stale, 4n)
  assert.deepEqual(summary(staleStatus), {
    tone: "warning",
    confirmed: false,
    labelKey: "worker.status.unknown",
  })
  assert.deepEqual(staleStatus.detailKeys, ["agent.runtime.staleReport"])
  const failed = getWorkerRuntimeStatus(report(), 4n, true)
  assert.equal(failed.confirmed, false)
  assert.equal(failed.labelKey, "worker.status.unknown")
  assert.deepEqual(failed.detailKeys, ["agent.runtime.refreshFailed"])
  const missing = getWorkerRuntimeStatus(undefined, 4n)
  assert.equal(missing.confirmed, false)
  assert.equal(missing.labelKey, "worker.status.unknown")
  assert.deepEqual(missing.detailKeys, ["agent.runtime.missingReport"])
})
test("failed target deployment retains old version without calling it running", () => {
  const failed = report()
  failed.runtime!.appliedVersion = 3n
  failed.runtime!.applyError = "syntax error"
  const status = getWorkerRuntimeStatus(failed, 4n)
  assert.deepEqual(summary(status), {
    tone: "destructive",
    confirmed: true,
    labelKey: "worker.status.failed",
  })
  assert.deepEqual(status.failures, ["syntax error"])
  failed.runtime!.attemptedVersion = 3n
  const retained = getWorkerRuntimeStatus(failed, 4n)
  assert.equal(retained.labelKey, "worker.status.pending")
  assert.deepEqual(retained.failures, [])
})
test("a stopped fresh target is distinct from no report", () => {
  const stopped = report()
  stopped.runtime!.running = false
  assert.deepEqual(summary(getWorkerRuntimeStatus(stopped, 4n)), {
    tone: "neutral",
    confirmed: true,
    labelKey: "worker.status.stopped",
  })
})

test("a report from the previous node session cannot confirm current deployment", () => {
  assert.deepEqual(
    summary(
      getWorkerRuntimeStatus(report(), 4n, false, {
        online: true,
        sessionId: "reconnected",
      })
    ),
    {
      tone: "warning",
      confirmed: false,
      labelKey: "worker.status.unknown",
    }
  )
  assert.equal(
    getWorkerRuntimeStatus(report(), 4n, false, {
      online: false,
      sessionId: "current",
    }).labelKey,
    "agent.runtime.nodeOffline"
  )
})
test("an offline node is node offline even without a report", () => {
  assert.deepEqual(
    summary(
      getWorkerRuntimeStatus(undefined, 4n, false, {
        online: false,
        sessionId: "",
      })
    ),
    {
      tone: "destructive",
      confirmed: true,
      labelKey: "agent.runtime.nodeOffline",
    }
  )
})
