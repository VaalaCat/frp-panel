import assert from "node:assert/strict"
import { test } from "node:test"
import {
  agentMetricsTrend,
  bucketStartMs,
  buildOverviewFrpLinks,
  overviewAttention,
  overviewKPIs,
  overviewLoad,
  overviewLocations,
  overviewNodeTop,
  overviewRange,
  overviewRuntimeCounts,
  overviewSlowWGLinks,
  overviewTrafficSeries,
  overviewTrend,
  overviewVersions,
} from "./platform-overview"
import {
  GetOverviewTrafficResponse,
  GetPlatformOverviewResponse,
} from "./pb/api_user"
import { FRPRuntimeFreshness, GetFRPClientRuntimeResponse } from "./pb/api_frp"
import { WorkerRuntimeFreshness } from "./pb/api_worker"
import { GeoSource } from "./pb/common"
import {
  AgentInfo,
  AgentMetricsSample,
  type AgentMetrics,
} from "./pb/types_agent"
import { FRPDesiredState } from "./pb/types_frp"

test("首页四格使用快照时间统计运行接口和需关注节点", () => {
  const data = GetPlatformOverviewResponse.create({
    capturedAtMs: 200_000n,
    agents: [
      { agentId: "online", connection: { online: true } },
      { agentId: "offline", connection: {}, lastSeenAtMs: 1n },
      { agentId: "waiting", connection: {} },
      { agentId: "unknown" },
    ],
    networkCount: 2n,
    interfaceCount: 4n,
    interfaces: [
      { agentId: "online", summary: { reportedAtMs: 80_000n, running: true } },
      { agentId: "online", summary: { reportedAtMs: 79_999n, running: true } },
    ],
    servers: [{}],
    clients: [{}, {}],
    serviceCount: 3n,
    workerCount: 4n,
  })
  assert.deepEqual(overviewKPIs(data, false), {
    agents: { online: 1, total: 4, offline: 1, waiting: 1, unknown: 1 },
    wireguard: { networks: 2n, runningInterfaces: 1, interfaces: 4n },
    frp: {
      servers: 1,
      runningServers: 0,
      clients: 2,
      runningClients: 0,
      services: 3n,
      workers: 4n,
      runningWorkers: 0,
    },
    attention: 1,
  })
  assert.equal(overviewKPIs(data, true).wireguard.runningInterfaces, 0)
})

test("地点按国家和城市分组，前八名以外合计，停靠区单列", () => {
  const agents = [
    ...["I", "H", "G", "F", "E", "D", "C", "B", "A"].map((city) =>
      AgentInfo.create({
        connection: { online: city === "I" },
        location: { source: GeoSource.GEOIP, country: "CA", city },
      })
    ),
    AgentInfo.create({
      connection: { online: true },
      location: { source: GeoSource.GEOIP, country: "CA" },
    }),
    AgentInfo.create({ location: { source: GeoSource.GEOIP, country: "CA" } }),
    AgentInfo.create({
      connection: { online: true },
      location: { source: GeoSource.LAN },
    }),
    AgentInfo.create({}),
  ]
  const { places, located, others, lan, unlocated } = overviewLocations(agents)
  assert.deepEqual(
    places.map(({ city }) => city),
    ["", "A", "B", "C", "D", "E", "F", "G"]
  )
  assert.deepEqual(places[0], {
    key: "CA",
    country: "CA",
    city: "",
    online: 1,
    total: 2,
  })
  assert.deepEqual(located, { online: 2, total: 11 })
  assert.deepEqual(others, { online: 1, total: 2 })
  assert.deepEqual(lan, { online: 1, total: 1 })
  assert.deepEqual(unlocated, { online: 0, total: 1 })
})

test("需关注按离线时长、等待接入和旧版本分组，同一节点只出现一次", () => {
  const capturedAtMs = 100_000_000n
  const data = GetPlatformOverviewResponse.create({
    capturedAtMs,
    masterVersion: "v2.0.0",
    agents: [
      { agentId: "old", connection: { online: true, programVersion: "1.2.3" } },
      { agentId: "waiting", connection: {} },
      {
        agentId: "dedup",
        connection: { online: true, programVersion: "2.0.0-rc.1" },
      },
      {
        agentId: "dedup",
        connection: {},
        lastSeenAtMs: capturedAtMs - 86_400_000n,
      },
      {
        agentId: "recent",
        connection: {},
        lastSeenAtMs: capturedAtMs - 86_399_999n,
      },
      { agentId: "unknown", lastSeenAtMs: 1n },
      {
        agentId: "invalid",
        connection: { online: true, programVersion: "dev" },
      },
      {
        agentId: "current",
        connection: { online: true, programVersion: "2.0.0" },
      },
    ],
  })
  assert.deepEqual(
    overviewAttention(data).map(({ agent, reason }) => [agent.agentId, reason]),
    [
      ["dedup", "offline"],
      ["waiting", "waiting"],
      ["old", "behind"],
    ]
  )
  assert.equal(overviewKPIs(data, false).attention, 3)
})

