import test from "node:test"
import assert from "node:assert/strict"
import {
  getServiceRuntimeDisplay,
  getServiceRuntimeStatus,
  getServiceAccessPoints,
} from "./service-runtime"
import {
  FRPClientInfo,
  FRPClientProxyInfo,
  FRPClientRuntimeInfo,
  FRPServerInfo,
  FRPConfigMode,
  FRPDesiredState,
} from "./pb/types_frp"
import { ProxyWorkingStatus } from "./pb/common"
import { AgentDesiredState, AgentInfo } from "./pb/types_agent"
import { GetFRPClientRuntimeResponse, FRPRuntimeFreshness } from "./pb/api_frp"
import { encodeConfigJson } from "./api/frp/config"
import { unknownStatus } from "./resource-status"

test("failed service apply shows the retained runtime without claiming the new target is running", () => {
  const client = FRPClientInfo.create({ version: 2n })
  const proxy = FRPClientProxyInfo.create({ name: "web", proxyType: "tcp" })
  const agent = AgentInfo.create({
    connection: { online: true, sessionId: "session" },
  })
  const response = GetFRPClientRuntimeResponse.create({
    targetVersion: 2n,
    freshness: FRPRuntimeFreshness.FRP_RUNTIME_FRESHNESS_FRESH,
    agentConnection: agent.connection,
    runtime: {
      attemptedVersion: 2n,
      appliedVersion: 1n,
      running: true,
      applyError: 'json: unknown field "futureOption"',
      proxies: [{ name: "web", status: "running", remoteAddr: ":6000" }],
    },
  })
  const display = getServiceRuntimeDisplay(proxy, client, response, agent)
  assert.equal(display.sync, "failed")
  assert.equal(display.applyError, response.runtime!.applyError)
  // 旧配置里本服务的代理还在运行；状态只说之前在运行，不确认新目标。
  assert.equal(display.running, true)
  assert.equal(display.proxyStatus, undefined)
  const status = getServiceRuntimeStatus(display)
  assert.equal(status.labelKey, "agent.runtime.previousRunning")
  assert.equal(status.confirmed, false)

  client.version = 3n
  const newer = getServiceRuntimeDisplay(proxy, client, response, agent)
  assert.equal(newer.sync, "pending")
  assert.equal(newer.applyError, undefined)
  assert.equal(newer.running, undefined)

  client.version = 2n
  agent.connection!.sessionId = "reconnected"
  const stale = getServiceRuntimeDisplay(proxy, client, response, agent)
  assert.equal(stale.sync, "unknown")
  assert.equal(stale.applyError, undefined)
  assert.equal(getServiceRuntimeStatus(stale).confirmed, false)
})

test("service running requires its own fresh proxy report and the current target version", () => {
  const client = FRPClientInfo.create({
    frpClientId: "parent",
    version: 2n,
    commonConfigJson: encodeConfigJson({ user: "owner" }),
  })
  const proxy = FRPClientProxyInfo.create({ name: "web", proxyType: "tcp" })
  const agent = AgentInfo.create({
    connection: { online: true, sessionId: "session" },
  })
  const response = GetFRPClientRuntimeResponse.create({
    targetVersion: 2n,
    freshness: FRPRuntimeFreshness.FRP_RUNTIME_FRESHNESS_FRESH,
    agentConnection: agent.connection,
    runtime: {
      running: true,
      appliedVersion: 2n,
      proxies: [{ name: "owner.web", status: "start error", err: "occupied" }],
    },
  })
  assert.equal(
    getServiceRuntimeDisplay(proxy, client, response, agent).running,
    false
  )
  response.runtime!.proxies[0].status = "running"
  response.runtime!.proxies[0].err = ""
  assert.equal(
    getServiceRuntimeDisplay(proxy, client, response, agent).running,
    true
  )
  client.version = 3n
  assert.equal(
    getServiceRuntimeDisplay(proxy, client, response, agent).sync,
    "pending"
  )
  assert.equal(
    getServiceRuntimeDisplay(proxy, client, response, agent).running,
    undefined
  )
  client.version = 2n
  agent.connection!.online = false
  assert.equal(
    getServiceRuntimeDisplay(proxy, client, response, agent).freshness,
    "stale"
  )
  assert.equal(
    getServiceRuntimeDisplay(proxy, client, undefined, agent).running,
    undefined
  )
})

