import { listSortFields, readListQuery, writeListQuery } from "./list-query"
import type { ListQuery } from "./list-query"

export type MemberKindFilter = "all" | "managed" | "external"
export type InterfaceListQuery = ListQuery & { kind: MemberKindFilter }
export type ConnectionSourceFilter = "all" | "manual" | "automatic" | "external"
export type ConnectionListQuery = ListQuery & {
  source: ConnectionSourceFilter
  kind: MemberKindFilter
  node: number // 本端接口 ID，0 表示不筛选
}

function readKind(value: string | null): MemberKindFilter {
  return value === "managed" || value === "external" ? value : "all"
}
function readSource(value: string | null): ConnectionSourceFilter {
  return value === "manual" || value === "automatic" || value === "external"
    ? value
    : "all"
}
function readNode(value: string | null): number {
  const node = /^\d+$/.test(value ?? "") ? Number(value) : 0
  return Number.isSafeInteger(node) ? node : 0
}
// 默认值（all、0）不写进 URL
function setFilter(
  params: URLSearchParams,
  key: string,
  value: string | number,
  fallback: string | number
) {
  if (value === fallback) params.delete(key)
  else params.set(key, String(value))
}

export function readInterfaceListQuery(
  params: URLSearchParams,
  prefix: string
): InterfaceListQuery {
  return {
    ...readListQuery(params, prefix, listSortFields.interfaces),
    kind: readKind(params.get(prefix + "kind")),
  }
}
// keyword 或筛选变化时页码回到 1，排序保留
export function writeInterfaceListQuery(
  params: URLSearchParams,
  query: InterfaceListQuery,
  prefix: string
): URLSearchParams {
  const old = readInterfaceListQuery(params, prefix)
  const changed = old.keyword !== query.keyword || old.kind !== query.kind
  const result = writeListQuery(
    params,
    { ...query, page: changed ? 1 : query.page },
    prefix
  )
  setFilter(result, prefix + "kind", query.kind, "all")
  return result
}

export function readConnectionListQuery(
  params: URLSearchParams,
  prefix: string
): ConnectionListQuery {
  return {
    ...readListQuery(params, prefix, listSortFields.connections),
    source: readSource(params.get(prefix + "source")),
    kind: readKind(params.get(prefix + "kind")),
    node: readNode(params.get(prefix + "node")),
  }
}
export function writeConnectionListQuery(
  params: URLSearchParams,
  query: ConnectionListQuery,
  prefix: string
): URLSearchParams {
  const old = readConnectionListQuery(params, prefix)
  const changed =
    old.keyword !== query.keyword ||
    old.source !== query.source ||
    old.kind !== query.kind ||
    old.node !== query.node
  const result = writeListQuery(
    params,
    { ...query, page: changed ? 1 : query.page },
    prefix
  )
  setFilter(result, prefix + "source", query.source, "all")
  setFilter(result, prefix + "kind", query.kind, "all")
  setFilter(result, prefix + "node", query.node, 0)
  return result
}
