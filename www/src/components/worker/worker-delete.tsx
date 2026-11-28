import { useTranslation } from "react-i18next"
import type { Worker } from "@/lib/pb/common"
import { useDeleteImpact } from "@/lib/query/delete-impact"
import { DeleteImpactDialog } from "@/components/base/delete-impact-dialog"

// 列表行菜单和 Worker 设置页的「删除 Worker」共用的确认弹窗
export function WorkerDeleteDialog({
  worker,
  open,
  pending,
  onDelete,
  onOpenChange,
}: {
  worker: Worker
  open: boolean
  pending: boolean
  onDelete(): Promise<void>
  onOpenChange(open: boolean): void
}) {
  const { t } = useTranslation()
  const impact = useDeleteImpact(
    open ? { kind: "worker", id: worker.workerId! } : undefined
  )
  return (
    <DeleteImpactDialog
      open={open}
      title={t("worker.deleteTitle", { name: worker.name })}
      description={
        <>
          {t("worker.deleteConfirm", { count: worker.agentIds.length })}
          {/* 影响还没查到时不写数量，免得把加载中或失败显示成 0；没有已发布服务时也不写 */}
          {!!impact.impact?.total && (
            <span className="block">
              {t("worker.deleteConfirmServices", {
                count: impact.impact.total,
              })}
            </span>
          )}
        </>
      }
      impact={impact}
      pending={pending}
      onDelete={onDelete}
      onOpenChange={onOpenChange}
    />
  )
}
