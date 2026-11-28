import type { ParseKeys } from "i18next"

// URL 解析会忽略部分控制字符，先拒绝它们以保持回跳校验与浏览器一致。
const unsafePath = /[\\\u0000-\u001f\u007f]/ // eslint-disable-line no-control-regex
const origin = "https://local.invalid"

// 合法的本站路径原样返回（含查询和锚点）；其他情况是 undefined。
function readReturnPath(value: string | null): string | undefined {
  if (
    !value?.startsWith("/") ||
    value.startsWith("//") ||
    unsafePath.test(value)
  )
    return undefined
  try {
    const url = new URL(value, origin)
    const decodedPath = decodeURIComponent(url.pathname)
    if (
      url.origin !== origin ||
      decodedPath.startsWith("//") ||
      unsafePath.test(decodedPath)
    )
      return undefined
    const path = new URL(decodedPath, url.origin).pathname.replace(/\/+$/, "")
    if (path === "/login" || path === "/register") return undefined
    return url.pathname + url.search + url.hash
  } catch {
    return undefined
  }
}

// 本站路径解析成 URL，用来读取 pathname 和查询参数。
export function parseLocalPath(path: string): URL {
  return new URL(path, origin)
}

export function getReturnPath(value: string | null): string {
  return readReturnPath(value) ?? "/"
}

export type ReturnTarget = {
  to: string
  crumbKey: ParseKeys
  backKey: ParseKeys
}

const routes: readonly {
  prefix: string
  crumbKey: ParseKeys
  backKey: ParseKeys
}[] = [
  {
    prefix: "/agents/detail",
    crumbKey: "agent.title",
    backKey: "navigation.back.agent",
  },
  {
    prefix: "/agents",
    crumbKey: "agent.title",
    backKey: "navigation.back.agents",
  },
  {
    prefix: "/frp/servers/create",
    crumbKey: "ingress.new",
    backKey: "navigation.back.previous",
  },
  {
    prefix: "/frp/servers/detail",
    crumbKey: "ingress.title",
    backKey: "navigation.back.gateway",
  },
  {
    prefix: "/frp/servers",
    crumbKey: "ingress.title",
    backKey: "navigation.back.gateways",
  },
  {
    prefix: "/frp/clients/create",
    crumbKey: "connector.new",
    backKey: "navigation.back.previous",
  },
  {
    prefix: "/frp/clients/detail",
    crumbKey: "connector.title",
    backKey: "navigation.back.connector",
  },
  {
    prefix: "/frp/clients",
    crumbKey: "connector.title",
    backKey: "navigation.back.connectors",
  },
  {
    prefix: "/services/create",
    crumbKey: "service.new",
    backKey: "navigation.back.previous",
  },
  {
    prefix: "/services/detail",
    crumbKey: "service.title",
    backKey: "navigation.back.service",
  },
  {
    prefix: "/services",
    crumbKey: "service.title",
    backKey: "navigation.back.services",
  },
  {
    prefix: "/workers/create",
    crumbKey: "worker.createTitle",
    backKey: "navigation.back.previous",
  },
  {
    prefix: "/workers/publish",
    crumbKey: "worker.publishTitle",
    backKey: "navigation.back.previous",
  },
  {
    prefix: "/workers/detail",
    crumbKey: "worker.title",
    backKey: "navigation.back.worker",
  },
  {
    prefix: "/workers",
    crumbKey: "worker.title",
    backKey: "navigation.back.workers",
  },
  {
    prefix: "/wireguard/networks/create",
    crumbKey: "wg.createNetwork",
    backKey: "navigation.back.previous",
  },
  {
    prefix: "/wireguard/networks/detail",
    crumbKey: "wg.network",
    backKey: "navigation.back.network",
  },
  {
    prefix: "/wireguard/interfaces/create",
    crumbKey: "wg.createInterface",
    backKey: "navigation.back.previous",
  },
  {
    prefix: "/wireguard/interfaces/detail",
    crumbKey: "entities.interface.name",
    backKey: "navigation.back.interface",
  },
  {
    prefix: "/wireguard",
    crumbKey: "wg.title",
    backKey: "navigation.back.wireguard",
  },
]

const overview = {
  crumbKey: "navigation.overview",
  backKey: "navigation.back.overview",
} as const
const previous = {
  crumbKey: "navigation.previous",
  backKey: "navigation.back.previous",
} as const

// 删除后回到来源页。来源页是被一起回收的连接器的详情时，它已经不存在，改去 fallback。
export function getPathAfterReclaim(
  backTo: string,
  reclaimedConnectorId: string | undefined, // undefined 表示没有回收连接器
  fallback: string
): string {
  if (!reclaimedConnectorId) return backTo
  const source = parseLocalPath(backTo)
  return source.pathname === "/frp/clients/detail" &&
    source.searchParams.get("id") === reclaimedConnectorId
    ? fallback
    : backTo
}

// 在连接器页删除了它的最后一个服务、连接器被一起回收后，离开连接器页回到来源页。
// 来源是服务详情时，那个服务已经随连接器删除，改去 fallback。
export function getPathAfterConnectorReclaimed(
  backTo: string,
  fallback: string
): string {
  return parseLocalPath(backTo).pathname === "/services/detail"
    ? fallback
    : backTo
}

// returnTo 合法就按它查路由表，否则用 fallbackPath 查表。
// 按路径段前缀匹配，最长的优先；"/" 只匹配首页本身；都不匹配时是「上一页」。
export function getReturnTarget(
  returnTo: string | null,
  fallbackPath: string
): ReturnTarget {
  const to = readReturnPath(returnTo) ?? fallbackPath
  const pathname = parseLocalPath(to).pathname
  if (pathname === "/") return { to, ...overview }
  let match: (typeof routes)[number] | undefined
  for (const route of routes) {
    if (
      (pathname === route.prefix || pathname.startsWith(route.prefix + "/")) &&
      (!match || route.prefix.length > match.prefix.length)
    )
      match = route
  }
  return {
    to,
    ...(match
      ? { crumbKey: match.crumbKey, backKey: match.backKey }
      : previous),
  }
}
