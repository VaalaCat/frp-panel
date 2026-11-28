import { useTranslation } from "react-i18next"
import type { AgentInfo } from "@/lib/pb/types_agent"
import { ConfigurationChangeDialog } from "@/components/base/configuration-change-dialog"
import { RequestError } from "@/components/base/request-error"

// 列表行菜单和节点设置页的「停用节点业务」共用的确认弹窗
export function AgentStopDialog({
  agent,
  open,
  error,
  pending,
  blocked,
  onConfirm,
  onOpenChange,
}: {
  agent: AgentInfo
  open: boolean
  error: unknown // 提交失败时显示在弹窗内
  pending: boolean
  blocked: boolean
  onConfirm(): void
  onOpenChange(open: boolean): void
}) {
  const { t } = useTranslation()
  return (
    <ConfigurationChangeDialog
      open={open}
      title={t("agent.stopTitle", { name: agent.name })}
      description={
        <>
          {agent.name} · {agent.agentId}
          <br />
          {t("agent.settings.stopHint")}
        </>
      }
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
