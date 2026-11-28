import type { ReactNode } from "react"
import type { LucideIcon } from "lucide-react"
import { Link } from "react-router"
import { useTranslation } from "react-i18next"
import { isNotFoundError } from "@/lib/api/request"
import type { ReturnTarget } from "@/lib/return-path"
import { PageLayout } from "@/components/base/page-layout"
import { RequestError } from "@/components/base/request-error"
import { Button } from "@/components/ui/button"
import {
  Empty,
  EmptyContent,
  EmptyDescription,
  EmptyHeader,
  EmptyTitle,
} from "@/components/ui/empty"
import { Skeleton } from "@/components/ui/skeleton"

// 详情页在数据到达前的统一状态，按顺序判断：缺 ID、已有数据、资源不存在、其他错误、加载中。
// 已有数据时即使后台刷新失败也继续渲染数据，草稿不丢；刷新失败由页面自己在顶部显示。
export function DetailPageState<T>({
  id,
  title,
  icon,
  entity,
  back,
  missingIdText,
  query,
  children,
}: {
  id: string
  title: string
  icon?: LucideIcon
  entity: string
  back: ReturnTarget
  missingIdText: string
  query: { data?: T; error: unknown; refetch(): void }
  children(data: T): ReactNode
}) {
  const { t } = useTranslation()
  if (id && query.data !== undefined) return children(query.data)
  const state = !id
    ? "missing-id"
    : isNotFoundError(query.error)
      ? "not-found"
      : query.error
        ? "error"
        : "loading"
  return (
    <PageLayout
      title={title}
      icon={icon}
      // 找不到时页内的返回入口只留 Empty 里的按钮，面包屑仍指向同一个来源页。
      back={state === "not-found" ? undefined : back}
      parent={
        state === "not-found"
          ? { label: t(back.crumbKey), to: back.to }
          : undefined
      }
    >
      <div data-detail-state={state}>
        {state === "missing-id" ? (
          <p className="text-body">{missingIdText}</p>
        ) : state === "not-found" ? (
          <Empty>
            <EmptyHeader>
              <EmptyTitle className="text-section">
                {t("common.notFound.title", { entity })}
              </EmptyTitle>
              <EmptyDescription className="text-ui">
                {t("common.notFound.description")}
              </EmptyDescription>
            </EmptyHeader>
            <EmptyContent className="text-body">
              <Button
                nativeButton={false}
                variant="outline"
                render={<Link to={back.to} />}
              >
                {t(back.backKey)}
              </Button>
            </EmptyContent>
          </Empty>
        ) : state === "error" ? (
          <RequestError
            error={query.error}
            onRetry={() => void query.refetch()}
          />
        ) : (
          <Skeleton className="h-28 w-full" />
        )}
      </div>
    </PageLayout>
  )
}
