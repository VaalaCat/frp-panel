import assert from "node:assert/strict"
import { test } from "node:test"
import {
  environmentManager,
  focusManager,
  MutationObserver,
  onlineManager,
  QueryObserver,
} from "@tanstack/react-query"
import {
  createQueryClient,
  bindQuerySession,
  detailRefetchInterval,
} from "./client"
import {
  agentListOptions,
  agentDetailOptions,
  agentMetricsOptions,
  agentMutationOptions,
} from "./agent"
import {
  GetAgentMetricsResponse,
  GetAgentRequest,
  GetAgentResponse,
  ListAgentsRequest,
  ListAgentsResponse,
  StopAgentRequest,
  StopAgentResponse,
} from "../pb/api_agent"
import { AgentDesiredState } from "../pb/types_agent"
import { RespCode } from "../pb/common"
import { clearSession, setSessionToken, setSessionUser } from "../api/session"
import { ApiError } from "../api/request"

test("service URLs use native raw ingress projection without changing its source or mode", async () => {
  const { serviceIngressOptions } = await import("./service")
  const { readServiceURLs } = await import("../service-url")
  const { GetFRPServerResponse, PreviewFRPServerConfigConversionResponse } =
    await import("../pb/api_frp")
  const { encodeConfigJson } = await import("../api/frp/config")
  const client = createQueryClient()
  const original = globalThis.fetch
  const raw = new TextEncoder().encode("vhostHTTPPort = 8080")
  globalThis.fetch = async (url) => {
    const codec = String(url).endsWith("/get")
      ? GetFRPServerResponse
      : PreviewFRPServerConfigConversionResponse
    const response =
      codec === GetFRPServerResponse
        ? GetFRPServerResponse.toBinary(
            GetFRPServerResponse.create({
              status: { code: RespCode.SUCCESS },
              server: {
                frpServerId: "entry",
                version: 1n,
                configMode: 1,
                rawConfig: raw,
              },
            })
          )
        : PreviewFRPServerConfigConversionResponse.toBinary(
            PreviewFRPServerConfigConversionResponse.create({
              status: { code: RespCode.SUCCESS },
              serverConfigJson: encodeConfigJson({ vhostHTTPPort: 8080 }),
            })
          )
    return new Response(Uint8Array.from(response).buffer, {
      headers: { "Content-Type": "application/x-protobuf" },
    })
  }
  try {
    const response = await client.fetchQuery(serviceIngressOptions("entry"))
    assert.equal(
      readServiceURLs(
        { type: "http", customDomains: ["app.example"] },
        response.server
      ).publicURL,
      "http://app.example:8080"
    )
    assert.deepEqual(response.server!.rawConfig, raw)
    assert.equal(response.server!.configMode, 1)
  } finally {
    client.clear()
    globalThis.fetch = original
  }
})

test("node queries preserve bigint versions and isolate pagination through the real API", async () => {
  const client = createQueryClient()
  const original = globalThis.fetch
  const pages: number[] = []
  globalThis.fetch = async (_url, init) => {
    const request = ListAgentsRequest.fromBinary(
      new Uint8Array(init!.body as ArrayBuffer)
    )
    pages.push(request.page)
    return new Response(
      Uint8Array.from(
        ListAgentsResponse.toBinary(
          ListAgentsResponse.create({
            status: { code: RespCode.SUCCESS, message: "" },
            agents: [
              { agentId: "node-" + request.page, version: 9007199254740993n },
            ],
            total: 9007199254740995n,
          })
        )
      ).buffer,
      { headers: { "Content-Type": "application/x-protobuf" } }
    )
  }
  try {
    const first = await client.fetchQuery(
      agentListOptions({ page: 1, pageSize: 20, keyword: "edge" })
    )
    const second = await client.fetchQuery(
      agentListOptions({ page: 2, pageSize: 20, keyword: "edge" })
    )
    assert.equal(first.agents[0].version, 9007199254740993n)
    assert.equal(first.total, 9007199254740995n)
    assert.equal(second.agents[0].agentId, "node-2")
    assert.deepEqual(pages, [1, 2])
  } finally {
    client.clear()
    globalThis.fetch = original
  }
})

