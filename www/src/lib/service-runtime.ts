import {
  getFRPRuntimeDiagnostics,
  getFRPRuntimeDisplay,
  getFRPRuntimeStatus,
  type FRPRuntimeDisplay,
} from "./frp-runtime"
import { unknownStatus, type ResourceStatus } from "./resource-status"
import type { GetFRPClientRuntimeResponse } from "./pb/api_frp"
import { AgentDesiredState, type AgentInfo } from "./pb/types_agent"
import type { ProxyWorkingStatus } from "./pb/common"
import type {
  FRPClientProxyInfo,
  FRPClientInfo,
  FRPServerInfo,
} from "./pb/types_frp"
import { FRPDesiredState } from "./pb/types_frp"
import { decodeConfigJson } from "./api/frp/config"
import { readServiceHTTPPort } from "./service-url"

export type ServiceRuntimeDisplay = FRPRuntimeDisplay & {
  overallStopped: "agent" | "client" | undefined
  proxyStatus: ProxyWorkingStatus | undefined
  applyError: string | undefined
  /** 连接器报告里的错误原文，加上本服务代理的错误。 */
  diagnostics: string[]
}
/**
 * 服务沿用所属连接器的运行报告，只把运行与否、期望停止和失败换成本服务代理的事实；
 * 状态规则仍由 getFRPRuntimeStatus 决定。
 */
export function getServiceRuntimeDisplay(
  proxy: FRPClientProxyInfo,
  client: FRPClientInfo,
  response: GetFRPClientRuntimeResponse | undefined,
  agent: AgentInfo | undefined,
  updateFailed = false
): ServiceRuntimeDisplay {
  const display = getFRPRuntimeDisplay(
    response,
    agent,
    updateFailed,
    client.version
  )
  const runtime = response?.runtime
  const common = client.commonConfigJson.length
    ? (decodeConfigJson(client.commonConfigJson) as { user?: string })
    : {}
  const name = common.user ? `${common.user}.${proxy.name}` : proxy.name
  const reported = runtime?.proxies.find((report) => report.name === name)
  // 连接器刚启动、还没登录网关时代理没有阶段，new、wait start 也还在启动：
  // 不能确认运行，也不算停止。
  const proxyStarting =
    !reported?.err &&
    (!reported?.status ||
      reported.status === "new" ||
      reported.status === "wait start")
  const reportedRunning = !runtime?.running
    ? false
    : proxyStarting
      ? undefined
      : reported?.status === "running" && !reported.err
  const targetVersion =
    response?.targetVersion && response.targetVersion > client.version
      ? response.targetVersion
      : client.version
  const matches =
    display.freshness === "fresh" &&
    runtime?.appliedVersion === client.version &&
    targetVersion === client.version
  const overallStopped =
    agent?.desiredState === AgentDesiredState.STOPPED
      ? "agent"
      : client.desiredState === FRPDesiredState.FRP_DESIRED_STATE_STOPPED
        ? "client"
        : undefined
  const proxyStatus = matches ? reported : undefined
  return {
    ...display,
    // 新配置应用失败时，报告仍是旧配置的运行结果。
    running: matches
      ? proxy.stopped || !runtime?.running
        ? false
        : reported
          ? reportedRunning
          : undefined
      : display.sync === "failed"
        ? reportedRunning
        : undefined,
    // 服务停用、连接器或节点的目标是停止：和 overallStopped 的说明一致。
    desiredStopped: display.desiredStopped || proxy.stopped || !!overallStopped,
    failure: proxyStatus?.err || display.failure,
    overallStopped,
    proxyStatus,
    applyError: display.sync === "failed" ? runtime?.applyError : undefined,
    diagnostics: [
      ...getFRPRuntimeDiagnostics(runtime),
      ...(proxyStatus?.err ? [proxyStatus.err] : []),
    ],
  }
}
export function getServiceRuntimeStatus(
  display: ServiceRuntimeDisplay | undefined
): ResourceStatus {
  if (!display) return unknownStatus
  const status = getFRPRuntimeStatus(display)
  const stopKey =
    display.overallStopped === "agent"
      ? "service.nodeStopped"
      : display.overallStopped === "client"
        ? "service.connectorStopped"
        : undefined
  return stopKey
    ? { ...status, detailKeys: [...status.detailKeys, stopKey] }
    : status
}
export function getServiceAccessPoints(
  proxy: FRPClientProxyInfo,
  server: FRPServerInfo | undefined,
  status: ProxyWorkingStatus | undefined
): Array<{ text: string; url?: string }> {
  let config: Record<string, unknown> = {}
  try {
    config = decodeConfigJson(proxy.typedConfigJson) as Record<string, unknown>
  } catch {
    /* 原文解析失败时保留节点诊断。 */
  }
  const publicURL = proxy.publicUrl
  if (typeof publicURL === "string" && publicURL) {
    return [
      {
        text: publicURL,
        ...(publicURL.startsWith("http://") || publicURL.startsWith("https://")
          ? { url: publicURL }
          : {}),
      },
    ]
  }
  let host = ""
  try {
    host =
      server?.accessHosts[0] || new URL(server?.connectUrls[0] ?? "").hostname
  } catch {
    /* 入口地址不足。 */
  }
  if (!["http", "https"].includes(proxy.proxyType)) {
    if (status?.remoteAddr)
      return [
        {
          text:
            status.remoteAddr.startsWith(":") && host
              ? `${host}${status.remoteAddr}`
              : status.remoteAddr,
        },
      ]
    const port = config.remotePort
    return host && Number.isInteger(port) && Number(port) > 0
      ? [{ text: `${host}:${port}` }]
      : []
  }
  let serverConfig: { vhostHTTPPort?: number; subDomainHost?: string } = {}
  try {
    serverConfig = decodeConfigJson(
      server?.serverConfigJson ?? new Uint8Array()
    ) as typeof serverConfig
  } catch {
    /* 原文入口的端口未知。 */
  }
  const domains = Array.isArray(config.customDomains)
    ? config.customDomains.filter(
        (value): value is string => typeof value === "string"
      )
    : []
  if (
    typeof config.subdomain === "string" &&
    config.subdomain &&
    serverConfig.subDomainHost
  )
    domains.push(`${config.subdomain}.${serverConfig.subDomainHost}`)
  const httpPort = readServiceHTTPPort(config, server)
  const declaredPort =
    !server?.agentId && readServiceHTTPPort(config) !== undefined
  const addresses =
    status?.remoteAddr && !declaredPort
      ? status.remoteAddr.split(",").map((value) => value.trim())
      : domains.map((domain) => (httpPort ? `${domain}:${httpPort}` : domain))
  const locations =
    proxy.proxyType === "http" &&
    Array.isArray(config.locations) &&
    config.locations.length
      ? config.locations
      : [""]
  return addresses.flatMap((address) =>
    locations.map((location) => {
      const path = location === "/" ? "" : String(location)
      const text = `${address}${path}`
      try {
        const url = new URL(`${proxy.proxyType}://${text}`)
        if (
          /:[0-9]+$/.test(address) &&
          url.hostname &&
          !url.username &&
          !url.password &&
          !text.includes("*") &&
          !text.includes("{{")
        ) {
          const value = url.toString().replace(/\/$/, path ? "/" : "")
          return { text: value, url: value }
        }
      } catch {
        /* 不完整的域名只显示文本。 */
      }
      return { text }
    })
  )
}
