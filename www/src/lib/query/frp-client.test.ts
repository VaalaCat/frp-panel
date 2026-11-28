import assert from "node:assert/strict"
import { test } from "node:test"
import { MutationObserver } from "@tanstack/react-query"
import { createQueryClient } from "./client"
import * as connector from "./frp-client"
import {
  UpdateFRPClientCommonConfigRequest,
  UpdateFRPClientCommonConfigResponse,
  ListFRPClientsRequest,
  ListFRPClientsResponse,
  ListFRPClientVisitorsRequest,
  ListFRPClientVisitorsResponse,
} from "../pb/api_frp"
import { FRPClientInfo, FRPConfigMode } from "../pb/types_frp"
import { encodeConfigJson } from "../api/frp/config"
import { RespCode } from "../pb/common"

test("connector common config saves use the baseline version and refresh services and node counts", async () => {
  assert.equal(typeof connector.frpClientMutationOptions, "function")
  const client = createQueryClient()
  const original = globalThis.fetch
  const commonConfigJson = encodeConfigJson({
    serverAddr: "frps.example.com",
    serverPort: 7000,
  })
  const version = 9007199254740993n
  for (const key of ["frp", "services", "agents", "frpServers", "platform"])
    client.setQueryData([key, "saved"], { count: 1 })
  globalThis.fetch = async (url, init) => {
    assert.match(String(url), /client\/common_config\/update$/)
    const request = UpdateFRPClientCommonConfigRequest.fromBinary(
      new Uint8Array(init!.body as ArrayBuffer)
    )
    assert.equal(request.expectedVersion, version)
    assert.deepEqual(request.commonConfigJson, commonConfigJson)
    return new Response(
      Uint8Array.from(
        UpdateFRPClientCommonConfigResponse.toBinary(
          UpdateFRPClientCommonConfigResponse.create({
            status: { code: RespCode.SUCCESS },
            version: version + 1n,
          })
        )
      ).buffer,
      { headers: { "Content-Type": "application/x-protobuf" } }
    )
  }
  try {
    const mutation = new MutationObserver(
      client,
      connector.frpClientMutationOptions(client, "connector1")
    )
    const response = await mutation.mutate({
      action: "common",
      request: UpdateFRPClientCommonConfigRequest.create({
        frpClientId: "connector1",
        expectedVersion: version,
        commonConfigJson,
      }),
    })
    assert.equal(
      "version" in response ? response.version : undefined,
      version + 1n
    )
    for (const key of ["frp", "services", "agents", "frpServers", "platform"])
      assert.equal(client.getQueryState([key, "saved"])?.isInvalidated, true)
  } finally {
    client.clear()
    globalThis.fetch = original
  }
})

test("node visitors include the last connector page and exclude raw configuration children", async () => {
  const client = createQueryClient()
  const original = globalThis.fetch
  const connectors = Array.from({ length: 101 }, (_, index) =>
    FRPClientInfo.create({
      frpClientId: `node-connector-${index}`,
      agentId: "node-a",
      configMode:
        index === 0
          ? FRPConfigMode.FRP_CONFIG_MODE_RAW
          : FRPConfigMode.FRP_CONFIG_MODE_STRUCTURED,
    })
  )
  const pages: number[] = []
  const visitorOwners: string[] = []
  globalThis.fetch = async (url, init) => {
    const body = new Uint8Array(init!.body as ArrayBuffer)
    let bytes: Uint8Array
    if (String(url).endsWith("/client/list")) {
      const request = ListFRPClientsRequest.fromBinary(body)
      assert.deepEqual(request.agentIds, ["node-a"])
      assert.equal(request.pageSize, 100)
      pages.push(request.page)
      bytes = ListFRPClientsResponse.toBinary(
        ListFRPClientsResponse.create({
          status: { code: RespCode.SUCCESS },
          total: 101n,
          clients: connectors.slice(
            (request.page - 1) * 100,
            request.page * 100
          ),
        })
      )
    } else {
      assert.match(String(url), /client\/visitor\/list$/)
      const request = ListFRPClientVisitorsRequest.fromBinary(body)
      visitorOwners.push(request.frpClientId)
      bytes = ListFRPClientVisitorsResponse.toBinary(
        ListFRPClientVisitorsResponse.create({
          status: { code: RespCode.SUCCESS },
          visitors:
            request.frpClientId === "node-connector-100"
              ? [
                  {
                    frpClientVisitorId: "last-page-visitor",
                    frpClientId: request.frpClientId,
                    name: "Private database access",
                    visitorType: "stcp",
                  },
                ]
              : [],
        })
      )
    }
    assert.ok(init!.signal)
    return new Response(Uint8Array.from(bytes).buffer, {
      headers: { "Content-Type": "application/x-protobuf" },
    })
  }
  try {
    const response = await client.fetchQuery(
      connector.frpClientNodeVisitorsOptions("node-a")
    )
    assert.deepEqual(pages, [1, 2])
    assert.equal(response.clients.length, 101)
    assert.equal(visitorOwners.length, 100)
    assert.equal(visitorOwners.includes("node-connector-0"), false)
    assert.deepEqual(
      response.visitors.map(({ client, visitor }) => [
        client.agentId,
        visitor.frpClientVisitorId,
      ]),
      [["node-a", "last-page-visitor"]]
    )
  } finally {
    client.clear()
    globalThis.fetch = original
  }
})