test("node writes send the read version and invalidate related reads even after a conflict", async () => {
  const client = createQueryClient()
  const original = globalThis.fetch
  const detail = agentDetailOptions("edge-node")
  client.setQueryData(
    detail.queryKey,
    GetAgentResponse.create({
      agent: { agentId: "edge-node", version: 9007199254740993n },
    })
  )
  client.setQueryData(["platform"], { totalAgentCount: 1n })
  client.setQueryData(["frp", "edge-node", "client", "list"], { total: 1n })
  let expectedVersion: bigint | undefined
  globalThis.fetch = async (_url, init) => {
    expectedVersion = StopAgentRequest.fromBinary(
      new Uint8Array(init!.body as ArrayBuffer)
    ).expectedVersion
    return new Response(
      Uint8Array.from(
        StopAgentResponse.toBinary(
          StopAgentResponse.create({
            status: { code: RespCode.INVALID, message: "version conflict" },
          })
        )
      ).buffer,
      { headers: { "Content-Type": "application/x-protobuf" } }
    )
  }
  try {
    const observer = new MutationObserver(
      client,
      agentMutationOptions(client, "edge-node")
    )
    await assert.rejects(
      observer.mutate({ action: "stop", expectedVersion: 9007199254740993n }),
      /version conflict/
    )
    assert.equal(expectedVersion, 9007199254740993n)
    assert.equal(client.getQueryState(detail.queryKey)?.isInvalidated, true)
    assert.equal(client.getQueryState(["platform"])?.isInvalidated, true)
    assert.equal(
      client.getQueryState(["frp", "edge-node", "client", "list"])
        ?.isInvalidated,
      true
    )
    assert.equal(
      client.getQueryData<GetAgentResponse>(detail.queryKey)?.agent
        ?.desiredState,
      AgentDesiredState.UNSPECIFIED
    )
  } finally {
    client.clear()
    globalThis.fetch = original
  }
})

test("offline writes fail immediately instead of waiting to replay on reconnection", async () => {
  const client = createQueryClient()
  const original = globalThis.fetch
  let attempts = 0
  globalThis.fetch = async () => {
    attempts++
    throw new Error("offline")
  }
  onlineManager.setOnline(false)
  try {
    const mutation = new MutationObserver(
      client,
      agentMutationOptions(client, "edge-node")
    )
    const writing = mutation.mutate({ action: "stop", expectedVersion: 1n })
    const failure = await Promise.race([
      writing.then(
        () => "succeeded",
        () => "failed"
      ),
      new Promise<string>((resolve) =>
        setTimeout(() => resolve("queued"), 100)
      ),
    ])
    assert.equal(failure, "failed")
    assert.equal(attempts, 1)
  } finally {
    onlineManager.setOnline(true)
    client.clear()
    globalThis.fetch = original
  }
})

test("token renewal preserves private queries while logout removes them synchronously", () => {
  clearSession()
  setSessionUser({ userID: 1n, tenantID: 1n, userName: "alice" })
  const client = createQueryClient()
  const unbind = bindQuerySession(client)
  try {
    const detail = agentDetailOptions("alice-node")
    client.setQueryData(
      detail.queryKey,
      GetAgentResponse.create({ secret: "alice-secret" })
    )
    client.setQueryData(["session", "restore"], { signedIn: true })
    setSessionToken("renewed-token")
    assert.equal(
      client.getQueryData<GetAgentResponse>(detail.queryKey)?.secret,
      "alice-secret"
    )
    clearSession()
    assert.equal(client.getQueryData(detail.queryKey), undefined)
    assert.deepEqual(client.getQueryData(["session", "restore"]), {
      signedIn: true,
    })
  } finally {
    unbind()
    client.clear()
    clearSession()
  }
})