test("WG 慢连接先列不可达，排除未知 RTT，仅保留前五条", () => {
  const data = GetPlatformOverviewResponse.create({
    wgLinks: [
      { networkId: 1, latencyMs: 0 },
      { networkId: 2, latencyMs: 20 },
      { networkId: 3, latencyMs: 50 },
      { networkId: 4, latencyMs: 10 },
      { networkId: 5, latencyMs: 200 },
      { networkId: 6, latencyMs: 100 },
      { networkId: 7, unreachable: true },
    ],
  })
  assert.deepEqual(
    overviewSlowWGLinks(data.wgLinks).map(({ networkId }) => networkId),
    [7, 5, 6, 3, 2]
  )
  assert.deepEqual(
    overviewSlowWGLinks(data.wgLinks.slice(0, 2)).map(
      ({ networkId }) => networkId
    ),
    [2]
  )
  assert.equal(data.wgLinks[0].networkId, 1)
})

test("本地日期与空日", () => {
  // 1. 从浏览器当地时间前推日历日。
  const now = new Date(2026, 10, 24, 0, 30)
  assert.deepEqual(overviewRange(7, now), {
    startDay: "2026-11-18",
    endDay: "2026-11-24",
  })
  assert.deepEqual(overviewRange(30, now), {
    startDay: "2026-10-26",
    endDay: "2026-11-24",
  })
  assert.deepEqual(overviewRange(7, new Date(2026, 2, 10, 0, 30)), {
    startDay: "2026-03-04",
    endDay: "2026-03-10",
  })

  // 2. 聚合大字节值和并列协议，区分实测零和未上报的一天。
  const large = 9007199254740993n
  const series = overviewTrafficSeries(
    GetOverviewTrafficResponse.create({
      startDay: "2026-11-18",
      endDay: "2026-11-20",
      buckets: [
        { day: "2026-11-18", proxyType: "udp", trafficIn: large },
        { day: "2026-11-18", proxyType: "tcp", trafficOut: large },
        { day: "2026-11-19", proxyType: "http" },
      ],
      topServices: [{ trafficIn: large }],
    })
  )
  assert.equal(series.inBytes, large)
  assert.equal(series.outBytes, large)
  assert.deepEqual(series.days, [
    { day: "2026-11-18", inBytes: large, outBytes: large, reported: true },
    { day: "2026-11-19", inBytes: 0n, outBytes: 0n, reported: true },
    { day: "2026-11-20", inBytes: 0n, outBytes: 0n, reported: false },
  ])
  assert.deepEqual(series.protocols, [
    { protocol: "tcp", bytes: large },
    { protocol: "udp", bytes: large },
  ])
})

test("运行分母与确认状态", () => {
  // 1. 准备不同连接和报告状态的节点与实例。
  const connection = { online: true, sessionId: "current" }
  const report = GetFRPClientRuntimeResponse.create({
    agentConnection: connection,
    freshness: FRPRuntimeFreshness.FRP_RUNTIME_FRESHNESS_FRESH,
    targetVersion: 2n,
    runtime: { running: true, appliedVersion: 2n },
  })
  const data = GetPlatformOverviewResponse.create({
    agents: [
      { agentId: "active", connection },
      { agentId: "waiting", connection: {} },
      { agentId: "offline", connection: {}, lastSeenAtMs: 1n },
      { agentId: "unknown" },
    ],
    clients: [
      { frpClientId: "active", agentId: "active", report, version: 2n },
      { frpClientId: "pending", agentId: "active", report, version: 3n },
      {
        frpClientId: "stopped",
        agentId: "active",
        version: 2n,
        report: {
          ...report,
          runtime: {
            appliedVersion: 2n,
            running: false,
            desiredState: FRPDesiredState.FRP_DESIRED_STATE_STOPPED,
          },
        },
      },
      { frpClientId: "external" },
      { frpClientId: "hidden", agentId: "hidden", report, version: 2n },
      { frpClientId: "missing", agentId: "active" },
    ],
    servers: [
      { frpServerId: "active", agentId: "active", report, version: 2n },
      {
        frpServerId: "stale",
        agentId: "active",
        version: 2n,
        report: {
          ...report,
          freshness: FRPRuntimeFreshness.FRP_RUNTIME_FRESHNESS_STALE,
        },
      },
      {
        frpServerId: "old-session",
        agentId: "active",
        version: 2n,
        report: {
          ...report,
          agentConnection: { ...connection, sessionId: "old" },
        },
      },
    ],
  })

  // 2. 仅累计由既有状态函数确认的运行结果。
  assert.deepEqual(overviewRuntimeCounts(data, false), {
    online: 1,
    offline: 1,
    waiting: 1,
    unknown: 1,
    runningServers: 1,
    runningClients: 1,
    runningWorkers: 0,
    runningInterfaces: 0,
  })
  assert.equal(data.clients.length, 6)
  assert.equal(data.servers.length, 3)
  const failed = overviewRuntimeCounts(data, true)
  assert.equal(failed.runningServers, 0)
  assert.equal(failed.runningClients, 0)
})

