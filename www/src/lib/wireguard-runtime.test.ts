import assert from "node:assert/strict"
import { test } from "node:test"
import { WireGuardConfig, WireGuardRuntimeSummary } from "./pb/types_wg"
import {
  getInterfaceRuntimeStatus,
  getInterfaceRuntimeSummary,
} from "./wireguard-runtime"

test("interface status uses a recent report from an online node", () => {
  const runtimeSummary = WireGuardRuntimeSummary.create({
    running: true,
    reportedAtMs: BigInt(Date.now()),
    connectedPeers: 1,
    peerCount: 2,
  })
  const config = WireGuardConfig.create({ runtimeSummary })
  assert.equal(
    getInterfaceRuntimeSummary(config, { online: true }),
    config.runtimeSummary
  )
  assert.equal(getInterfaceRuntimeSummary(config, { online: false }), undefined)
  assert.equal(getInterfaceRuntimeSummary(config, undefined), undefined)
  assert.equal(
    getInterfaceRuntimeSummary(config, { online: true }, true),
    undefined
  )
  assert.equal(
    getInterfaceRuntimeSummary(
      {
        ...config,
        runtimeSummary: {
          ...runtimeSummary,
          reportedAtMs: BigInt(Date.now() - 120_001),
        },
      },
      { online: true }
    ),
    undefined
  )
  assert.equal(
    getInterfaceRuntimeSummary(
      { ...config, runtimeSummary: { ...runtimeSummary, running: false } },
      { online: true }
    )?.running,
    false
  )
})
test("interface status puts an offline node first", () => {
  const summary = WireGuardRuntimeSummary.create({
    running: true,
    reportedAtMs: BigInt(Date.now()),
  })
  const view = (status: ReturnType<typeof getInterfaceRuntimeStatus>) => ({
    tone: status.tone,
    confirmed: status.confirmed,
    labelKey: status.labelKey,
    detailKeys: status.detailKeys,
    failures: status.failures,
  })
  assert.deepEqual(view(getInterfaceRuntimeStatus(summary, { online: true })), {
    tone: "success",
    confirmed: true,
    labelKey: "wg.running",
    detailKeys: [],
    failures: [],
  })
  assert.deepEqual(
    view(
      getInterfaceRuntimeStatus(
        { ...summary, running: false },
        { online: true }
      )
    ),
    {
      tone: "destructive",
      confirmed: true,
      labelKey: "wg.stopped",
      detailKeys: [],
      failures: [],
    }
  )
  assert.deepEqual(
    view(getInterfaceRuntimeStatus(undefined, { online: true })),
    {
      tone: "warning",
      confirmed: false,
      labelKey: "wg.unknown",
      detailKeys: ["wg.runtimeOnDemand"],
      failures: [],
    }
  )
  const offline = {
    tone: "destructive",
    confirmed: true,
    labelKey: "agent.runtime.nodeOffline",
    detailKeys: [],
    failures: [],
  }
  assert.deepEqual(
    view(getInterfaceRuntimeStatus(summary, { online: false })),
    offline
  )
  assert.deepEqual(
    view(getInterfaceRuntimeStatus(undefined, { online: false })),
    offline
  )
})