test("identity changes remove secrets and cancel late reads before another user can see them", async () => {
  clearSession()
  setSessionUser({ userID: 1n, tenantID: 1n, userName: "alice" })
  const client = createQueryClient()
  const unbind = bindQuerySession(client)
  const original = globalThis.fetch
  let finish!: (response: Response) => void
  let signal: AbortSignal | undefined
  globalThis.fetch = async (_url, init) => {
    signal = init?.signal as AbortSignal
    return new Promise<Response>((resolve) => {
      finish = resolve
    })
  }
  try {
    client.setQueryData(
      agentDetailOptions("alice-node").queryKey,
      GetAgentResponse.create({ secret: "alice-secret" })
    )
    const late = client
      .fetchQuery(agentDetailOptions("late-alice-node"))
      .catch(() => undefined)
    clearSession()
    setSessionUser({ userID: 2n, tenantID: 1n, userName: "bob" })
    assert.equal(signal?.aborted, true)
    finish(
      new Response(
        Uint8Array.from(
          GetAgentResponse.toBinary(
            GetAgentResponse.create({
              status: { code: RespCode.SUCCESS, message: "" },
              agent: { agentId: "late-alice-node" },
              secret: "late-secret",
            })
          )
        ).buffer,
        { headers: { "Content-Type": "application/x-protobuf" } }
      )
    )
    await late
    assert.equal(
      client.getQueryData(agentDetailOptions("alice-node").queryKey),
      undefined
    )
    assert.equal(
      client.getQueryData(agentDetailOptions("late-alice-node").queryKey),
      undefined
    )
  } finally {
    unbind()
    client.clear()
    globalThis.fetch = original
    clearSession()
  }
})

test("public ingress queries isolate node filters and preserve bigint totals", async () => {
  const { frpServerListOptions } = await import("./frp-server")
  const { ListFRPServersRequest, ListFRPServersResponse } =
    await import("../pb/api_frp")
  const client = createQueryClient()
  const original = globalThis.fetch
  const filters: string[][] = []
  globalThis.fetch = async (_url, init) => {
    const request = ListFRPServersRequest.fromBinary(
      new Uint8Array(init!.body as ArrayBuffer)
    )
    filters.push(request.agentIds)
    return new Response(
      Uint8Array.from(
        ListFRPServersResponse.toBinary(
          ListFRPServersResponse.create({
            status: { code: RespCode.SUCCESS },
            total: 9007199254740995n,
            servers: [{ frpServerId: "edge", version: 9007199254740993n }],
          })
        )
      ).buffer,
      { headers: { "Content-Type": "application/x-protobuf" } }
    )
  }
  const unbind = bindQuerySession(client)
  try {
    const query = { page: 2, pageSize: 20 as const, keyword: "edge" }
    assert.equal(
      (await client.fetchQuery(frpServerListOptions(query))).total,
      9007199254740995n
    )
    assert.equal(
      (await client.fetchQuery(frpServerListOptions(query, ["node-a"])))
        .servers[0].version,
      9007199254740993n
    )
    assert.deepEqual(filters, [[], ["node-a"]])
    setSessionUser({ userID: 987n, tenantID: 1n, userName: "next" })
    assert.equal(
      client.getQueryData(frpServerListOptions(query).queryKey),
      undefined
    )
    let signal: AbortSignal | undefined
    globalThis.fetch = async (_url, init) => {
      signal = init?.signal as AbortSignal
      return new Promise((_resolve, reject) =>
        signal?.addEventListener("abort", () => reject(new Error("aborted")))
      )
    }
    const pending = client
      .fetchQuery(frpServerListOptions(query))
      .catch(() => undefined)
    clearSession()
    assert.equal(signal?.aborted, true)
    await pending
  } finally {
    unbind()
    client.clear()
    clearSession()
    globalThis.fetch = original
  }
})

test("public ingress update sends one original-version write and invalidates node lists after a conflict", async () => {
  const { frpServerMutationOptions, frpServerListOptions } =
    await import("./frp-server")
  const { UpdateFRPServerRequest, UpdateFRPServerResponse } =
    await import("../pb/api_frp")
  const client = createQueryClient()
  const original = globalThis.fetch
  const query = { page: 1, pageSize: 20 as const, keyword: "" }
  const keys = [
    frpServerListOptions(query).queryKey,
    frpServerListOptions(query, ["node-a"]).queryKey,
    frpServerListOptions(query, ["node-b"]).queryKey,
    ["agents", "node-a", "detail"],
  ]
  for (const key of keys) client.setQueryData(key, {})
  let calls = 0
  globalThis.fetch = async (_url, init) => {
    calls++
    const request = UpdateFRPServerRequest.fromBinary(
      new Uint8Array(init!.body as ArrayBuffer)
    )
    assert.equal(request.expectedVersion, 9007199254740993n)
    return new Response(
      Uint8Array.from(
        UpdateFRPServerResponse.toBinary(
          UpdateFRPServerResponse.create({
            status: { code: RespCode.INVALID, message: "version conflict" },
          })
        )
      ).buffer,
      { headers: { "Content-Type": "application/x-protobuf" } }
    )
  }
  try {
    const mutation = new MutationObserver(
      client,
      frpServerMutationOptions(client, "edge")
    )
    await assert.rejects(
      mutation.mutate({
        action: "update",
        request: UpdateFRPServerRequest.create({
          frpServerId: "edge",
          expectedVersion: 9007199254740993n,
          agentId: "node-b",
        }),
      }),
      /version conflict/
    )
    assert.equal(calls, 1)
    for (const key of keys)
      assert.equal(client.getQueryState(key)?.isInvalidated, true)
  } finally {
    client.clear()
    globalThis.fetch = original
  }
})