test("HTTP addresses use the vhost port and never invent a usable link", () => {
  const proxy = FRPClientProxyInfo.create({
    proxyType: "http",
    typedConfigJson: encodeConfigJson({
      customDomains: ["web.test"],
      locations: ["/app"],
    }),
  })
  const server = FRPServerInfo.create({
    connectUrls: ["tcp://entry.test:7000"],
    configMode: FRPConfigMode.FRP_CONFIG_MODE_STRUCTURED,
    serverConfigJson: encodeConfigJson({ vhostHTTPPort: 8080 }),
  })
  assert.deepEqual(getServiceAccessPoints(proxy, server, undefined), [
    { text: "http://web.test:8080/app", url: "http://web.test:8080/app" },
  ])
  server.serverConfigJson = encodeConfigJson({})
  assert.equal(
    getServiceAccessPoints(proxy, server, undefined)[0].url,
    undefined
  )
})

test("stopping a target does not claim a fresh but still running report is already stopped", () => {
  const client = FRPClientInfo.create({ version: 2n })
  const proxy = FRPClientProxyInfo.create({ name: "one" })
  const agent = AgentInfo.create({
    desiredState: 2,
    connection: { online: true, sessionId: "session" },
  })
  const response = GetFRPClientRuntimeResponse.create({
    targetVersion: 2n,
    freshness: FRPRuntimeFreshness.FRP_RUNTIME_FRESHNESS_FRESH,
    agentConnection: agent.connection,
    runtime: {
      appliedVersion: 2n,
      running: true,
      proxies: [{ name: "one", status: "running" }],
    },
  })
  assert.equal(
    getServiceRuntimeDisplay(proxy, client, response, agent).overallStopped,
    "agent"
  )
  assert.equal(
    getServiceRuntimeDisplay(proxy, client, response, agent).running,
    true
  )
  response.runtime!.running = false
  assert.equal(
    getServiceRuntimeDisplay(proxy, client, response, agent).running,
    false
  )
  proxy.stopped = true
  client.version = 3n
  assert.equal(
    getServiceRuntimeDisplay(proxy, client, response, agent).sync,
    "pending"
  )
  assert.equal(
    getServiceRuntimeDisplay(proxy, client, response, agent).running,
    undefined
  )
})

test("a newer runtime target prevents claiming an old detail version has applied", () => {
  const client = FRPClientInfo.create({ version: 2n })
  const proxy = FRPClientProxyInfo.create({ name: "one", proxyType: "tcp" })
  const agent = AgentInfo.create({
    connection: { online: true, sessionId: "session" },
  })
  const response = GetFRPClientRuntimeResponse.create({
    targetVersion: 3n,
    freshness: FRPRuntimeFreshness.FRP_RUNTIME_FRESHNESS_FRESH,
    agentConnection: agent.connection,
    runtime: {
      appliedVersion: 2n,
      running: true,
      proxies: [{ name: "one", status: "running", remoteAddr: "entry:6000" }],
    },
  })
  const display = getServiceRuntimeDisplay(proxy, client, response, agent)
  assert.equal(display.sync, "pending")
  assert.equal(display.running, undefined)
  assert.equal(display.proxyStatus, undefined)
})
test("HTTP node reported addresses fill access points when a lossless form view is unavailable", () => {
  const proxy = FRPClientProxyInfo.create({ proxyType: "http" })
  assert.deepEqual(
    getServiceAccessPoints(proxy, undefined, { remoteAddr: "web.test:8080" }),
    [{ text: "http://web.test:8080", url: "http://web.test:8080" }]
  )
})

