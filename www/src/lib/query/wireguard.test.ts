import assert from "node:assert/strict"
import { test } from "node:test"
import { QueryClient } from "@tanstack/react-query"
import { $session, clearSession } from "../api/session"
import { User, RespCode } from "../pb/common"
import { Network, WireGuardConfig } from "../pb/types_wg"
import { ListWireGuardsResponse, UpdateNetworkResponse } from "../pb/api_wg"
import {
  interfaceRuntimeGate,
  networkMembersOptions,
  wireguardMutationOptions,
} from "./wireguard"

test("full member pagination rejects an empty missing page, rather than a partial graph", async () => {
  const previous = globalThis.fetch
  $session.set({ user: User.create(), token: "test-token" })
  let call = 0
  globalThis.fetch = async () => {
    const response = ListWireGuardsResponse.create({
      status: { code: RespCode.SUCCESS, message: "ok" },
      total: 2,
      wireguardConfigs:
        call++ === 0
          ? [WireGuardConfig.create({ id: 1, interfaceName: "wg0" })]
          : [],
    })
    return new Response(
      Uint8Array.from(ListWireGuardsResponse.toBinary(response)).buffer,
      { headers: { "content-type": "application/x-protobuf" } }
    )
  }
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  try {
    await assert.rejects(
      client.fetchQuery(
        networkMembersOptions("c004edac-82d7-40cf-8c7b-d5f56b75b88d")
      )
    )
  } finally {
    globalThis.fetch = previous
    client.clear()
    clearSession()
  }
})
test("cancelled pagination propagates and mutations never retry writes", async () => {
  const previous = globalThis.fetch
  $session.set({ user: User.create(), token: "test-token" })
  globalThis.fetch = async (_input, init) =>
    new Promise((_resolve, reject) => {
      init?.signal?.addEventListener(
        "abort",
        () => reject(new DOMException("Aborted", "AbortError")),
        { once: true }
      )
    })
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  try {
    const pending = client.fetchQuery(
      networkMembersOptions("c004edac-82d7-40cf-8c7b-d5f56b75b88d")
    )
    await client.cancelQueries({ queryKey: ["wireguard"] })
    await assert.rejects(pending)
    assert.equal(wireguardMutationOptions(client).retry, false)
  } finally {
    globalThis.fetch = previous
    client.clear()
    clearSession()
  }
})

test("a completed write from a previous account cannot drive the current page", async () => {
  const previous = globalThis.fetch
  const client = new QueryClient()
  const first = User.create({ userID: 1n })
  $session.set({ user: first, token: "test-token" })
  globalThis.fetch = async () => {
    $session.set({ user: User.create({ userID: 2n }), token: "other-token" })
    const response = UpdateNetworkResponse.create({
      status: { code: RespCode.SUCCESS, message: "ok" },
    })
    return new Response(
      Uint8Array.from(UpdateNetworkResponse.toBinary(response)).buffer,
      { headers: { "content-type": "application/x-protobuf" } }
    )
  }
  try {
    const options = wireguardMutationOptions(client)
    await assert.rejects(
      options.mutationFn!(
        {
          action: "updateNetwork",
          network: Network.create({
            id: 1,
            uuid: "c004edac-82d7-40cf-8c7b-d5f56b75b88d",
            name: "network",
          }),
        },
        {} as never
      ),
      { name: "AbortError" }
    )
  } finally {
    globalThis.fetch = previous
    client.clear()
    clearSession()
  }
})

