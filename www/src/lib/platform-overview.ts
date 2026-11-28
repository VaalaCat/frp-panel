import { lt, valid } from "semver"
import { getAgentMetricsFreshness } from "./agent-metrics"
import { getAgentConnectionStatus } from "./agent-connection"
import { getFRPRuntimeDisplay, getFRPRuntimeStatus } from "./frp-runtime"
import type {
  GetOverviewTrafficResponse,
  GetPlatformOverviewResponse,
  OverviewClient,
  OverviewLoadBucket,
  OverviewServer,
  OverviewWGLink,
} from "./pb/api_user"
import { GeoSource } from "./pb/common"
import type {
  AgentInfo,
  AgentMetrics,
  AgentMetricsSample,
} from "./pb/types_agent"
import { getInterfaceRuntimeStatus } from "./wireguard-runtime"
import { getWorkerRuntimeStatus } from "./worker-runtime"

export type OverviewRange = { startDay: string; endDay: string }

// overviewRange 返回以浏览器本地今天为终点的日期范围。
export function overviewRange(days: 7 | 30, now: Date): OverviewRange {
  // 1. 按本地日历前推并格式化起止日。
  const start = new Date(now)
  start.setDate(start.getDate() - (days - 1))
  return { startDay: localDay(start), endDay: localDay(now) }
}

function localDay(date: Date): string {
  const year = String(date.getFullYear()).padStart(4, "0")
  const month = String(date.getMonth() + 1).padStart(2, "0")
  const day = String(date.getDate()).padStart(2, "0")
  return `${year}-${month}-${day}`
}

type DailyTraffic = {
  day: string
  inBytes: bigint
  outBytes: bigint
  reported: boolean
}

// overviewTrafficSeries 汇总窗口用量、每日流量和协议分布。
export function overviewTrafficSeries(data: GetOverviewTrafficResponse): {
  inBytes: bigint
  outBytes: bigint
  days: DailyTraffic[]
  protocols: { protocol: string; bytes: bigint }[]
} {
  // 1. 按响应日期补齐每日刻度。
  const days = new Map<string, DailyTraffic>()
  const date = new Date(`${data.startDay}T00:00:00Z`)
  const end = new Date(`${data.endDay}T00:00:00Z`)
  for (; date <= end; date.setUTCDate(date.getUTCDate() + 1)) {
    const day = date.toISOString().slice(0, 10)
    days.set(day, { day, inBytes: 0n, outBytes: 0n, reported: false })
  }

  // 2. 从流量桶累计字节并标记上报日期。
  let inBytes = 0n
  let outBytes = 0n
  const byProtocol = new Map<string, bigint>()
  for (const bucket of data.buckets) {
    const day = days.get(bucket.day)
    if (day) {
      day.inBytes += bucket.trafficIn
      day.outBytes += bucket.trafficOut
      day.reported = true
    }
    inBytes += bucket.trafficIn
    outBytes += bucket.trafficOut
    byProtocol.set(
      bucket.proxyType,
      (byProtocol.get(bucket.proxyType) ?? 0n) +
        bucket.trafficIn +
        bucket.trafficOut
    )
  }

  // 3. 按用量和协议名称排序。
  const protocols = Array.from(byProtocol, ([protocol, bytes]) => ({
    protocol,
    bytes,
  })).filter(({ bytes }) => bytes > 0n)
  protocols.sort((a, b) => {
    if (a.bytes !== b.bytes) return a.bytes > b.bytes ? -1 : 1
    return a.protocol.localeCompare(b.protocol)
  })
  return { inBytes, outBytes, days: Array.from(days.values()), protocols }
}

