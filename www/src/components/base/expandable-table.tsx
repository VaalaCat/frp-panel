import {
  Fragment,
  useEffect,
  useId,
  useRef,
  useState,
  type ReactNode,
} from "react"
import { useTranslation } from "react-i18next"
import { ChevronRightIcon } from "lucide-react"
import { DataTableEmpty, DataTableHead } from "@/components/base/data-table"
import type { DataTableColumn } from "@/components/base/data-table"
import type { ListSort } from "@/lib/pb/common"
import {
  Table,
  TableHeader,
  TableBody,
  TableRow,
  TableHead,
  TableCell,
  TableCaption,
} from "@/components/ui/table"
import { Button } from "@/components/ui/button"
import { cn } from "@/lib/utils"

export function ExpandableTable<T>({
  caption,
  columns,
  rows,
  getRowId,
  getRowGroup,
  sharedColumns = [],
  rowLabel,
  renderDetails,
  empty,
  sort,
  sortFields,
  onSortChange,
}: {
  caption: string
  columns: readonly DataTableColumn<T>[]
  rows: readonly T[]
  getRowId(row: T): string
  getRowGroup?(row: T): readonly T[]
  sharedColumns?: readonly string[]
  rowLabel(row: T): string
  renderDetails(row: T): ReactNode
  empty: ReactNode
  sort?: ListSort
  sortFields?: readonly string[]
  onSortChange?(sort: ListSort | undefined): void
}) {
  const { t } = useTranslation()
  const id = useId()
  const [expanded, setExpanded] = useState(new Map<string, number>())
  const frame = useRef<HTMLDivElement>(null)
  const [width, setWidth] = useState(0)
  useEffect(() => {
    const observer = new ResizeObserver(([entry]) =>
      setWidth(entry.contentRect.width)
    )
    observer.observe(frame.current!)
    return () => observer.disconnect()
  }, [])
  const toggle = (key: string, index?: number) =>
    setExpanded((before) => {
      const next = new Map(before)
      if (next.has(key) && (index === undefined || next.get(key) === index))
        next.delete(key)
      else next.set(key, index ?? 0)
      return next
    })
  return (
    <div ref={frame} className="max-w-full min-w-0 overflow-hidden">
      <Table>
        <TableCaption className="sr-only">{caption}</TableCaption>
        <TableHeader>
          <TableRow>
            <TableHead className="w-px">
              <span className="sr-only">{t("common.expandDetails")}</span>
            </TableHead>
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
          {rows.map((row) => {
            const key = getRowId(row)
            const open = expanded.has(key)
            const group = getRowGroup?.(row) ?? [row]
            const selected = expanded.get(key) ?? 0
            const region = `${id}-${key}`
            return (
              <Fragment key={key}>
                {group.map((observation, index) => (
                  <TableRow
                    key={index}
                    className={cn(
                      "data-table cursor-pointer focus-visible:outline-1 focus-visible:-outline-offset-1 focus-visible:outline-ring",
                      open && selected === index && "bg-muted/40"
                    )}
                    data-expanded={open}
                    tabIndex={getRowGroup ? 0 : undefined}
                    aria-label={getRowGroup ? rowLabel(observation) : undefined}
                    onKeyDown={(event) => {
                      if (
                        event.target === event.currentTarget &&
                        (event.key === "Enter" || event.key === " ")
                      ) {
                        event.preventDefault()
                        toggle(key, index)
                      }
                    }}
                    onClick={(event) => {
                      if (
                        !(event.target as HTMLElement).closest(
                          "a,button,input,[data-slot=tooltip-trigger]"
                        )
                      )
                        toggle(key, index)
                    }}
                  >
                    {index === 0 && (
                      <TableCell
                        rowSpan={group.length}
                        className="w-px px-3 py-2 align-top"
                      >
                        <Button
                          variant="ghost"
                          size="icon-sm"
                          aria-label={`${t(open ? "common.actions.collapse" : "common.actions.expand")}${rowLabel(row)}`}
                          aria-expanded={open}
                          aria-controls={open ? region : undefined}
                          onClick={() => toggle(key)}
                        >
                          <ChevronRightIcon
                            className={cn(open && "rotate-90")}
                          />
                        </Button>
                      </TableCell>
                    )}
                    {columns.map((column) =>
                      sharedColumns.includes(column.id) && index > 0 ? null : (
                        <TableCell
                          key={column.id}
                          rowSpan={
                            sharedColumns.includes(column.id)
                              ? group.length
                              : undefined
                          }
                          className={cn(
                            "px-3 py-2 text-table whitespace-nowrap",
                            sharedColumns.includes(column.id) && "align-top",
                            column.className,
                            column.id === "actions" && "w-px text-right"
                          )}
                        >
                          {column.cell(observation)}
                        </TableCell>
                      )
                    )}
                  </TableRow>
                ))}
                {open && (
                  <TableRow className="bg-muted/20">
                    <TableCell
                      colSpan={columns.length + 1}
                      className="p-3 whitespace-normal"
                    >
                      <div
                        id={region}
                        role="region"
                        aria-label={rowLabel(group[selected] ?? row)}
                        className="sticky left-3 flex min-w-0 flex-col gap-3 text-table"
                        style={{ width: Math.max(0, width - 24) }}
                      >
                        {renderDetails(group[selected] ?? row)}
                      </div>
                    </TableCell>
                  </TableRow>
                )}
              </Fragment>
            )
          })}
        </TableBody>
      </Table>
      {!rows.length && <DataTableEmpty>{empty}</DataTableEmpty>}
    </div>
  )
}
