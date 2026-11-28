import { useState } from "react"
import { useTranslation } from "react-i18next"
import type { AgentInfo } from "@/lib/pb/types_agent"
import { AgentDesiredState } from "@/lib/pb/types_agent"
import { Button } from "@/components/ui/button"
import {
  Field,
  FieldGroup,
  FieldLabel,
  FieldDescription,
} from "@/components/ui/field"
import { DangerZone } from "@/components/base/danger-zone"
import { RequestError } from "@/components/base/request-error"
import { useMountedRef } from "@/hooks/use-mounted-ref"
import { notifyFailure, notifySuccess } from "@/lib/notify"
import { AgentDeleteDialog } from "./agent-delete"
import { AgentStopDialog } from "./agent-stop-dialog"

type AgentMutationAction = "start" | "stop" | "delete"
export function AgentSettings({
  agent,
  pending,
  canMutate,
  blockedReason,
  onMutation,
}: {
  agent: AgentInfo
  pending: boolean
  canMutate: boolean
  blockedReason?: string // canMutate 为 false 的原因，显示在危险操作的说明下
  onMutation: (action: AgentMutationAction) => Promise<void>
}) {
  const { t } = useTranslation()
  const mounted = useMountedRef()
  const [stopping, setStopping] = useState(false)
  const [deleting, setDeleting] = useState(false)
  const [error, setError] = useState<unknown>()
  // 启用直接生效，停用先确认；停用的失败留在弹窗里，启用的失败显示在页面上
  async function change(action: "start" | "stop") {
    if (pending || !canMutate) return
    setError(undefined)
    try {
      await onMutation(action)
      // 节点业务由节点同步后才真正启停，启用和停用都提示
      notifySuccess(
        t(action === "start" ? "edit.enabled" : "edit.disabled", {
          name: agent.name,
        }),
        t("agent.settings.syncPending")
      )
      setStopping(false)
    } catch (failure) {
      if (mounted.current) setError(failure)
      else notifyFailure(failure, t)
    }
  }
  return (
    <div className="flex min-w-0 flex-col gap-4">
      <FieldGroup>
        <Field>
          <FieldLabel className="text-ui">
            {t("agent.settings.control")}
          </FieldLabel>
          <FieldDescription className="text-ui">
            {t("agent.settings.controlHint")}
          </FieldDescription>
          <div className="flex flex-wrap gap-2">
            <Button
              variant="outline"
              focusableWhenDisabled
              disabled={
                pending ||
                !canMutate ||
                agent.desiredState === AgentDesiredState.RUNNING
              }
              onClick={() => void change("start")}
            >
              {t("agent.settings.start")}
            </Button>
            <Button
              variant="outline"
              focusableWhenDisabled
              disabled={
                pending ||
                !canMutate ||
                agent.desiredState === AgentDesiredState.STOPPED
              }
              onClick={() => {
                setError(undefined)
                setStopping(true)
              }}
            >
              {t("agent.settings.stop")}
            </Button>
          </div>
        </Field>
      </FieldGroup>
      {!!error && !stopping && <RequestError error={error} />}
      <DangerZone
        description={t("agent.settings.deleteHint")}
        actionLabel={t("agent.settings.delete")}
        disabled={pending || !canMutate}
        disabledReason={blockedReason}
        onAction={() => setDeleting(true)}
      />
      <AgentStopDialog
        agent={agent}
        open={stopping}
        error={error}
        pending={pending}
        blocked={!canMutate}
        onOpenChange={setStopping}
        onConfirm={() => void change("stop")}
      />
      <AgentDeleteDialog
        agent={agent}
        open={deleting}
        pending={pending}
        disabled={!canMutate}
        onDelete={async () => {
          await onMutation("delete")
          setDeleting(false)
        }}
        onOpenChange={setDeleting}
      />
    </div>
  )
}