test("live reports ahead of the detail cannot reuse its stopped target", () => {
  const proxy = FRPClientProxyInfo.create({ name: "one", stopped: true })
  const client = FRPClientInfo.create({ version: 2n })
  const agent = AgentInfo.create({
    connection: { online: true, sessionId: "s" },
  })
  const response = GetFRPClientRuntimeResponse.create({
    targetVersion: 3n,
    freshness: FRPRuntimeFreshness.FRP_RUNTIME_FRESHNESS_FRESH,
    agentConnection: agent.connection,
    runtime: {
      appliedVersion: 3n,
      running: true,
      proxies: [{ name: "one", status: "running" }],
    },
  })
  const display = getServiceRuntimeDisplay(proxy, client, response, agent)
  assert.equal(display.running, undefined)
  assert.equal(display.proxyStatus, undefined)
})
test("HTTP reports retain known locations and incomplete reports stay text", () => {
  const proxy = FRPClientProxyInfo.create({
    proxyType: "http",
    typedConfigJson: encodeConfigJson({ locations: ["/app"] }),
  })
  assert.deepEqual(
    getServiceAccessPoints(proxy, undefined, { remoteAddr: "web.test:8080" }),
    [{ text: "http://web.test:8080/app", url: "http://web.test:8080/app" }]
  )
  assert.deepEqual(
    getServiceAccessPoints(proxy, undefined, { remoteAddr: "web.test" }),
    [{ text: "web.test/app" }]
  )
})
test("TCP reports with an omitted host use the known entry hostname", () => {
  assert.deepEqual(
    getServiceAccessPoints(
      FRPClientProxyInfo.create({ proxyType: "tcp" }),
      FRPServerInfo.create({ connectUrls: ["tcp://entry.test:7000"] }),
      { remoteAddr: ":6000" }
    ),
    [{ text: "entry.test:6000" }]
  )
})
test("外部地址优先于节点上报的监听端口", () => {
  const proxy = FRPClientProxyInfo.create({
    proxyType: "tcp",
    publicUrl: "tcp://203.0.113.10:15432",
    typedConfigJson: encodeConfigJson({ remotePort: 6000 }),
  })
  const server = FRPServerInfo.create({
    connectUrls: ["tcp://entry.test:7000"],
  })
  assert.deepEqual(
    getServiceAccessPoints(
      proxy,
      server,
      ProxyWorkingStatus.create({ remoteAddr: ":6000" })
    ),
    [{ text: "tcp://203.0.113.10:15432" }]
  )
  const http = FRPClientProxyInfo.create({
    proxyType: "http",
    publicUrl: "https://public.test:443/api",
    typedConfigJson: encodeConfigJson({ customDomains: ["internal.test"] }),
  })
  assert.deepEqual(getServiceAccessPoints(http, server, undefined), [
    { text: "https://public.test:443/api", url: "https://public.test:443/api" },
  ])
})

test("原生HTTPS从入口HTTPS端口生成访问地址，不采用HTTP路径", () => {
  const server = FRPServerInfo.create({
    serverConfigJson: encodeConfigJson({
      vhostHTTPPort: 8080,
      vhostHTTPSPort: 8443,
      subDomainHost: "apps.test",
    }),
  })
  const proxy = FRPClientProxyInfo.create({
    proxyType: "https",
    typedConfigJson: encodeConfigJson({
      type: "https",
      customDomains: ["tls.test"],
      subdomain: "secure",
      locations: ["/ignored"],
    }),
  })
  const points = getServiceAccessPoints(proxy, server, undefined)
  assert.deepEqual(
    points.map((point) => point.url),
    ["https://tls.test:8443", "https://secure.apps.test:8443"]
  )
})

