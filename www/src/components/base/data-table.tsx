import type { ReactNode } from "react"
import { useTranslation } from "react-i18next"
import { ArrowDownIcon, ArrowUpIcon, ChevronsUpDownIcon } from "lucide-react"
import {
  Table,
  TableBody,
  TableCaption,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table"
import { Skeleton } from "@/components/ui/skeleton"
import { RequestError } from "@/components/base/request-error"
import { CopyButton } from "@/components/base/copy-button"
import { Button } from "@/components/ui/button"
import { defaultListSort, nextListSort } from "@/lib/list-query"
import type { ListSort } from "@/lib/pb/common"
import { cn, updateOverflowTitle } from "@/lib/utils"

export type DataTableColumn<T> = {
  id: string
  header: ReactNode
  cell: (row: T) => ReactNode
  className?: string
  sortField?: string // 可排序的列；表格同时收到 sortFields 和 onSortChange 时才生效
}
export type DataTableResult<T> =
  | { state: "loading"; rows?: readonly T[] }
  | { state: "ready"; rows: readonly T[] }
  | { state: "error"; error: unknown; rows?: readonly T[] }

export function DataTableId({ value }: { value: string }) {
  const { t } = useTranslation()
  return (
    <div className="flex w-64 max-w-full items-center gap-2">
      <span
        className="min-w-0 flex-1 truncate"
        onMouseEnter={updateOverflowTitle}
        onFocus={updateOverflowTitle}
      >
        {value}
      </span>
      <CopyButton
        value={value}
        label={t("common.actions.copyLabel", { label: "ID" })}
      />
    </div>
  )
}

export function DataTableHead<T>({
  column,
  sort,
  sortFields,
  onSortChange,
}: {
  column: DataTableColumn<T>
  sort?: ListSort // undefined 表示默认排序：sortFields 第一项升序
  sortFields?: readonly string[]
  onSortChange?(sort: ListSort | undefined): void
}) {
  const className = cn(
    "h-9 px-3 py-2 text-ui whitespace-nowrap",
    column.className,
    column.id === "actions" && "w-px text-right"
  )
  const field = column.sortField
  if (!field || !sortFields || !onSortChange)
    return <TableHead className={className}>{column.header}</TableHead>
  // 没有 sort 时按默认排序字段升序排列，该列显示为当前升序列
  const current = sort ?? defaultListSort(sortFields)
  const active = current.field === field
  const Icon = !active
    ? ChevronsUpDownIcon
    : current.desc
      ? ArrowDownIcon
      : ArrowUpIcon
  return (
    <TableHead
      className={className}
      aria-sort={!active ? "none" : current.desc ? "descending" : "ascending"}
    >
      {/* 左边距抵消按钮的内边距和边框（11px），表头文字与单元格文字左边缘对齐；上下边距让表头行保持 36px */}
      <Button
        variant="ghost"
        size="sm"
        className="-my-1.5 -ml-2.75 text-ui"
        onClick={() => onSortChange(nextListSort(sort, field, sortFields))}
      >
        {column.header}
        <Icon data-icon="inline-end" className={cn(!active && "color-muted")} />
      </Button>
    </TableHead>
  )
}

// 没有数据行时的内容放在可横向滚动的表格外：窄屏下按可见宽度居中、换行，
// 不会随表格的最小宽度被撑出屏幕；表头仍留在表格里。
export function DataTableEmpty({ children }: { children: ReactNode }) {
  return <div className="p-2 text-table">{children}</div>
}

export function DataTable<T>({
  caption,
  columns,
  result,
  getRowId,
  empty,
  onRetry,
  sort,
  sortFields,
  onSortChange,
}: {
  caption: string
  columns: readonly DataTableColumn<T>[]
  result: DataTableResult<T>
  getRowId: (row: T) => string
  empty: ReactNode
  onRetry?: () => void
  sort?: ListSort
  sortFields?: readonly string[]
  onSortChange?(sort: ListSort | undefined): void
}) {
  const { t } = useTranslation()
  if (result.state === "error" && !result.rows)
    return <RequestError error={result.error} onRetry={onRetry} />
  return (
    <div
      className="data-table max-w-full min-w-0 overflow-hidden"
      aria-busy={result.state === "loading"}
    >
      {result.state === "error" && (
        <RequestError error={result.error} onRetry={onRetry} />
      )}
      {result.state === "loading" && (
        <span role="status" className="sr-only">
          {t("common.loading")}
        </span>
      )}
      <Table>
        <TableCaption className="sr-only">{caption}</TableCaption>
        <TableHeader>
          <TableRow>
            {columns.map((column) => (
              <DataTableHead
                key={column.id}
                column={column}
                sort={sort}
                sortFields={sortFields}
                onSortChange={onSortChange}
              />
            ))}
          </TableRow>
        </TableHeader>
        <TableBody>
          {!result.rows
            ? Array.from({ length: 5 }, (_, index) => (
                <TableRow key={index} aria-hidden="true">
                  {columns.map((column) => (
                    <TableCell key={column.id} className="px-3 py-2">
                      <Skeleton className="h-4 w-24" />
                    </TableCell>
                  ))}
                </TableRow>
              ))
            : result.rows.map((row) => (
                <TableRow key={getRowId(row)}>
                  {columns.map((column) => (
                    <TableCell
                      key={column.id}
                      className={cn(
                        "px-3 py-2 text-table whitespace-nowrap",
                        column.className,
                        column.id === "actions" && "w-px text-right"
                      )}
                    >
                      {column.cell(row)}
                    </TableCell>
                  ))}
                </TableRow>
              ))}
        </TableBody>
      </Table>
      {result.rows?.length === 0 && <DataTableEmpty>{empty}</DataTableEmpty>}
    </div>
  )
}
