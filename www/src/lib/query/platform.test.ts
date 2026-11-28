import assert from "node:assert/strict"
import { test } from "node:test"
import {
  environmentManager,
  focusManager,
  QueryObserver,
} from "@tanstack/react-query"
import {
  GetOverviewTrafficResponse,
  GetPlatformOverviewResponse,
} from "../pb/api_user"
import { RespCode } from "../pb/common"
import { createQueryClient } from "./client"
import { overviewSnapshotOptions, overviewTrafficOptions } from "./platform"

test("两份概览查询独立调度", async (t) => {
  // 1. 使用真实 QueryObserver、可控时钟和 protobuf 请求替身。
  const originalEnvironment = environmentManager.isServer()
  environmentManager.setIsServer(() => false)
  focusManager.setFocused(true)
  const scheduleImmediate = setImmediate
  t.mock.timers.enable()
  t.mock.timers.tick(1000)
  const client = createQueryClient()
  client.mount()
  const range = { startDay: "2026-11-18", endDay: "2026-11-24" }
  const snapshot = new QueryObserver(client, overviewSnapshotOptions(true))
  const traffic = new QueryObserver(client, overviewTrafficOptions(range, true))
  let snapshotCalls = 0
  let trafficCalls = 0
  let trafficFailed = false
  t.mock.method(
    globalThis,
    "fetch",
    async (input: string, init: RequestInit) => {
      const url = new URL(input, "http://localhost")
      assert.equal(init.method, "GET")
      assert.ok(init.signal instanceof AbortSignal)
      const status = { code: RespCode.SUCCESS }
      let bytes: Uint8Array
      if (url.pathname === "/api/v2/platform/overview/traffic") {
        trafficCalls++
        if (trafficFailed) throw new Error("traffic unavailable")
        bytes = GetOverviewTrafficResponse.toBinary(
          GetOverviewTrafficResponse.create({
            status,
            startDay: url.searchParams.get("startDay") ?? "",
            endDay: url.searchParams.get("endDay") ?? "",
          })
        )
      } else {
        assert.equal(url.pathname, "/api/v2/platform/overview")
        snapshotCalls++
        bytes = GetPlatformOverviewResponse.toBinary(
          GetPlatformOverviewResponse.create({ status, capturedAtMs: 123n })
        )
      }
      return new Response(Uint8Array.from(bytes).buffer, {
        headers: { "Content-Type": "application/x-protobuf" },
      })
    }
  )
  const stopSnapshot = snapshot.subscribe(() => {})
  const stopTraffic = traffic.subscribe(() => {})
  t.after(() => {
    stopSnapshot()
    stopTraffic()
    client.unmount()
    client.clear()
    focusManager.setFocused(undefined)
    environmentManager.setIsServer(() => originalEnvironment)
  })
  const settle = () => new Promise<void>((resolve) => scheduleImmediate(resolve))

  // 2. 检查初始请求、轮询频率及切窗只刷新流量。
  await settle()
  assert.deepEqual([snapshotCalls, trafficCalls], [1, 1])
  assert.equal(traffic.getCurrentResult().data?.startDay, range.startDay)
  assert.equal(traffic.getCurrentResult().data?.endDay, range.endDay)
  for (let i = 0; i < 10; i++) {
    t.mock.timers.tick(30_000)
    await settle()
    assert.equal(trafficCalls, i === 9 ? 2 : 1)
  }
  assert.equal(snapshotCalls, 11)
  const newRange = { ...range, startDay: "2026-10-26" }
  traffic.setOptions(overviewTrafficOptions(newRange, true))
  await settle()
  assert.deepEqual([snapshotCalls, trafficCalls], [11, 3])
  assert.equal(traffic.getCurrentResult().data?.startDay, newRange.startDay)

  // 3. 隐藏时停止轮询，返回时只补取过期数据。
  focusManager.setFocused(false)
  snapshot.setOptions(overviewSnapshotOptions(false))
  traffic.setOptions(overviewTrafficOptions(newRange, false))
  t.mock.timers.tick(60_000)
  await settle()
  assert.deepEqual([snapshotCalls, trafficCalls], [11, 3])
  focusManager.setFocused(true)
  snapshot.setOptions(overviewSnapshotOptions(true))
  traffic.setOptions(overviewTrafficOptions(newRange, true))
  await settle()
  assert.deepEqual([snapshotCalls, trafficCalls], [12, 3])

  focusManager.setFocused(false)
  snapshot.setOptions(overviewSnapshotOptions(false))
  traffic.setOptions(overviewTrafficOptions(newRange, false))
  t.mock.timers.tick(300_000)
  await settle()
  assert.deepEqual([snapshotCalls, trafficCalls], [12, 3])
  focusManager.setFocused(true)
  snapshot.setOptions(overviewSnapshotOptions(true))
  traffic.setOptions(overviewTrafficOptions(newRange, true))
  await settle()
  assert.deepEqual([snapshotCalls, trafficCalls], [13, 4])

  // 4. 流量刷新失败时保留自己的旧值，快照继续可用。
  trafficFailed = true
  await traffic.refetch()
  assert.equal(traffic.getCurrentResult().isRefetchError, true)
  assert.equal(traffic.getCurrentResult().data?.startDay, newRange.startDay)
  assert.equal(snapshot.getCurrentResult().isSuccess, true)
})