test("raw diagnostics permit advanced configuration while definitive blockers stop submission", async () => {
  const { frpServerValidationOptions, frpServerMutationOptions } =
    await import("./frp-server")
  const {
    ValidateFRPServerRawConfigRequest,
    ValidateFRPServerRawConfigResponse,
    UpdateFRPServerRequest,
    UpdateFRPServerResponse,
  } = await import("../pb/api_frp")
  const client = createQueryClient()
  const original = globalThis.fetch
  const writes: Uint8Array[] = []
  globalThis.fetch = async (url, init) => {
    const body = new Uint8Array(init!.body as ArrayBuffer)
    if (String(url).endsWith("validate_raw_config")) {
      const raw = new TextDecoder().decode(
        ValidateFRPServerRawConfigRequest.fromBinary(body).rawConfig
      )
      return new Response(
        Uint8Array.from(
          ValidateFRPServerRawConfigResponse.toBinary(
            ValidateFRPServerRawConfigResponse.create({
              status: { code: RespCode.SUCCESS },
              result: {
                valid: false,
                errors: ["unknown advanced option"],
                blockingErrors: raw.includes("70000") ? ["invalid port"] : [],
              },
            })
          )
        ).buffer,
        { headers: { "Content-Type": "application/x-protobuf" } }
      )
    }
    writes.push(UpdateFRPServerRequest.fromBinary(body).rawConfig!)
    return new Response(
      Uint8Array.from(
        UpdateFRPServerResponse.toBinary(
          UpdateFRPServerResponse.create({ status: { code: RespCode.SUCCESS } })
        )
      ).buffer,
      { headers: { "Content-Type": "application/x-protobuf" } }
    )
  }
  try {
    const check = new MutationObserver(client, frpServerValidationOptions)
    const mutation = new MutationObserver(
      client,
      frpServerMutationOptions(client, "edge")
    )
    for (const raw of [
      "bindPort = 7000\nfutureOption = true\n",
      "bindPort = 70000\n",
    ]) {
      const rawConfig = new TextEncoder().encode(raw)
      const checked = await check.mutate(
        ValidateFRPServerRawConfigRequest.create({ rawConfig })
      )
      assert.equal(checked.result?.valid, false)
      if (!checked.result?.blockingErrors.length)
        await mutation.mutate({
          action: "update",
          request: UpdateFRPServerRequest.create({
            frpServerId: "edge",
            expectedVersion: 2n,
            rawConfig,
          }),
        })
    }
    assert.equal(writes.length, 1)
    assert.equal(
      new TextDecoder().decode(writes[0]),
      "bindPort = 7000\nfutureOption = true\n"
    )
  } finally {
    client.clear()
    globalThis.fetch = original
  }
})