test("service status keeps a failed new configuration unconfirmed and names stop reasons", () => {
  const proxy = FRPClientProxyInfo.create({ name: "web", proxyType: "tcp" })
  const agent = AgentInfo.create({
    connection: { online: true, sessionId: "session" },
  })

  const failedClient = FRPClientInfo.create({ version: 2n })
  const failedResponse = GetFRPClientRuntimeResponse.create({
    targetVersion: 2n,
    freshness: FRPRuntimeFreshness.FRP_RUNTIME_FRESHNESS_FRESH,
    agentConnection: agent.connection,
    runtime: {
      attemptedVersion: 2n,
      appliedVersion: 1n,
      running: true,
      applyError: 'json: unknown field "futureOption"',
      proxies: [{ name: "web", status: "running", remoteAddr: ":6000" }],
    },
  })
  const failed = getServiceRuntimeStatus(
    getServiceRuntimeDisplay(proxy, failedClient, failedResponse, agent)
  )
  assert.equal(failed.tone, "warning")
  assert.equal(failed.confirmed, false)
  assert.equal(failed.labelKey, "agent.runtime.previousRunning")
  assert.deepEqual(failed.detailKeys, ["agent.runtime.failed"])
  assert.deepEqual(failed.failures, ['json: unknown field "futureOption"'])

  const stoppedClient = FRPClientInfo.create({
    version: 2n,
    desiredState: FRPDesiredState.FRP_DESIRED_STATE_STOPPED,
  })
  const stoppedResponse = GetFRPClientRuntimeResponse.create({
    targetVersion: 2n,
    freshness: FRPRuntimeFreshness.FRP_RUNTIME_FRESHNESS_FRESH,
    agentConnection: agent.connection,
    runtime: { appliedVersion: 2n, running: false },
  })
  const stopped = getServiceRuntimeStatus(
    getServiceRuntimeDisplay(proxy, stoppedClient, stoppedResponse, agent)
  )
  assert.equal(stopped.tone, "neutral")
  assert.equal(stopped.confirmed, true)
  assert.equal(stopped.labelKey, "agent.runtime.stopped")
  assert.ok(stopped.detailKeys.includes("service.connectorStopped"))

  const nodeStopped = getServiceRuntimeStatus(
    getServiceRuntimeDisplay(
      proxy,
      stoppedClient,
      stoppedResponse,
      AgentInfo.create({
        desiredState: AgentDesiredState.STOPPED,
        connection: agent.connection,
      })
    )
  )
  assert.ok(nodeStopped.detailKeys.includes("service.nodeStopped"))
  assert.ok(!nodeStopped.detailKeys.includes("service.connectorStopped"))

  const offline = getServiceRuntimeStatus(
    getServiceRuntimeDisplay(
      proxy,
      FRPClientInfo.create({ version: 2n }),
      GetFRPClientRuntimeResponse.create({
        agentConnection: { online: false },
      }),
      agent
    )
  )
  assert.equal(offline.tone, "destructive")
  assert.equal(offline.confirmed, true)
  assert.equal(offline.labelKey, "agent.runtime.nodeOffline")
})

