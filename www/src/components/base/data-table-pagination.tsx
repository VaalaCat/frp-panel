import { ChevronLeftIcon, ChevronRightIcon } from "lucide-react"
import { useTranslation } from "react-i18next"
import { Button } from "@/components/ui/button"
import {
  Pagination,
  PaginationContent,
  PaginationItem,
} from "@/components/ui/pagination"
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { formatNumber } from "@/i18n"
import type { Locale } from "@/i18n"
import { getListPageCount } from "@/lib/list-query"
import type { ListQuery } from "@/lib/list-query"

const pageSizes = [10, 20, 50, 100] as const
export function DataTablePagination({
  total,
  page,
  pageSize,
  disabled,
  onPageChange,
  onPageSizeChange,
}: {
  total: bigint
  page: number
  pageSize: ListQuery["pageSize"]
  disabled?: boolean
  onPageChange: (page: number) => void
  onPageSizeChange: (size: ListQuery["pageSize"]) => void
}) {
  const { t, i18n } = useTranslation()
  const language = i18n.resolvedLanguage as Locale
  const pages = getListPageCount(total, pageSize)
  return (
    <div className="flex flex-wrap items-center justify-between gap-4">
      <span className="text-ui color-muted">
        {t("common.pagination.total", { total: formatNumber(total, language) })}
      </span>
      <div className="flex flex-wrap items-center gap-2">
        <Select
          items={pageSizes.map((value) => ({
            value,
            label: formatNumber(value, language),
          }))}
          value={pageSize}
          readOnly={disabled}
          onValueChange={(value) => {
            if (value !== null) onPageSizeChange(value)
          }}
        >
          <SelectTrigger
            aria-label={t("common.pagination.pageSize")}
            aria-disabled={disabled}
          >
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectGroup>
              {pageSizes.map((size) => (
                <SelectItem key={size} value={size}>
                  {formatNumber(size, language)}
                </SelectItem>
              ))}
            </SelectGroup>
          </SelectContent>
        </Select>
        <span className="text-ui color-muted">
          {t("common.pagination.page", {
            page: formatNumber(page, language),
            pages: formatNumber(pages, language),
          })}
        </span>
        <Pagination
          className="mx-0 w-auto"
          aria-label={t("common.pagination.label")}
        >
          <PaginationContent className="gap-2">
            <PaginationItem>
              <Button
                variant="outline"
                size="icon"
                aria-label={t("common.pagination.previous")}
                disabled={disabled || page <= 1}
                focusableWhenDisabled={disabled}
                onClick={() => onPageChange(page - 1)}
              >
                <ChevronLeftIcon />
              </Button>
            </PaginationItem>
            <PaginationItem>
              <Button
                variant="outline"
                size="icon"
                aria-label={t("common.pagination.next")}
                disabled={
                  disabled || BigInt(page) >= pages || page >= 2147483647
                }
                focusableWhenDisabled={disabled}
                onClick={() => onPageChange(page + 1)}
              >
                <ChevronRightIcon />
              </Button>
            </PaginationItem>
          </PaginationContent>
        </Pagination>
      </div>
    </div>
  )
}