test("ingress lifecycle and conversion use explicit targets and the original bigint version", async () => {
  const { frpServerMutationOptions } = await import("./frp-server")
  const {
    UpdateFRPServerRequest,
    UpdateFRPServerResponse,
    DeleteFRPServerRequest,
    DeleteFRPServerResponse,
    ConvertFRPServerConfigModeRequest,
    ConvertFRPServerConfigModeResponse,
  } = await import("../pb/api_frp")
  const { FRPDesiredState, FRPConfigMode } = await import("../pb/types_frp")
  const client = createQueryClient()
  const original = globalThis.fetch
  const observed: string[] = []
  globalThis.fetch = async (url, init) => {
    const body = new Uint8Array(init!.body as ArrayBuffer)
    let response: Uint8Array
    if (String(url).endsWith("/update")) {
      const request = UpdateFRPServerRequest.fromBinary(body)
      assert.equal(request.expectedVersion, 9007199254740993n)
      observed.push(request.agentId ?? String(request.desiredState))
      response = UpdateFRPServerResponse.toBinary(
        UpdateFRPServerResponse.create({ status: { code: RespCode.SUCCESS } })
      )
    } else if (String(url).endsWith("/delete")) {
      assert.equal(
        DeleteFRPServerRequest.fromBinary(body).expectedVersion,
        9007199254740993n
      )
      observed.push("delete")
      response = DeleteFRPServerResponse.toBinary(
        DeleteFRPServerResponse.create({
          status: { code: RespCode.INVALID, message: "referenced" },
        })
      )
    } else {
      assert.equal(
        ConvertFRPServerConfigModeRequest.fromBinary(body).expectedVersion,
        9007199254740993n
      )
      observed.push("convert")
      response = ConvertFRPServerConfigModeResponse.toBinary(
        ConvertFRPServerConfigModeResponse.create({
          status: { code: RespCode.SUCCESS },
          version: 9007199254740994n,
        })
      )
    }
    return new Response(Uint8Array.from(response).buffer, {
      headers: { "Content-Type": "application/x-protobuf" },
    })
  }
  try {
    const mutation = new MutationObserver(
      client,
      frpServerMutationOptions(client, "edge")
    )
    const request = { frpServerId: "edge", expectedVersion: 9007199254740993n }
    for (const desiredState of [
      FRPDesiredState.FRP_DESIRED_STATE_STOPPED,
      FRPDesiredState.FRP_DESIRED_STATE_RUNNING,
    ])
      await mutation.mutate({
        action: "update",
        request: UpdateFRPServerRequest.create({ ...request, desiredState }),
      })
    await mutation.mutate({
      action: "update",
      request: UpdateFRPServerRequest.create({
        ...request,
        agentId: "new-node",
      }),
    })
    await assert.rejects(
      mutation.mutate({
        action: "delete",
        request: DeleteFRPServerRequest.create(request),
      }),
      /referenced/
    )
    await mutation.mutate({
      action: "convert",
      request: ConvertFRPServerConfigModeRequest.create({
        ...request,
        targetMode: FRPConfigMode.FRP_CONFIG_MODE_RAW,
      }),
    })
    assert.deepEqual(observed, ["2", "1", "new-node", "delete", "convert"])
  } finally {
    client.clear()
    globalThis.fetch = original
  }
})

