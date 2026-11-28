import { useTranslation } from "react-i18next"
import { ConfigurationChangeDialog } from "@/components/base/configuration-change-dialog"
import { RequestError } from "@/components/base/request-error"

// 服务列表行菜单和服务详情页的「停用服务」共用的确认弹窗
export function ServiceStopDialog({
  name,
  open,
  error,
  pending,
  onConfirm,
  onOpenChange,
}: {
  name: string
  open: boolean
  error: unknown // 提交失败时显示在弹窗内
  pending: boolean
  onConfirm(): void
  onOpenChange(open: boolean): void
}) {
  const { t } = useTranslation()
  return (
    <ConfigurationChangeDialog
      open={open}
      title={t("service.stopTitle", { name })}
      description={t("service.stopHint")}
      changes={[]}
      preview={!!error && <RequestError error={error} />}
      confirmLabel={t("service.disable")}
      pending={pending}
      onOpenChange={onOpenChange}
      onConfirm={onConfirm}
    />
  )
}
