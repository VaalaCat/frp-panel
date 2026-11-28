import { useTranslation } from "react-i18next"
import type { FRPServerInfo } from "@/lib/pb/types_frp"
import { ConfigurationChangeDialog } from "@/components/base/configuration-change-dialog"
import { RequestError } from "@/components/base/request-error"

// 网关列表行菜单和网关设置页的「停用网关」共用的确认弹窗
export function FRPServerStopDialog({
  server,
  open,
  error,
  pending,
  blocked = false,
  onConfirm,
  onOpenChange,
}: {
  server: FRPServerInfo
  open: boolean
  error: unknown // 提交失败时显示在弹窗内
  pending: boolean
  blocked?: boolean
  onConfirm(): void
  onOpenChange(open: boolean): void
}) {
  const { t } = useTranslation()
  return (
    <ConfigurationChangeDialog
      open={open}
      title={t("ingress.stopTitle", { name: server.name })}
      description={t("ingress.stopHint")}
      changes={[]}
      preview={!!error && <RequestError error={error} />}
      confirmLabel={t("service.disable")}
      pending={pending}
      blocked={blocked}
      onOpenChange={onOpenChange}
      onConfirm={onConfirm}
    />
  )
}
