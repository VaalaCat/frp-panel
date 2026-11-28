import { useTranslation } from "react-i18next"
import type { AgentInfo } from "@/lib/pb/types_agent"
import { useDeleteImpact } from "@/lib/query/delete-impact"
import { DeleteImpactDialog } from "@/components/base/delete-impact-dialog"

// 列表行菜单和节点设置页的「删除节点」共用的确认弹窗
export function AgentDeleteDialog({
  agent,
  open,
  pending,
  disabled = false,
  onDelete,
  onOpenChange,
}: {
  agent: AgentInfo
  open: boolean
  pending: boolean
  disabled?: boolean
  onDelete(): Promise<void>
  onOpenChange(open: boolean): void
}) {
  const { t } = useTranslation()
  const impact = useDeleteImpact(
    open ? { kind: "agent", id: agent.agentId } : undefined
  )
  return (
    <DeleteImpactDialog
      open={open}
      title={t("agent.deleteTitle", { name: agent.name })}
      description={
        <>
          {agent.name} · {agent.agentId}
          <br />
          {t("agent.settings.deleteHint")}
        </>
      }
      impact={impact}
      pending={pending}
      disabled={disabled}
      onDelete={onDelete}
      onOpenChange={onOpenChange}
    />
  )
}
