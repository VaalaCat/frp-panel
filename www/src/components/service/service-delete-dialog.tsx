import { useTranslation } from "react-i18next"
import type { FRPClientInfo } from "@/lib/pb/types_frp"
import { useDeleteImpact } from "@/lib/query/delete-impact"
import { DeleteImpactDialog } from "@/components/base/delete-impact-dialog"
import { serviceDeleteDescription } from "./service-delete"

// 服务列表行菜单和服务设置页的「删除服务」共用的确认弹窗
export function ServiceDeleteDialog({
  name,
  client,
  open,
  pending,
  disabled = false,
  onDelete,
  onOpenChange,
}: {
  name: string
  client: FRPClientInfo // 所属连接器
  open: boolean
  pending: boolean
  disabled?: boolean
  onDelete(): Promise<void>
  onOpenChange(open: boolean): void
}) {
  const { t } = useTranslation()
  const impact = useDeleteImpact(open ? { kind: "service", client } : undefined)
  return (
    <DeleteImpactDialog
      open={open}
      title={t("service.deleteTitle", { name })}
      description={serviceDeleteDescription(t, impact.reclaimedConnector)}
      impact={impact}
      pending={pending}
      disabled={disabled}
      onDelete={onDelete}
      onOpenChange={onOpenChange}
    />
  )
}
