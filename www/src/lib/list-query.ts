import type { ListSort } from "./pb/common"

export type ListQuery = {
  page: number
  pageSize: 10 | 20 | 50 | 100
  keyword: string
  sort?: ListSort // undefined 表示默认排序（第一个排序字段升序）
}
// 与后端白名单一致；前端自己排序的列表也在这里声明
export const listSortFields = {
  agents: ["name", "last_seen"],
  gateways: ["name", "node"],
  connectors: ["name", "node", "gateway"],
  services: ["name", "node", "gateway"],
  workers: ["name", "version"],
  visitors: ["name", "protocol", "connector"],
  networks: ["name"],
  interfaces: ["name"],
  connections: ["local", "peer"],
} as const
// 没有 sort 时列表按排序字段的第一项升序（多数列表是 name，WG 连接是 local）；
// URL 和 ListQuery 都不带默认排序，需要显示时用它
export function defaultListSort(sortFields: readonly string[]): ListSort {
  return { field: sortFields[0], desc: false }
}
function canonicalListSort(
  sort: ListSort,
  sortFields: readonly string[]
): ListSort | undefined {
  const fallback = defaultListSort(sortFields)
  return sort.field === fallback.field && sort.desc === fallback.desc
    ? undefined
    : sort
}
// URL：<prefix>sort=<field>，降序时再加 <prefix>order=desc；默认排序（第一个字段升序）不写。
// sort 不在 sortFields 里按默认排序处理，不传 sortFields 的列表没有排序
export function readListQuery(
  params: URLSearchParams,
  prefix = "",
  sortFields?: readonly string[]
): ListQuery {
  const field = params.get(prefix + "sort") ?? ""
  const sort = sortFields?.includes(field)
    ? canonicalListSort(
        { field, desc: params.get(prefix + "order") === "desc" },
        sortFields
      )
    : undefined
  const pageText = params.get(prefix + "page") ?? ""
  const page = /^\d+$/.test(pageText) ? Number(pageText) : 1
  const pageSize = Number(params.get(prefix + "pageSize"))
  return {
    page: page >= 1 && page <= 2147483647 ? page : 1,
    pageSize: [10, 20, 50, 100].includes(pageSize)
      ? (pageSize as ListQuery["pageSize"])
      : 20,
    keyword: params.get(prefix + "keyword") ?? "",
    ...(sort && { sort }),
  }
}
export function writeListQuery(
  params: URLSearchParams,
  query: ListQuery,
  prefix = ""
): URLSearchParams {
  const updated = new URLSearchParams(params)
  for (const [key, value] of [
    ["page", query.page === 1 ? "" : String(query.page)],
    ["pageSize", query.pageSize === 20 ? "" : String(query.pageSize)],
    ["keyword", query.keyword],
  ]) {
    if (value) updated.set(prefix + key, value)
    else updated.delete(prefix + key)
  }
  if (query.sort) {
    updated.set(prefix + "sort", query.sort.field)
    if (query.sort.desc) updated.set(prefix + "order", "desc")
    else updated.delete(prefix + "order")
  } else {
    updated.delete(prefix + "sort")
    updated.delete(prefix + "order")
  }
  return updated
}
// 点表头：别的列 → 升序；同列升序 → 降序；同列降序 → 默认排序。
// 没有 sort 时当前列是默认排序字段（升序），所以默认列第一次点击是降序
export function nextListSort(
  current: ListSort | undefined,
  field: string,
  sortFields: readonly string[]
): ListSort | undefined {
  const active = current ?? defaultListSort(sortFields)
  if (active.field !== field)
    return canonicalListSort({ field, desc: false }, sortFields)
  return active.desc ? undefined : { field, desc: true }
}
export function getListPageCount(
  total: bigint,
  pageSize: ListQuery["pageSize"]
): bigint {
  return total > 0n ? (total + BigInt(pageSize) - 1n) / BigInt(pageSize) : 1n
}

// 前端自己分页的列表：URL 里的页码可能超出筛选后的页数，显示时取最后一页（不改 URL）
export function clampListPage(
  page: number,
  total: number,
  pageSize: ListQuery["pageSize"]
): number {
  return Math.min(page, Number(getListPageCount(BigInt(total), pageSize)))
}

export type ListSortValue = string | number | bigint | undefined
const collator = new Intl.Collator(undefined, { sensitivity: "base" })
function compareValues(
  a: NonNullable<ListSortValue>,
  b: NonNullable<ListSortValue>
) {
  if (typeof a === "string" || typeof b === "string")
    return collator.compare(String(a), String(b))
  return a < b ? -1 : a > b ? 1 : 0
}
// 前端自己分页的列表用它排序，规则与后端相同：
// 有 sort 时先按该字段（空值总在最后），再按 name、id 升序；
// 没有 sort 或字段不在 fields 里时，只按 name、id 升序
export function sortListRows<T>(
  rows: readonly T[],
  sort: ListSort | undefined,
  keys: {
    name(row: T): string
    id(row: T): string
    fields: Record<string, (row: T) => ListSortValue>
  }
): T[] {
  const field =
    sort && Object.hasOwn(keys.fields, sort.field)
      ? keys.fields[sort.field]
      : undefined
  return [...rows].sort((left, right) => {
    if (sort && field) {
      const a = field(left)
      const b = field(right)
      const aEmpty = a === undefined || a === ""
      const bEmpty = b === undefined || b === ""
      if (aEmpty !== bEmpty) return aEmpty ? 1 : -1
      if (!aEmpty && !bEmpty) {
        const order = compareValues(a, b)
        if (order) return sort.desc ? -order : order
      }
    }
    return (
      collator.compare(keys.name(left), keys.name(right)) ||
      collator.compare(keys.id(left), keys.id(right))
    )
  })
}