test("首页主机负载按各指标的有效节点独立合计", () => {
  const gib = 1024n ** 3n
  const diskSize = 9007199254740993n
  const now = 200_000
  const agent = (
    metrics: Partial<AgentMetrics>,
    online = true,
    receivedAtMs = 199_000n,
    sessionId = "current"
  ) =>
    AgentInfo.create({
      connection: { online, sessionId: "current" },
      latestMetrics: { sessionId, receivedAtMs, metrics },
    })
  const large = {
    cpuPercent: 100,
    logicalCpuCount: 2,
    memoryUsedBytes: gib,
    memoryTotalBytes: 2n * gib,
    diskUsedBytes: diskSize,
    diskTotalBytes: diskSize * 2n,
    netRxBytesPerSecond: 5,
  }
  const small = {
    cpuPercent: 0,
    logicalCpuCount: 6,
    memoryUsedBytes: 3n * gib,
    memoryTotalBytes: 6n * gib,
    diskUsedBytes: 1n,
    diskTotalBytes: 2n,
    netRxBytesPerSecond: 0,
    netTxBytesPerSecond: 8,
  }
  assert.deepEqual(
    overviewLoad(
      [
        agent(large),
        agent(small),
        agent(large, false),
        agent(large, true, 109_999n),
        agent(large, true, 199_000n, "old"),
        agent({ cpuPercent: 90, memoryUsedBytes: gib, diskTotalBytes: 0n }),
      ],
      now
    ),
    {
      contributingAgents: 2,
      cpuPercent: 25,
      cpuUsedCores: 2,
      cpuTotalCores: 8,
      memory: { usedBytes: 4n * gib, totalBytes: 8n * gib, percent: 50 },
      disk: {
        usedBytes: diskSize + 1n,
        totalBytes: diskSize * 2n + 2n,
        percent: 50,
      },
      netRxBytesPerSecond: 5,
      netTxBytesPerSecond: 8,
    }
  )
  const partial = overviewLoad([agent({ netRxBytesPerSecond: 0 })], now)
  assert.equal(partial.contributingAgents, 1)
  assert.equal(partial.netRxBytesPerSecond, 0)
  assert.equal(partial.netTxBytesPerSecond, undefined)
  assert.equal(partial.cpuPercent, undefined)
  assert.equal(partial.memory, undefined)
  assert.equal(partial.disk, undefined)
})

test("首页按原始版本分组，仅给合法的较低版本升级提示", () => {
  const online = (programVersion: string) =>
    AgentInfo.create({ connection: { online: true, programVersion } })
  const agents = [
    online("v1.9.0"),
    online("v1.10.0-rc.1"),
    online("v1.10.0+build.42"),
    online("v1.10.0+build.42"),
    online("1.11.0"),
    online("dev-build"),
    online(""),
    AgentInfo.create({ connection: { online: false } }),
    AgentInfo.create({
      connection: { online: false, programVersion: "1.0.0" },
    }),
    AgentInfo.create(),
  ]
  const groups = overviewVersions(agents, "v1.10.0")
  assert.equal(groups.length, 8)
  for (const [version, count, behind] of [
    ["v1.9.0", 1, true],
    ["v1.10.0-rc.1", 1, true],
    ["v1.10.0+build.42", 2, false],
    ["1.11.0", 1, false],
    ["dev-build", 1, false],
  ] as const) {
    assert.deepEqual(
      groups.find(
        (group) => group.kind === "version" && group.version === version
      ),
      {
        kind: "version",
        version,
        count,
        behind,
      }
    )
  }
  for (const [kind, count] of [
    ["onlineUnknown", 1],
    ["offline", 2],
    ["unknown", 1],
  ] as const) {
    assert.deepEqual(
      groups.find((group) => group.kind === kind),
      {
        kind,
        count,
        behind: false,
      }
    )
  }
  assert.ok(
    overviewVersions(agents, "dev-build").every((group) => !group.behind)
  )
})

