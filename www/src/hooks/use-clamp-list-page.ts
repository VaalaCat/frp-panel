import { useEffect } from "react"
import { useSearchParams } from "react-router"
import { clampListPage, writeListQuery } from "@/lib/list-query"
import type { ListQuery } from "@/lib/list-query"

// 服务端分页的列表：查询稳定（settled）后，URL 里的页码若超出总页数，
// 把页码改成最后一页（replace，不增加历史记录）。删除最后一页的唯一一行、
// 或别处改动了数据后，页面不会停在一个空的越界页上。
export function useClampListPage({
  query,
  total,
  settled,
  prefix = "",
}: {
  query: ListQuery
  total: bigint | number | undefined
  settled: boolean
  prefix?: string
}) {
  const [, setParams] = useSearchParams()
  useEffect(() => {
    if (!settled || total === undefined) return
    const page = clampListPage(query.page, Number(total), query.pageSize)
    if (page !== query.page)
      setParams(
        (previous) => writeListQuery(previous, { ...query, page }, prefix),
        {
          replace: true,
        }
      )
  }, [settled, total, query, prefix, setParams])
}