// overviewRuntimeCounts 统计节点连接状态和确认运行的组件。
export function overviewRuntimeCounts(
  data: GetPlatformOverviewResponse,
  updateFailed: boolean,
  capturedAtMs = BigInt(Date.now())
): {
  online: number
  offline: number
  waiting: number
  unknown: number
  runningServers: number
  runningClients: number
  runningWorkers: number
  runningInterfaces: number
} {
  // 1. 按现有节点状态分类，并记录可见节点。
  const agents = new Map(data.agents.map((agent) => [agent.agentId, agent]))
  const counts = {
    online: 0,
    offline: 0,
    waiting: 0,
    unknown: 0,
    runningServers: 0,
    runningClients: 0,
    runningWorkers: 0,
    runningInterfaces: 0,
  }
  for (const agent of data.agents) {
    switch (getAgentConnectionStatus(agent).labelKey) {
      case "agent.connection.online":
        counts.online++
        break
      case "agent.connection.offline":
        counts.offline++
        break
      case "agent.connection.waiting":
        counts.waiting++
        break
      default:
        counts.unknown++
    }
  }

  // 2. 按现有 FRP 状态累计确认运行的网关和连接器。
  const isRunning = (item: OverviewClient | OverviewServer) =>
    isOverviewFrpRunning(item, agents.get(item.agentId ?? ""), updateFailed)
  counts.runningServers = data.servers.filter(isRunning).length
  counts.runningClients = data.clients.filter(isRunning).length

  // 3. 每个 Worker 有一个确认运行的可见部署即可计入。
  const runningWorkers = new Set<string>()
  for (const { workerId, agentId, report } of data.workerDeployments) {
    const connection = agents.get(agentId)?.connection
    if (!connection?.online || !report) continue
    const status = getWorkerRuntimeStatus(
      report,
      report.targetVersion,
      updateFailed,
      connection
    )
    if (status.confirmed && status.labelKey === "worker.status.running")
      runningWorkers.add(workerId)
  }
  counts.runningWorkers = runningWorkers.size

  // 4. 按接口的近期运行摘要逐个计数，外部接口没有托管节点。
  for (const { agentId, summary } of data.interfaces) {
    const connection = agents.get(agentId)?.connection
    if (!agentId || !connection?.online || !summary || updateFailed) continue
    if (capturedAtMs - summary.reportedAtMs > 120_000n) continue
    const status = getInterfaceRuntimeStatus(summary, connection)
    if (status.confirmed && status.labelKey === "wg.running")
      counts.runningInterfaces++
  }
  return counts
}

// overviewKPIs 汇总首页四格的节点、组网、资源和异常数。
export function overviewKPIs(
  data: GetPlatformOverviewResponse,
  updateFailed: boolean
) {
  const {
    online,
    offline,
    waiting,
    unknown,
    runningInterfaces,
    runningServers,
    runningClients,
    runningWorkers,
  } = overviewRuntimeCounts(data, updateFailed, data.capturedAtMs)
  return {
    agents: { online, total: data.agents.length, offline, waiting, unknown },
    wireguard: {
      networks: data.networkCount,
      runningInterfaces,
      interfaces: data.interfaceCount,
    },
    frp: {
      servers: data.servers.length,
      runningServers,
      clients: data.clients.length,
      runningClients,
      services: data.serviceCount,
      workers: data.workerCount,
      runningWorkers,
    },
    attention: overviewAttention(data).length,
  }
}

type LocationCount = { online: number; total: number }
type OverviewPlace = LocationCount & {
  key: string
  country: string
  city: string
}

function isOverviewFrpRunning(
  item: OverviewClient | OverviewServer,
  agent: AgentInfo | undefined,
  updateFailed = false
): boolean {
  const status = getFRPRuntimeStatus(
    getFRPRuntimeDisplay(item.report, agent, updateFailed, item.version)
  )
  return status.confirmed && status.labelKey === "agent.runtime.running"
}