test("首页与详情共用 60 个完整桶的边界，缺值与真实零各自保留", () => {
  const end = 3_000_000
  const start = end - 60 * 30_000
  assert.equal(bucketStartMs(start + 29_999), start)
  assert.equal(bucketStartMs(start + 30_000), start + 30_000)
  const overview = overviewTrend(
    GetPlatformOverviewResponse.create({
      capturedAtMs: BigInt(end + 17),
      loadSeries: [
        { bucketMs: BigInt(end), cpuCoresUsed: 999 },
        {
          bucketMs: BigInt(start + 30_000),
          nodeCount: 1,
          cpuCoresTotal: 2n,
          memoryUsedBytes: 1n,
          memoryTotalBytes: 0n,
          netTxBytesPerSecond: 0,
        },
        {
          bucketMs: BigInt(start),
          nodeCount: 2,
          cpuCoresUsed: 2,
          cpuCoresTotal: 8n,
          memoryUsedBytes: 1n,
          memoryTotalBytes: 10n,
        },
        {
          bucketMs: BigInt(end - 30_000),
          nodeCount: 1,
          cpuCoresUsed: 0,
          cpuCoresTotal: 2n,
        },
      ],
    }),
    end + 45_000
  )
  const detail = agentMetricsTrend(
    [
      AgentMetricsSample.create({
        receivedAtMs: BigInt(start - 1),
        metrics: { cpuPercent: 100 },
      }),
      AgentMetricsSample.create({
        receivedAtMs: BigInt(start),
        sessionId: "old",
        metrics: {
          sampledAtMs: BigInt(end),
          cpuPercent: 25,
          logicalCpuCount: 8,
          memoryUsedBytes: 1n,
          memoryTotalBytes: 10n,
        },
      }),
      AgentMetricsSample.create({
        receivedAtMs: BigInt(start + 30_000),
        sessionId: "old",
        metrics: { cpuPercent: 99, netRxBytesPerSecond: 99 },
      }),
      AgentMetricsSample.create({
        receivedAtMs: BigInt(start + 59_999),
        sessionId: "new",
        metrics: {
          logicalCpuCount: 2,
          memoryUsedBytes: 1n,
          memoryTotalBytes: 0n,
          netTxBytesPerSecond: 0,
        },
      }),
      AgentMetricsSample.create({
        receivedAtMs: BigInt(end - 1),
        sessionId: "new",
        metrics: { cpuPercent: 0, logicalCpuCount: 2 },
      }),
      AgentMetricsSample.create({
        receivedAtMs: BigInt(end),
        metrics: { cpuPercent: 50 },
      }),
    ],
    end + 17
  )
  for (const trend of [overview, detail]) {
    assert.equal(trend.length, 60)
    assert.equal(trend[0].bucketMs, start)
    assert.equal(trend[0].cpuPercent, 25)
    assert.equal(trend[0].memory?.percent, 10)
    assert.equal(trend[1].cpuPercent, undefined)
    assert.equal(trend[1].memory, undefined)
    assert.equal(trend[1].netRxBytesPerSecond, undefined)
    assert.equal(trend[1].netTxBytesPerSecond, 0)
    assert.equal(trend[2].nodeCount, 0)
    assert.equal(trend[2].cpuPercent, undefined)
    assert.equal(trend[59].bucketMs, end - 30_000)
    assert.equal(trend[59].cpuPercent, 0)
  }
  assert.equal(overview[0].nodeCount, 2)
  assert.equal(detail[0].nodeCount, 1)
  assert.equal(detail[0].sessionId, "old")
  assert.equal(detail[1].sessionId, "new")
})