test("full connector traversal can query all owned connectors without a node filter", async () => {
  const client = createQueryClient()
  const original = globalThis.fetch
  globalThis.fetch = async (url, init) => {
    assert.match(String(url), /client\/list$/)
    const request = ListFRPClientsRequest.fromBinary(
      new Uint8Array(init!.body as ArrayBuffer)
    )
    assert.deepEqual(request.agentIds, [])
    return new Response(
      Uint8Array.from(
        ListFRPClientsResponse.toBinary(
          ListFRPClientsResponse.create({
            status: { code: RespCode.SUCCESS },
            total: 1n,
            clients: [{ frpClientId: "external-connector" }],
          })
        )
      ).buffer,
      { headers: { "Content-Type": "application/x-protobuf" } }
    )
  }
  try {
    const response = await client.fetchQuery(connector.frpClientAllOptions())
    assert.deepEqual(
      response.clients.map((client) => client.frpClientId),
      ["external-connector"]
    )
    assert.equal(response.total, 1n)
  } finally {
    client.clear()
    globalThis.fetch = original
  }
})

test("cancelling node visitor loading aborts connector pagination before any visitor requests", async () => {
  const client = createQueryClient()
  const original = globalThis.fetch
  const pages: number[] = []
  let pageSignal: AbortSignal | null | undefined
  let secondPageStarted: () => void = () => undefined
  const secondPage = new Promise<void>((resolve) => {
    secondPageStarted = resolve
  })
  globalThis.fetch = async (url, init) => {
    assert.match(String(url), /client\/list$/)
    const request = ListFRPClientsRequest.fromBinary(
      new Uint8Array(init!.body as ArrayBuffer)
    )
    pages.push(request.page)
    if (request.page === 2) {
      pageSignal = init!.signal
      secondPageStarted()
      return new Promise<Response>((_resolve, reject) => {
        init!.signal!.addEventListener(
          "abort",
          () => reject(new DOMException("Cancelled", "AbortError")),
          { once: true }
        )
      })
    }
    return new Response(
      Uint8Array.from(
        ListFRPClientsResponse.toBinary(
          ListFRPClientsResponse.create({
            status: { code: RespCode.SUCCESS },
            total: 101n,
            clients: Array.from({ length: 100 }, (_, index) => ({
              frpClientId: `node-connector-${index}`,
              agentId: "node-a",
            })),
          })
        )
      ).buffer,
      { headers: { "Content-Type": "application/x-protobuf" } }
    )
  }
  try {
    const options = connector.frpClientNodeVisitorsOptions("node-a")
    const loading = client.fetchQuery(options)
    const cancelled = assert.rejects(loading)
    await secondPage
    await client.cancelQueries({ queryKey: options.queryKey })
    await cancelled
    assert.equal(pageSignal?.aborted, true)
    assert.deepEqual(pages, [1, 2])
  } finally {
    client.clear()
    globalThis.fetch = original
  }
})
