import type { ReactNode } from "react"
import { useTranslation } from "react-i18next"
import { Button } from "@/components/ui/button"
import { ConfigurationLayout } from "./configuration-layout"

// 设置页签的最后一节：说明写后果，按钮触发删除确认
export function DangerZone({
  description,
  actionLabel,
  disabled = false,
  disabledReason,
  onAction,
}: {
  description: ReactNode // 操作的后果
  actionLabel: string
  disabled?: boolean
  disabledReason?: string // 禁用时显示在说明下方
  onAction(): void
}) {
  const { t } = useTranslation()
  return (
    <div data-danger-zone className="min-w-0">
      <ConfigurationLayout
        title={t("common.dangerZone")}
        actions={
          <Button
            variant="outline"
            className="color-destructive hover:enabled:color-destructive"
            disabled={disabled}
            onClick={onAction}
          >
            {actionLabel}
          </Button>
        }
      >
        <p className="text-ui">{description}</p>
        {disabled && disabledReason && (
          <p role="status" className="text-ui color-warning">
            {disabledReason}
          </p>
        )}
      </ConfigurationLayout>
    </div>
  )
}
