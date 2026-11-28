import type { ReactNode } from "react"
import { useTranslation } from "react-i18next"
import { Button } from "@/components/ui/button"
import {
  Empty,
  EmptyContent,
  EmptyDescription,
  EmptyHeader,
  EmptyTitle,
} from "@/components/ui/empty"

// 列表没有数据行时的统一空状态。
// filtered：用户设置了筛选条件（关键字、下拉筛选）；页面固定的过滤不算。
export function ListEmpty({
  filtered,
  title,
  description,
  action,
  noMatchTitle,
  onClearFilters,
}: {
  filtered: boolean
  title: string
  description?: ReactNode
  action?: ReactNode
  noMatchTitle: string
  onClearFilters(): void
}) {
  const { t } = useTranslation()
  return (
    <Empty data-empty-state={filtered ? "no-match" : "empty"}>
      <EmptyHeader>
        <EmptyTitle className="text-section">
          {filtered ? noMatchTitle : title}
        </EmptyTitle>
        {!filtered && description && (
          <EmptyDescription className="text-ui">{description}</EmptyDescription>
        )}
      </EmptyHeader>
      {filtered ? (
        <EmptyContent className="text-body">
          <Button variant="outline" onClick={onClearFilters}>
            {t("common.actions.clearFilters")}
          </Button>
        </EmptyContent>
      ) : (
        action && <EmptyContent className="text-body">{action}</EmptyContent>
      )}
    </Empty>
  )
}