test("节点排名只取在线新鲜的有效值，支持切换指标和同值排序", () => {
  const now = 100_000
  const node = (
    id: string,
    cpu: number | undefined,
    disk: bigint | undefined,
    receivedAtMs = 99_000n,
    online = true
  ) =>
    AgentInfo.create({
      agentId: id,
      name: "Node " + id,
      connection: { online, sessionId: "s" },
      latestMetrics: {
        sessionId: "s",
        receivedAtMs,
        metrics: {
          cpuPercent: cpu,
          logicalCpuCount: 8,
          diskUsedBytes: disk,
          diskTotalBytes: 10n,
          memoryUsedBytes: disk,
          memoryTotalBytes: 5n,
        },
      },
    })
  const data = GetPlatformOverviewResponse.create({
    agents: [
      node("b", 20, 2n),
      node("a", 20, 1n),
      node("c", 30, 0n),
      node("d", 10, undefined),
      node("e", 5, undefined),
      node("f", 0, undefined),
      node("stale", 100, 10n, 0n),
      node("offline", 100, 10n, 99_000n, false),
      node("missing-cpu", undefined, 2n),
    ],
  })
  assert.deepEqual(
    overviewNodeTop(data, "cpu", now).map((row) => row.agent.agentId),
    ["c", "a", "b", "d", "e"]
  )
  for (const metric of ["disk", "memory"] as const)
    assert.deepEqual(
      overviewNodeTop(data, metric, now).map((row) => row.agent.agentId),
      ["b", "missing-cpu", "a", "c"]
    )
  assert.equal(overviewNodeTop(data, "cpu", now)[0].agent.name, "Node c")
})

test("组件分子去重 Worker，只计有当前线上报告的接口", () => {
  const connection = { online: true, sessionId: "s" }
  const report = {
    agentConnection: connection,
    targetVersion: 2n,
    freshness: WorkerRuntimeFreshness.FRESH,
    runtime: { running: true, appliedVersion: 2n },
  }
  const interfaceSummary = { reportedAtMs: BigInt(Date.now()), running: true }
  const data = GetPlatformOverviewResponse.create({
    agents: [
      { agentId: "a", connection },
      { agentId: "b", connection },
    ],
    workerCount: 3n,
    workerDeployments: [
      { workerId: "active", agentId: "a", report },
      { workerId: "active", agentId: "b", report },
      { workerId: "hidden", agentId: "hidden", report },
      {
        workerId: "stale",
        agentId: "a",
        report: {
          ...report,
          agentConnection: { ...connection, sessionId: "old" },
        },
      },
    ],
    interfaceCount: 4n,
    interfaces: [
      { agentId: "a", summary: interfaceSummary },
      { agentId: "", summary: interfaceSummary },
      { agentId: "missing", summary: interfaceSummary },
      {
        agentId: "a",
        summary: {
          ...interfaceSummary,
          reportedAtMs: interfaceSummary.reportedAtMs - 120_001n,
        },
      },
    ],
  })
  const live = overviewRuntimeCounts(data, false)
  assert.equal(live.runningWorkers, 1)
  assert.equal(live.runningInterfaces, 1)
  const failed = overviewRuntimeCounts(data, true)
  assert.equal(failed.runningWorkers, 0)
  assert.equal(failed.runningInterfaces, 0)
})

test("首页 FRP 绑定按可见 Agent 对合并，任一双端运行即标记运行", () => {
  const connection = { online: true, sessionId: "current" }
  const running = {
    agentConnection: connection,
    freshness: FRPRuntimeFreshness.FRP_RUNTIME_FRESHNESS_FRESH,
    runtime: { running: true },
  }
  const data = GetPlatformOverviewResponse.create({
    agents: ["a", "b", "c"].map((agentId) => ({ agentId, connection })),
    servers: [
      { frpServerId: "a", agentId: "a", report: running },
      { frpServerId: "b", agentId: "b", report: running },
      { frpServerId: "c", agentId: "c" },
      { frpServerId: "hidden", agentId: "hidden" },
      { frpServerId: "unbound" },
    ],
    clients: [
      { agentId: "b", frpServerId: "a" },
      { agentId: "a", frpServerId: "b", report: running },
      { agentId: "a", frpServerId: "c", report: running },
      { agentId: "hidden", frpServerId: "a", report: running },
      { agentId: "a", frpServerId: "hidden" },
      { agentId: "a", frpServerId: "a", report: running },
      { agentId: "a", frpServerId: "unbound" },
      { agentId: "a", frpServerId: "missing" },
      { agentId: "a" },
      { frpServerId: "a" },
    ],
  })
  assert.deepEqual(
    buildOverviewFrpLinks(data.clients, data.servers, data.agents),
    [
      { source: "b", target: "a", count: 2, running: true },
      { source: "a", target: "c", count: 1, running: false },
    ]
  )
})