test("service requests create once, use stable identity, and invalidate all placements", async () => {
  const { serviceCreateOptions, serviceMutationOptions, serviceDetailOptions } =
    await import("./service")
  const { frpClientReportOptions } = await import("./frp")
  const {
    CreateFRPClientProxyRequest,
    CreateFRPClientProxyResponse,
    UpdateFRPClientProxyRequest,
    GetFRPClientProxyRequest,
    GetFRPClientProxyResponse,
  } = await import("../pb/api_frp")
  const client = createQueryClient()
  const original = globalThis.fetch
  let writes = 0
  for (const key of [
    ["frp", "client", "old", "detail"],
    ["frp", "client", "new", "detail"],
    ["frpServers", "entry", "serviceAddress"],
  ])
    client.setQueryData(key, {})
  for (const prefix of ["services", "frp", "agents", "frpServers", "platform"])
    client.setQueryData([prefix, "existing"], {})
  globalThis.fetch = async (url, init) => {
    const body = new Uint8Array(init!.body as ArrayBuffer)
    let bytes: Uint8Array
    if (String(url).endsWith("/create")) {
      writes++
      const request = CreateFRPClientProxyRequest.fromBinary(body)
      assert.equal(request.agentId, "node")
      assert.equal(request.frpClientId, "")
      assert.equal(request.serverConnectUrl, "tcp://private.test:7001")
      bytes = CreateFRPClientProxyResponse.toBinary(
        CreateFRPClientProxyResponse.create({
          status: { code: RespCode.SUCCESS },
          proxy: { frpClientProxyId: "service", frpClientId: "parent" },
        })
      )
    } else if (String(url).endsWith("/update")) {
      writes++
      assert.equal(
        UpdateFRPClientProxyRequest.fromBinary(body).expectedVersion,
        9007199254740993n
      )
      return new Response("failed", { status: 503 })
    } else {
      assert.equal(GetFRPClientProxyRequest.fromBinary(body).frpClientId, "")
      bytes = GetFRPClientProxyResponse.toBinary(
        GetFRPClientProxyResponse.create({
          status: { code: RespCode.SUCCESS },
          proxy: { frpClientProxyId: "service" },
          client: { frpClientId: "parent" },
        })
      )
    }
    return new Response(Uint8Array.from(bytes).buffer, {
      headers: { "Content-Type": "application/x-protobuf" },
    })
  }
  try {
    await new MutationObserver(client, serviceCreateOptions(client)).mutate(
      CreateFRPClientProxyRequest.create({
        agentId: "node",
        frpServerId: "entry",
        serverConnectUrl: "tcp://private.test:7001",
      })
    )
    assert.equal(writes, 1)
    for (const key of [
      ["frp", "client", "old", "detail"],
      ["frp", "client", "new", "detail"],
      ["frpServers", "entry", "serviceAddress"],
    ])
      assert.equal(client.getQueryState(key)?.isInvalidated, true)
    for (const prefix of [
      "services",
      "frp",
      "agents",
      "frpServers",
      "platform",
    ])
      assert.equal(
        client.getQueryState([prefix, "existing"])?.isInvalidated,
        true
      )
    await client.fetchQuery(serviceDetailOptions("service"))
    await assert.rejects(
      new MutationObserver(
        client,
        serviceMutationOptions(client, "service")
      ).mutate({
        action: "update",
        request: UpdateFRPClientProxyRequest.create({
          frpClientId: "parent",
          frpClientProxyId: "service",
          expectedVersion: 9007199254740993n,
        }),
      })
    )
    assert.equal(writes, 2, "mutations never replay")
    // 服务报告和连接器运行查询是同一个 key。
    const online = {
      data: { agent: { connection: { sessionId: "session" } } },
      isPending: false,
    }
    const report = frpClientReportOptions("node", "parent", online, true)
    assert.deepEqual(report.queryKey, [
      "frp",
      "node",
      "client",
      "runtime",
      "parent",
      "session",
    ])
    assert.equal(report.enabled, true)
    // 节点离线时 key 里的 sessionId 为空；节点详情未返回前不发查询。
    assert.equal(
      frpClientReportOptions("node", "parent", { isPending: false }, true)
        .queryKey[5],
      ""
    )
    for (const [agentId, agentDetail, enabled] of [
      ["node", { isPending: true }, true],
      ["node", undefined, true],
      ["", online, true],
      ["node", online, false],
    ] as const)
      assert.equal(
        frpClientReportOptions(agentId, "parent", agentDetail, enabled).enabled,
        false
      )
  } finally {
    globalThis.fetch = original
    client.clear()
  }
})

