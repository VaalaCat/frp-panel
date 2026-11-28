import { useTranslation } from "react-i18next"
import type { FRPServerInfo } from "@/lib/pb/types_frp"
import { useDeleteImpact } from "@/lib/query/delete-impact"
import { DeleteImpactDialog } from "@/components/base/delete-impact-dialog"

// 网关列表行菜单和网关设置页的「删除网关」共用的确认弹窗
export function FRPServerDeleteDialog({
  server,
  open,
  pending,
  disabled = false,
  onDelete,
  onOpenChange,
}: {
  server: FRPServerInfo
  open: boolean
  pending: boolean
  disabled?: boolean
  onDelete(): Promise<void>
  onOpenChange(open: boolean): void
}) {
  const { t } = useTranslation()
  const impact = useDeleteImpact(
    open ? { kind: "gateway", id: server.frpServerId } : undefined
  )
  return (
    <DeleteImpactDialog
      open={open}
      title={t("ingress.deleteTitle", { name: server.name })}
      description={t(
        server.agentId ? "ingress.deleteNodeHint" : "ingress.deleteExternalHint"
      )}
      impact={impact}
      pending={pending}
      disabled={disabled}
      onDelete={onDelete}
      onOpenChange={onOpenChange}
    />
  )
}