export function buildOverviewFrpLinks(
  clients: readonly OverviewClient[],
  servers: readonly OverviewServer[],
  agents: readonly AgentInfo[]
) {
  const visible = new Map(agents.map((agent) => [agent.agentId, agent]))
  const byServerId = new Map(
    servers.map((server) => [server.frpServerId, server])
  )
  const links = new Map<
    string,
    { source: string; target: string; count: number; running: boolean }
  >()
  for (const client of clients) {
    const server = client.frpServerId && byServerId.get(client.frpServerId)
    const source = client.agentId
    const target = server ? server.agentId : undefined
    if (!server || !source || !target || source === target) continue
    const clientAgent = visible.get(source)
    const serverAgent = visible.get(target)
    if (!clientAgent || !serverAgent) continue

    const key = JSON.stringify(
      source < target ? [source, target] : [target, source]
    )
    const link = links.get(key) ?? { source, target, count: 0, running: false }
    link.count++
    link.running ||=
      isOverviewFrpRunning(client, clientAgent) &&
      isOverviewFrpRunning(server, serverAgent)
    links.set(key, link)
  }
  return [...links.values()]
}

// overviewLocations 按地点归组，并单列两个停靠区。
export function overviewLocations(agents: readonly AgentInfo[]) {
  const locations = new Map<string, OverviewPlace>()
  const located = { online: 0, total: 0 }
  const lan = { online: 0, total: 0 }
  const unlocated = { online: 0, total: 0 }
  const others = { online: 0, total: 0 }
  for (const agent of agents) {
    const { location } = agent
    const online = Number(
      getAgentConnectionStatus(agent).labelKey === "agent.connection.online"
    )
    if (
      location?.source === GeoSource.GEOIP &&
      Math.abs(location.longitude) <= 180 &&
      Math.abs(location.latitude) <= 90
    ) {
      const { country, city } = location
      const key = city ? `${country}:${city}` : country
      const place = locations.get(key) ?? {
        key,
        country,
        city,
        online: 0,
        total: 0,
      }
      place.online += online
      place.total++
      locations.set(key, place)
      located.online += online
      located.total++
    } else {
      const dock = location?.source === GeoSource.LAN ? lan : unlocated
      dock.online += online
      dock.total++
    }
  }
  const ranked = [...locations.values()].sort(
    (a, b) => b.total - a.total || (a.key < b.key ? -1 : 1)
  )
  for (const place of ranked.slice(8)) {
    others.online += place.online
    others.total += place.total
  }
  return { places: ranked.slice(0, 8), located, others, lan, unlocated }
}

type AttentionReason = "offline" | "waiting" | "behind"

// overviewAttention 优先列长期离线，其次列等待接入和需要升级的节点。
export function overviewAttention(data: GetPlatformOverviewResponse) {
  const behindVersions = new Set(
    overviewVersions(data.agents, data.masterVersion).flatMap((group) =>
      group.kind === "version" && group.behind ? [group.version] : []
    )
  )
  const groups: Record<AttentionReason, AgentInfo[]> = {
    offline: [],
    waiting: [],
    behind: [],
  }
  for (const agent of data.agents) {
    const { labelKey } = getAgentConnectionStatus(agent)
    if (
      labelKey === "agent.connection.offline" &&
      data.capturedAtMs - agent.lastSeenAtMs >= 86_400_000n
    ) {
      groups.offline.push(agent)
    } else if (labelKey === "agent.connection.waiting") {
      groups.waiting.push(agent)
    } else if (
      labelKey === "agent.connection.online" &&
      behindVersions.has(agent.connection?.programVersion ?? "")
    ) {
      groups.behind.push(agent)
    }
  }
  const seen = new Set<string>()
  return (["offline", "waiting", "behind"] as const).flatMap((reason) =>
    groups[reason].flatMap((agent) => {
      if (seen.has(agent.agentId)) return []
      seen.add(agent.agentId)
      return [{ agent, reason }]
    })
  )
}

// overviewSlowWGLinks 取不可达和 RTT 最高的五条在用连接。
export function overviewSlowWGLinks(links: readonly OverviewWGLink[]) {
  return links
    .filter(({ unreachable, latencyMs }) => unreachable || latencyMs > 0)
    .sort(
      (a, b) =>
        Number(b.unreachable) - Number(a.unreachable) ||
        b.latencyMs - a.latencyMs
    )
    .slice(0, 5)
}