test("列表请求透传客户端、运行方式和服务数量，名称缓存不含Secret", async () => {
  const { serviceListOptions } = await import("./service")
  const { frpServerListOptions } = await import("./frp-server")
  const { frpClientListOptions } = await import("./frp-client")
  const { agentNameOptions } = await import("./agent")
  const pb = await import("../pb/api_frp")
  const original = globalThis.fetch,
    client = createQueryClient()
  const externalValues: (boolean | undefined)[] = []
  const connectorRequests: import("../pb/api_frp").ListFRPClientsRequest[] = []
  globalThis.fetch = async (path, init) => {
    assert.ok(init?.signal)
    let bytes: Uint8Array
    if (String(path).includes("proxy/list")) {
      const req = pb.ListFRPClientProxiesRequest.fromBinary(
        new Uint8Array(init!.body as ArrayBuffer)
      )
      assert.equal(req.frpClientId, "client-a")
      assert.equal(req.proxyType, "https")
      assert.equal(req.serviceOnly, true)
      bytes = pb.ListFRPClientProxiesResponse.toBinary(
        pb.ListFRPClientProxiesResponse.create({
          status: { code: RespCode.SUCCESS },
          total: 1n,
        })
      )
    } else if (String(path).includes("server/list")) {
      externalValues.push(
        pb.ListFRPServersRequest.fromBinary(
          new Uint8Array(init!.body as ArrayBuffer)
        ).external
      )
      bytes = pb.ListFRPServersResponse.toBinary(
        pb.ListFRPServersResponse.create({
          status: { code: RespCode.SUCCESS },
          serviceCounts: { entry: 3n },
        })
      )
    } else if (String(path).includes("client/list")) {
      connectorRequests.push(
        pb.ListFRPClientsRequest.fromBinary(
          new Uint8Array(init!.body as ArrayBuffer)
        )
      )
      bytes = pb.ListFRPClientsResponse.toBinary(
        pb.ListFRPClientsResponse.create({
          status: { code: RespCode.SUCCESS },
          serviceCounts: { "client-a": 2n },
        })
      )
    } else {
      bytes = GetAgentResponse.toBinary(
        GetAgentResponse.create({
          status: { code: RespCode.SUCCESS },
          agent: { agentId: "node", name: "Home" },
          secret: "do-not-cache",
        })
      )
    }
    return new Response(
      bytes.buffer.slice(
        bytes.byteOffset,
        bytes.byteOffset + bytes.byteLength
      ) as ArrayBuffer,
      { headers: { "Content-Type": "application/x-protobuf" } }
    )
  }
  try {
    await client.fetchQuery(
      serviceListOptions(
        pb.ListFRPClientProxiesRequest.create({
          frpClientId: "client-a",
          proxyType: "https",
        })
      )
    )
    for (const mode of [undefined, false, true])
      await client.fetchQuery(
        frpServerListOptions({ page: 1, pageSize: 20, keyword: "" }, [], mode)
      )
    assert.deepEqual(externalValues, [undefined, false, true])
    await client.fetchQuery(
      frpClientListOptions({ page: 1, pageSize: 20, keyword: "" })
    )
    const rows = await client.fetchQuery(
      frpClientListOptions({ page: 2, pageSize: 10, keyword: "香港网关" }, [
        "shanghai",
        "beijing",
      ])
    )
    await client.fetchQuery(
      frpClientListOptions({ page: 1, pageSize: 10, keyword: "" }, [], ["gw-a"])
    )
    assert.deepEqual(
      connectorRequests.map(
        ({ page, pageSize, keyword, agentIds, frpServerIds }) => ({
          page,
          pageSize,
          keyword,
          agentIds,
          frpServerIds,
        })
      ),
      [
        { page: 1, pageSize: 20, keyword: "", agentIds: [], frpServerIds: [] },
        {
          page: 2,
          pageSize: 10,
          keyword: "香港网关",
          agentIds: ["shanghai", "beijing"],
          frpServerIds: [],
        },
        {
          page: 1,
          pageSize: 10,
          keyword: "",
          agentIds: [],
          frpServerIds: ["gw-a"],
        },
      ]
    )
    assert.equal(rows.serviceCounts["client-a"], 2n)
    const name = await client.fetchQuery(agentNameOptions("node"))
    assert.deepEqual(name, { agentId: "node", name: "Home" })
    assert.equal(
      JSON.stringify(client.getQueryData(["agents", "node", "name"])).includes(
        "do-not-cache"
      ),
      false
    )
  } finally {
    globalThis.fetch = original
    client.clear()
  }
})