test("a service on a failed or stopped connector follows the connector's rule", () => {
  const agent = AgentInfo.create({
    connection: { online: true, sessionId: "session" },
  })
  const client = FRPClientInfo.create({ version: 2n })
  const status = (
    runtime: NonNullable<GetFRPClientRuntimeResponse["runtime"]>,
    proxy = FRPClientProxyInfo.create({ name: "web", proxyType: "tcp" }),
    node = agent
  ) =>
    getServiceRuntimeStatus(
      getServiceRuntimeDisplay(
        proxy,
        client,
        GetFRPClientRuntimeResponse.create({
          targetVersion: 2n,
          freshness: FRPRuntimeFreshness.FRP_RUNTIME_FRESHNESS_FRESH,
          agentConnection: agent.connection,
          runtime,
        }),
        node
      )
    )
  const running = FRPDesiredState.FRP_DESIRED_STATE_RUNNING

  // 首次应用就失败：服务也没在运行，是失败。
  const firstFailed = status(
    FRPClientRuntimeInfo.create({
      attemptedVersion: 2n,
      applyError: "bad port",
      desiredState: running,
    })
  )
  assert.equal(firstFailed.tone, "destructive")
  assert.equal(firstFailed.confirmed, true)
  assert.deepEqual(firstFailed.failures, ["bad port"])

  // 连接器崩溃：服务是红色，带上连接器的退出错误。
  const crashed = FRPClientRuntimeInfo.create({
    attemptedVersion: 2n,
    appliedVersion: 2n,
    runError: "connection refused",
    desiredState: running,
    proxies: [{ name: "web" }],
  })
  const crashedService = status(crashed)
  assert.equal(crashedService.tone, "destructive")
  assert.equal(crashedService.confirmed, true)
  assert.equal(crashedService.labelKey, "agent.runtime.stopped")
  assert.deepEqual(crashedService.failures, ["connection refused"])

  // 期望运行却没在运行，也没有错误：红色。
  assert.equal(
    status(FRPClientRuntimeInfo.create({ ...crashed, runError: "" })).tone,
    "destructive"
  )

  // 停用的服务按期望停止，连接器的失败不算它的失败。
  const disabled = status(
    crashed,
    FRPClientProxyInfo.create({ name: "web", proxyType: "tcp", stopped: true })
  )
  assert.equal(disabled.tone, "neutral")
  assert.deepEqual(disabled.failures, [])

  // 节点整体停止：连接器期望运行也按期望停止。
  const nodeStopped = status(
    FRPClientRuntimeInfo.create({ ...crashed, runError: "" }),
    undefined,
    AgentInfo.create({
      desiredState: AgentDesiredState.STOPPED,
      connection: agent.connection,
    })
  )
  assert.equal(nodeStopped.tone, "neutral")
  assert.ok(nodeStopped.detailKeys.includes("service.nodeStopped"))
})

test("a service without a display is unknown", () => {
  assert.deepEqual(getServiceRuntimeStatus(undefined), unknownStatus)
})

test("service diagnostics list the connector report errors and its own proxy error", () => {
  const client = FRPClientInfo.create({ version: 2n })
  const proxy = FRPClientProxyInfo.create({ name: "web", proxyType: "tcp" })
  const agent = AgentInfo.create({
    connection: { online: true, sessionId: "session" },
  })
  const display = getServiceRuntimeDisplay(
    proxy,
    client,
    GetFRPClientRuntimeResponse.create({
      targetVersion: 2n,
      freshness: FRPRuntimeFreshness.FRP_RUNTIME_FRESHNESS_FRESH,
      agentConnection: agent.connection,
      runtime: {
        attemptedVersion: 2n,
        appliedVersion: 2n,
        running: true,
        restoreError: "restore failed",
        proxies: [{ name: "web", status: "start error", err: "occupied" }],
      },
    }),
    agent
  )
  assert.deepEqual(display.diagnostics, ["restore failed", "occupied"])
})

test("a proxy that is still starting is unconfirmed, not stopped", () => {
  const agent = AgentInfo.create({
    connection: { online: true, sessionId: "session" },
  })
  const client = FRPClientInfo.create({ version: 2n })
  const proxy = FRPClientProxyInfo.create({ name: "web", proxyType: "tcp" })
  const status = (proxyState: { status: string; err?: string }) =>
    getServiceRuntimeStatus(
      getServiceRuntimeDisplay(
        proxy,
        client,
        GetFRPClientRuntimeResponse.create({
          targetVersion: 2n,
          freshness: FRPRuntimeFreshness.FRP_RUNTIME_FRESHNESS_FRESH,
          agentConnection: agent.connection,
          runtime: {
            attemptedVersion: 2n,
            appliedVersion: 2n,
            running: true,
            desiredState: FRPDesiredState.FRP_DESIRED_STATE_RUNNING,
            proxies: [{ name: "web", ...proxyState }],
          },
        }),
        agent
      )
    )

  for (const phase of ["", "new", "wait start"]) {
    const starting = status({ status: phase })
    assert.equal(starting.tone, "warning", phase)
    assert.equal(starting.confirmed, false, phase)
  }
  assert.equal(status({ status: "running" }).tone, "success")
  const failed = status({ status: "start error", err: "port occupied" })
  assert.equal(failed.tone, "destructive")
  assert.deepEqual(failed.failures, ["port occupied"])
})
