import { useState, type ComponentProps, type ReactNode } from "react"
import { Link, useLocation } from "react-router"
import { useTranslation } from "react-i18next"
import { ApiError } from "@/lib/api/request"
import type { DeleteDependent } from "@/lib/delete-impact"
import { RespCode } from "@/lib/pb/common"
import { parseLocalPath } from "@/lib/return-path"
import type { DeleteImpactState } from "@/lib/query/delete-impact"
import { updateOverflowTitle } from "@/lib/utils"
import { ConfigurationChangeDialog } from "./configuration-change-dialog"
import { RequestError } from "./request-error"

const dependentLabels = {
  gateway: "entities.gateway.name",
  connector: "entities.connector.name",
  service: "entities.service.name",
  visitor: "entities.visitor.name",
  worker: "entities.worker.name",
  wgInterface: "entities.interface.name",
  wgLink: "entities.connection.name",
  endpoint: "entities.endpoint.name",
} as const satisfies Record<DeleteDependent["kind"], string>

export function DeleteImpactDialog({
  open,
  title,
  description,
  changes = [],
  impact,
  pending,
  disabled = false,
  onDelete,
  onOpenChange,
}: {
  open: boolean
  title: ReactNode
  description: ReactNode // 删除后果
  changes?: ComponentProps<typeof ConfigurationChangeDialog>["changes"] // 被删掉的具体内容
  impact: DeleteImpactState
  pending: boolean // 删除请求进行中
  disabled?: boolean // 调用方自己的禁用条件，例如 !canMutate
  onDelete(): Promise<void> // reject 时错误显示在弹窗内
  onOpenChange(open: boolean): void
}) {
  const { t } = useTranslation()
  const location = useLocation()
  const [failure, setFailure] = useState<unknown>()
  // 弹窗打开或关闭时清空上一次的错误，关闭后才失败的请求也不会留到下次打开
  const [shownOpen, setShownOpen] = useState(open)
  if (shownOpen !== open) {
    setShownOpen(open)
    setFailure(undefined)
  }
  const mode = impact.impact?.mode ?? "free"
  const dependents = impact.impact?.dependents ?? []
  const total = impact.impact?.total ?? 0
  // 指向当前资源本页的链接沿用本页的 returnTo；带上本页地址的话，
  // 删除成功后会回到已删除资源的页面
  function dependentPath(to: string) {
    const current = new URLSearchParams(location.search)
    const target = parseLocalPath(to)
    const returnTo =
      target.pathname === location.pathname &&
      target.searchParams.get("id") === current.get("id")
        ? current.get("returnTo")
        : location.pathname + location.search
    return returnTo ? `${to}&returnTo=${encodeURIComponent(returnTo)}` : to
  }
  return (
    <ConfigurationChangeDialog
      open={open}
      title={title}
      description={
        <>
          {description}
          {mode !== "free" && (
            <span className="block">
              {t(
                mode === "blocked" ? "edit.deleteBlocked" : "edit.deleteCascade"
              )}
            </span>
          )}
        </>
      }
      changes={changes}
      preview={
        <>
          {dependents.length > 0 && (
            <ul className="flex flex-col gap-1 text-ui">
              {dependents.map((dependent, index) => (
                <li key={index} className="flex min-w-0 gap-1">
                  <span className="shrink-0 color-muted">
                    {t("runtimeGraph.entityLabel", {
                      type: t(dependentLabels[dependent.kind]),
                    })}
                  </span>
                  <Link
                    className="min-w-0 truncate text-link"
                    to={dependentPath(dependent.to)}
                    onMouseEnter={updateOverflowTitle}
                    onFocus={updateOverflowTitle}
                    onClick={(event) => {
                      // 删除进行中不离开，和弹窗本身的关闭限制一致
                      if (pending) event.preventDefault()
                      else onOpenChange(false)
                    }}
                  >
                    {dependent.name}
                  </Link>
                </li>
              ))}
              {total > dependents.length && (
                <li className="color-muted">
                  {t("edit.dependentsMore", { count: total })}
                </li>
              )}
            </ul>
          )}
          {!!impact.error && (
            <RequestError error={impact.error} onRetry={impact.refetch} />
          )}
          {failure !== undefined && <RequestError error={failure} />}
        </>
      }
      confirmLabel={t("common.actions.delete")}
      destructive
      pending={pending}
      loading={impact.isPending}
      blocked={disabled || mode === "blocked"}
      onOpenChange={onOpenChange}
      onConfirm={() => {
        setFailure(undefined)
        onDelete().catch((error: unknown) => {
          setFailure(error)
          // 预览和后端判断不一致：重新查询依赖
          if (
            error instanceof ApiError &&
            error.code === RespCode.HAS_DEPENDENTS
          )
            impact.refetch()
        })
      }}
    />
  )
}