test("连接器详情保留配置版本，配置随版本重读并保留原文", async () => {
  const { frpClientDetailOptions, frpClientConfigOptions } =
    await import("./frp-client")
  const pb = await import("../pb/api_frp")
  const original = globalThis.fetch,
    client = createQueryClient()
  const raw = new TextEncoder().encode(
    '# 原文连接器\r\nserverAddr = "hk.example.com"\r\n'
  )
  const paths: string[] = []
  let builds = 0
  globalThis.fetch = async (url, init) => {
    paths.push(String(url))
    assert.ok(init?.signal)
    let bytes: Uint8Array
    if (String(url).endsWith("/get")) {
      assert.equal(
        pb.GetFRPClientRequest.fromBinary(
          new Uint8Array(init!.body as ArrayBuffer)
        ).frpClientId,
        "connector"
      )
      bytes = pb.GetFRPClientResponse.toBinary(
        pb.GetFRPClientResponse.create({
          status: { code: RespCode.SUCCESS },
          client: {
            frpClientId: "connector",
            name: "自定义连接器",
            configMode: 1,
            configFormat: 2,
            version: 9007199254740993n,
            rawConfig: raw,
          },
        })
      )
    } else {
      assert.ok(String(url).endsWith("/build_config"))
      assert.equal(
        pb.BuildFRPClientConfigRequest.fromBinary(
          new Uint8Array(init!.body as ArrayBuffer)
        ).frpClientId,
        "connector"
      )
      builds++
      bytes = pb.BuildFRPClientConfigResponse.toBinary(
        pb.BuildFRPClientConfigResponse.create({
          status: { code: RespCode.SUCCESS },
          config: raw,
          configFormat: 2,
        })
      )
    }
    return new Response(Uint8Array.from(bytes).buffer, {
      headers: { "Content-Type": "application/x-protobuf" },
    })
  }
  try {
    const detail = await client.fetchQuery(frpClientDetailOptions("connector"))
    assert.equal(detail.client!.version, 9007199254740993n)
    const first = await client.fetchQuery(
      frpClientConfigOptions("connector", detail.client!.version)
    )
    assert.deepEqual(first.config, raw)
    await client.fetchQuery(
      frpClientConfigOptions("connector", detail.client!.version + 1n)
    )
    assert.equal(builds, 2)
    assert.equal(first.configFormat, 2)
    assert.ok(
      paths.every(
        (path) => path.endsWith("/get") || path.endsWith("/build_config")
      )
    )
  } finally {
    globalThis.fetch = original
    client.clear()
  }
})

test("detail polling stops once the resource is missing", () => {
  const polling = (error: unknown) =>
    detailRefetchInterval({ state: { error } })
  assert.equal(
    polling(
      new ApiError("record not found", {
        kind: "http",
        code: RespCode.NOT_FOUND,
      })
    ),
    false
  )
  assert.equal(
    polling(new ApiError("invalid", { kind: "http", code: RespCode.INVALID })),
    5000
  )
  assert.equal(polling(null), 5000)
})

test("节点指标只在详情总览可见时为所选节点请求和轮询", async (t) => {
  const originalEnvironment = environmentManager.isServer()
  environmentManager.setIsServer(() => false)
  focusManager.setFocused(true)
  const scheduleImmediate = setImmediate
  t.mock.timers.enable()
  t.mock.timers.tick(1000)
  const client = createQueryClient()
  client.mount()
  const requests: string[] = []
  t.mock.method(globalThis, "fetch", async (url: string, init: RequestInit) => {
    assert.ok(url.endsWith("/api/v2/agent/metrics"))
    assert.equal(init.method, "POST")
    assert.ok(init.signal instanceof AbortSignal)
    const request = GetAgentRequest.fromBinary(
      new Uint8Array(init.body as ArrayBuffer)
    )
    requests.push(request.agentId)
    const bytes = GetAgentMetricsResponse.toBinary(
      GetAgentMetricsResponse.create({
        status: { code: RespCode.SUCCESS },
        samples: [{ metrics: { cpuPercent: 0 } }],
      })
    )
    return new Response(Uint8Array.from(bytes).buffer, {
      headers: { "Content-Type": "application/x-protobuf" },
    })
  })
  const observer = new QueryObserver(client, agentMetricsOptions("edge", false))
  const stop = observer.subscribe(() => {})
  t.after(() => {
    stop()
    client.unmount()
    client.clear()
    focusManager.setFocused(undefined)
    environmentManager.setIsServer(() => originalEnvironment)
  })
  const settle = () =>
    new Promise<void>((resolve) => scheduleImmediate(resolve))

  await settle()
  assert.deepEqual(requests, [])
  assert.deepEqual(agentMetricsOptions("edge", true).queryKey, [
    "agents",
    "edge",
    "metrics",
  ])
  observer.setOptions(agentMetricsOptions("edge", true))
  await settle()
  assert.deepEqual(requests, ["edge"])
  assert.equal(
    observer.getCurrentResult().data?.samples[0].metrics?.cpuPercent,
    0
  )
  t.mock.timers.tick(30_000)
  await settle()
  assert.deepEqual(requests, ["edge", "edge"])
  await client.invalidateQueries({ queryKey: ["agents"] })
  assert.deepEqual(requests, ["edge", "edge", "edge"])
  observer.setOptions(agentMetricsOptions("edge", false))
  t.mock.timers.tick(90_000)
  await settle()
  assert.deepEqual(requests, ["edge", "edge", "edge"])
  assert.ok(observer.getCurrentResult().data)
})