type Capacity = { usedBytes: bigint; totalBytes: bigint }
type CapacityLoad = Capacity & { percent: number }

export type OverviewLoad = {
  contributingAgents: number
  cpuPercent?: number
  cpuUsedCores?: number
  cpuTotalCores?: number
  memory?: CapacityLoad
  disk?: CapacityLoad
  netRxBytesPerSecond?: number
  netTxBytesPerSecond?: number
}

// overviewLoad 按各指标的有效样本汇总在线节点的当前负载。
export function overviewLoad(
  agents: readonly AgentInfo[],
  nowMs: number
): OverviewLoad {
  let contributingAgents = 0
  let weightedCPU = 0
  let cores = 0
  const memory: Capacity = { usedBytes: 0n, totalBytes: 0n }
  const disk: Capacity = { usedBytes: 0n, totalBytes: 0n }
  let netRxBytesPerSecond: number | undefined
  let netTxBytesPerSecond: number | undefined

  for (const agent of agents) {
    // 1. 跳过离线、过期和未采集的节点。
    const sample = agent.latestMetrics
    const metrics = sample?.metrics
    if (!metrics || getAgentMetricsFreshness(agent, sample, nowMs) !== "fresh")
      continue

    // 2. 按逻辑核数加权 CPU，内存和系统盘分别累加有效容量。
    const { cpuPercent, logicalCpuCount } = metrics
    const hasCPU =
      cpuPercent !== undefined &&
      logicalCpuCount !== undefined &&
      logicalCpuCount > 0
    if (hasCPU) {
      weightedCPU += cpuPercent * logicalCpuCount
      cores += logicalCpuCount
    }
    const hasMemory = addCapacity(
      memory,
      metrics.memoryUsedBytes,
      metrics.memoryTotalBytes
    )
    const hasDisk = addCapacity(
      disk,
      metrics.diskUsedBytes,
      metrics.diskTotalBytes
    )

    // 3. 分别累加收发速率，任一指标有效的节点计入参与节点数。
    const rx = metrics.netRxBytesPerSecond
    const tx = metrics.netTxBytesPerSecond
    if (rx !== undefined) netRxBytesPerSecond = (netRxBytesPerSecond ?? 0) + rx
    if (tx !== undefined) netTxBytesPerSecond = (netTxBytesPerSecond ?? 0) + tx
    if (hasCPU || hasMemory || hasDisk || rx !== undefined || tx !== undefined)
      contributingAgents++
  }

  // 4. 有有效分母时才计算使用率，容量字节数仍保留 bigint。
  return {
    contributingAgents,
    cpuPercent: cores ? weightedCPU / cores : undefined,
    cpuUsedCores: cores ? weightedCPU / 100 : undefined,
    cpuTotalCores: cores || undefined,
    memory: capacityLoad(memory.usedBytes, memory.totalBytes),
    disk: capacityLoad(disk.usedBytes, disk.totalBytes),
    netRxBytesPerSecond,
    netTxBytesPerSecond,
  }
}

// addCapacity 累加同时具备已用值和有效总容量的节点。
function addCapacity(
  target: Capacity,
  usedBytes?: bigint,
  totalBytes?: bigint
): boolean {
  if (usedBytes === undefined || totalBytes === undefined || totalBytes <= 0n)
    return false
  target.usedBytes += usedBytes
  target.totalBytes += totalBytes
  return true
}

// capacityLoad 保留精确容量，并计算用于展示的使用百分比。
function capacityLoad(
  usedBytes?: bigint,
  totalBytes?: bigint
): CapacityLoad | undefined {
  if (usedBytes === undefined || !totalBytes) return undefined
  return {
    usedBytes,
    totalBytes,
    percent: (Number(usedBytes) / Number(totalBytes)) * 100,
  }
}