test("UUID management requests preserve numeric graph identities in local drafts", async () => {
  const message = await import("../pb/api_wg")
  const { interfaceDetailOptions } = await import("./wireguard")
  const previous = globalThis.fetch
  const client = new QueryClient()
  $session.set({ user: User.create(), token: "test-token" })
  const config = WireGuardConfig.create({
    id: 12,
    uuid: "c004edac-82d7-40cf-8c7b-d5f56b75b88d",
    networkId: 3,
    networkUuid: "0c7b02c3-eac1-4c6b-9d90-e46d8cd3d504",
    advertisedEndpoints: [
      { id: 7, uuid: "55e98a36-28f2-4cd3-80c1-6d4cb1f77539", wireguardId: 12 },
    ],
  })
  const original = WireGuardConfig.clone(config)
  const status = { code: RespCode.SUCCESS, message: "ok" }
  const calls: string[] = []
  globalThis.fetch = async (input, init) => {
    const path = String(input)
    calls.push(path)
    const body = new Uint8Array(init!.body as ArrayBuffer)
    let response: Uint8Array
    if (path.endsWith("/get")) {
      const request = message.GetWireGuardRequest.fromBinary(body)
      assert.equal(request.uuid, config.uuid)
      assert.equal(request.id ?? 0, 0)
      response = message.GetWireGuardResponse.toBinary(
        message.GetWireGuardResponse.create({ status, wireguardConfig: config })
      )
    } else if (path.endsWith("/update")) {
      const request =
        message.UpdateWireGuardRequest.fromBinary(body).wireguardConfig!
      assert.equal(request.uuid, config.uuid)
      assert.equal(request.networkUuid, config.networkUuid)
      assert.equal(request.id, 0)
      assert.equal(request.networkId, 0)
      assert.equal(
        request.advertisedEndpoints[0].uuid,
        config.advertisedEndpoints[0].uuid
      )
      assert.equal(request.advertisedEndpoints[0].wireguardUuid, config.uuid)
      assert.equal(request.advertisedEndpoints[0].id, 0)
      assert.equal(request.advertisedEndpoints[0].wireguardId, 0)
      response = message.UpdateWireGuardResponse.toBinary(
        message.UpdateWireGuardResponse.create({
          status,
          wireguardConfig: config,
        })
      )
    } else {
      const request = message.DeleteWireGuardRequest.fromBinary(body)
      assert.equal(request.uuid, config.uuid)
      assert.equal(request.id ?? 0, 0)
      response = message.DeleteWireGuardResponse.toBinary(
        message.DeleteWireGuardResponse.create({ status })
      )
    }
    return new Response(Uint8Array.from(response).buffer, {
      headers: { "content-type": "application/x-protobuf" },
    })
  }
  try {
    const read = await client.fetchQuery(interfaceDetailOptions(config.uuid))
    assert.equal(read.uuid, config.uuid)
    const mutate = wireguardMutationOptions(client).mutationFn!
    await mutate({ action: "updateInterface", config }, {} as never)
    await mutate({ action: "deleteInterface", id: config.uuid }, {} as never)
    assert.ok(WireGuardConfig.equals(config, original))
    assert.deepEqual(calls, [
      "/api/v2/wg/get",
      "/api/v2/wg/update",
      "/api/v2/wg/delete",
    ])
  } finally {
    globalThis.fetch = previous
    client.clear()
    clearSession()
  }
})

test("a managed interface reads its runtime only while its node is online", () => {
  const managed = WireGuardConfig.create({ uuid: "wg", agentId: "node" })
  const external = WireGuardConfig.create({
    uuid: "wg",
    agentId: "node",
    memberKind: "external",
  })
  const online = { online: true }
  const offline = { online: false }

  assert.deepEqual(interfaceRuntimeGate(managed, online, true), {
    enabled: true,
    nodeOffline: false,
  })
  assert.deepEqual(interfaceRuntimeGate(managed, offline, true), {
    enabled: false,
    nodeOffline: true,
  })
  // 节点详情还没返回：不请求，也不算离线。
  assert.deepEqual(interfaceRuntimeGate(managed, undefined, true), {
    enabled: false,
    nodeOffline: false,
  })
  // 外部成员没有所属节点，调用方允许就请求。
  assert.deepEqual(interfaceRuntimeGate(external, undefined, true), {
    enabled: true,
    nodeOffline: false,
  })
  assert.equal(interfaceRuntimeGate(external, undefined, false).enabled, false)
  assert.equal(interfaceRuntimeGate(managed, online, false).enabled, false)
  assert.equal(interfaceRuntimeGate(undefined, online, true).enabled, false)
})