const unversionedKinds = ["onlineUnknown", "offline", "unknown"] as const
type UnversionedKind = (typeof unversionedKinds)[number]

export type OverviewVersionGroup =
  | { kind: "version"; version: string; count: number; behind: boolean }
  | { kind: UnversionedKind; count: number; behind: false }

// overviewVersions 按原始版本统计节点，并标出可确认低于 Master 的版本。
export function overviewVersions(
  agents: readonly AgentInfo[],
  masterVersion: string
): OverviewVersionGroup[] {
  // 1. 在线节点按原始版本分组，其余按连接事实计数。
  const versions = new Map<string, number>()
  const unversioned = { onlineUnknown: 0, offline: 0, unknown: 0 }
  for (const { connection } of agents) {
    if (!connection) unversioned.unknown++
    else if (!connection.online) unversioned.offline++
    else if (!connection.programVersion) unversioned.onlineUnknown++
    else {
      const version = connection.programVersion
      versions.set(version, (versions.get(version) ?? 0) + 1)
    }
  }

  // 2. 仅比较两侧都能按 semver 解析的版本。
  const master = valid(masterVersion)
  const groups: OverviewVersionGroup[] = Array.from(
    versions,
    ([version, count]) => {
      const parsed = valid(version)
      return {
        kind: "version",
        version,
        count,
        behind: !!(master && parsed && lt(parsed, master)),
      }
    }
  )
  for (const kind of unversionedKinds) {
    const count = unversioned[kind]
    if (count) groups.push({ kind, count, behind: false })
  }
  return groups
}

const loadBucketWidthMs = 30_000
const loadBucketCount = 60

export type ResourceLoad = Omit<OverviewLoad, "contributingAgents">
export type OverviewTrendPoint = ResourceLoad & {
  bucketMs: number
  nodeCount: number
  sessionId?: string
}
type LoadTotals = Omit<OverviewLoadBucket, "bucketMs" | "nodeCount">

// bucketStartMs 返回接收时间所在的 30 秒桶起点。
export function bucketStartMs(ms: number): number {
  return Math.floor(ms / loadBucketWidthMs) * loadBucketWidthMs
}

// alignLoadBuckets 将按接收顺序排列的事实放进最近 60 个完整桶。
function alignLoadBuckets<T>(
  items: readonly T[],
  receivedAt: (item: T) => bigint,
  nowMs: number
): { bucketMs: number; item: T | undefined }[] {
  // 1. 同一个桶只保留最后一份事实。
  const end = bucketStartMs(nowMs)
  const start = end - loadBucketCount * loadBucketWidthMs
  const buckets = new Map<number, T>()
  for (const item of items) {
    const bucketMs = bucketStartMs(Number(receivedAt(item)))
    if (bucketMs >= start && bucketMs < end) buckets.set(bucketMs, item)
  }

  // 2. 按时间补齐缺桶，供图表断线。
  return Array.from({ length: loadBucketCount }, (_, index) => {
    const bucketMs = start + index * loadBucketWidthMs
    return { bucketMs, item: buckets.get(bucketMs) }
  })
}

// loadFromTotals 从核数、字节和速率事实计算图表读数。
function loadFromTotals(totals: LoadTotals): ResourceLoad {
  const cpuUsedCores = totals.cpuCoresUsed
  const cpuTotalCores =
    totals.cpuCoresTotal === undefined
      ? undefined
      : Number(totals.cpuCoresTotal)
  return {
    cpuPercent:
      cpuUsedCores !== undefined && cpuTotalCores
        ? (100 * cpuUsedCores) / cpuTotalCores
        : undefined,
    cpuUsedCores,
    cpuTotalCores,
    memory: capacityLoad(totals.memoryUsedBytes, totals.memoryTotalBytes),
    disk: capacityLoad(totals.diskUsedBytes, totals.diskTotalBytes),
    netRxBytesPerSecond: totals.netRxBytesPerSecond,
    netTxBytesPerSecond: totals.netTxBytesPerSecond,
  }
}

// agentMetricTotals 将单节点采样转换成与合计桶相同的数值字段。
function agentMetricTotals(metrics: AgentMetrics): LoadTotals {
  const cores = metrics.logicalCpuCount
  const percent = metrics.cpuPercent
  return {
    cpuCoresUsed:
      cores !== undefined && percent !== undefined
        ? (percent * cores) / 100
        : undefined,
    cpuCoresTotal: cores === undefined ? undefined : BigInt(cores),
    memoryUsedBytes: metrics.memoryUsedBytes,
    memoryTotalBytes: metrics.memoryTotalBytes,
    diskUsedBytes: metrics.diskUsedBytes,
    diskTotalBytes: metrics.diskTotalBytes,
    netRxBytesPerSecond: metrics.netRxBytesPerSecond,
    netTxBytesPerSecond: metrics.netTxBytesPerSecond,
  }
}

// agentMetricsLoad 换算节点最新读数，供列表、详情和榜单共用。
export function agentMetricsLoad(
  metrics: AgentMetrics | undefined
): ResourceLoad {
  if (!metrics) return {}
  return {
    ...loadFromTotals(agentMetricTotals(metrics)),
    cpuPercent: metrics.cpuPercent,
  }
}

// overviewTrend 按快照采集时间对齐合计序列，换算每桶读数。
export function overviewTrend(
  data: GetPlatformOverviewResponse,
  nowMs: number
): OverviewTrendPoint[] {
  // 1. 优先使用 Master 固定的快照时间，保持序列相对同一边界。
  return alignLoadBuckets(
    data.loadSeries,
    (bucket) => bucket.bucketMs,
    Number(data.capturedAtMs) || nowMs
  ).map(({ bucketMs, item }) => ({
    bucketMs,
    nodeCount: item?.nodeCount ?? 0,
    ...(item ? loadFromTotals(item) : {}),
  }))
}

// agentMetricsTrend 按接收时间对齐单节点样本，保留会话用于分段。
export function agentMetricsTrend(
  samples: readonly AgentMetricsSample[],
  nowMs: number
): OverviewTrendPoint[] {
  // 1. 复用桶边界和换算规则，同桶只取该节点最后一份报告。
  return alignLoadBuckets(samples, (sample) => sample.receivedAtMs, nowMs).map(
    ({ bucketMs, item }) => ({
      bucketMs,
      nodeCount: item ? 1 : 0,
      sessionId: item?.sessionId,
      ...(item?.metrics ? loadFromTotals(agentMetricTotals(item.metrics)) : {}),
    })
  )
}

export type OverviewNodeSort = "cpu" | "memory" | "disk"
export type OverviewNodeUsage = { agent: AgentInfo; load: ResourceLoad }

// overviewNodeTop 按所选资源的使用率返回最多五个在线新鲜节点。
export function overviewNodeTop(
  data: GetPlatformOverviewResponse,
  sortBy: OverviewNodeSort,
  nowMs: number
): OverviewNodeUsage[] {
  // 1. 从最新样本选出可排名的节点，保留该节点的其他读数。
  const rows: (OverviewNodeUsage & { percent: number })[] = []
  for (const agent of data.agents) {
    const sample = agent.latestMetrics
    if (getAgentMetricsFreshness(agent, sample, nowMs) !== "fresh") continue
    const load = agentMetricsLoad(sample?.metrics)
    const percent = sortBy === "cpu" ? load.cpuPercent : load[sortBy]?.percent
    if (percent !== undefined) rows.push({ agent, load, percent })
  }

  // 2. 使用未取整占比，同值时按节点 ID 升序。
  rows.sort(
    (a, b) =>
      b.percent - a.percent || a.agent.agentId.localeCompare(b.agent.agentId)
  )
  return rows.slice(0, 5).map(({ agent, load }) => ({ agent, load }))
}
