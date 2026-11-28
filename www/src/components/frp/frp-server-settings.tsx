import { useState, useEffect } from "react"
import { useTranslation } from "react-i18next"
import type { FRPServerInfo } from "@/lib/pb/types_frp"
import { FRPDesiredState } from "@/lib/pb/types_frp"
import { UpdateFRPServerRequest } from "@/lib/pb/api_frp"
import { FormInput } from "@/components/base/form-input"
import { AgentCombobox } from "@/components/agent/agent-combobox"
import { RequestError } from "@/components/base/request-error"
import { Button } from "@/components/ui/button"
import { FieldGroup, Field, FieldLabel } from "@/components/ui/field"
import { useQuery } from "@tanstack/react-query"
import { agentNameOptions } from "@/lib/query/agent"
import { ConfigurationChangeDialog } from "@/components/base/configuration-change-dialog"
import { DangerZone } from "@/components/base/danger-zone"
import { PageActions } from "@/components/base/page-layout"
import { useDraftBaseline } from "@/hooks/use-draft-baseline"
import { FRPServerDeleteDialog } from "./frp-server-delete"
import { FRPServerStopDialog } from "./frp-server-stop-dialog"
import type { DraftBaselineRules } from "@/lib/draft-baseline"

type SettingsDraft = { name: string; agentId: string }

const settingsRules: DraftBaselineRules<FRPServerInfo, SettingsDraft> = {
  readDraft: (s) => ({ name: s.name, agentId: s.agentId ?? "" }),
  isSameSaved: (a, b) => a.version === b.version,
  isSameDraft: (a, b) =>
    a.name.trim() === b.name.trim() && a.agentId === b.agentId,
}

export function FRPServerSettings({
  server,
  active,
  refreshEpoch,
  pending,
  canMutate,
  blockedReason,
  onUpdate,
  onDelete,
  onDirtyChange,
}: {
  server: FRPServerInfo
  active: boolean
  refreshEpoch: number
  pending: boolean
  canMutate: boolean
  blockedReason?: string // canMutate 为 false 的原因，显示在危险操作的说明下
  onUpdate: (request: UpdateFRPServerRequest) => Promise<FRPServerInfo>
  onDirtyChange: (dirty: boolean) => void
  onDelete: () => Promise<void>
}) {
  const { t } = useTranslation()
  const edit = useDraftBaseline({
    saved: server,
    pending,
    rules: settingsRules,
  })
  const { name, agentId } = edit.draft
  const [confirmation, setConfirmation] = useState<"stop" | "delete" | "bind">()
  const [error, setError] = useState<unknown>()
  const nameChanged = name.trim() !== edit.baseline.name
  const nodeChanged = agentId !== (edit.baseline.agentId ?? "")
  const valid =
    Array.from(name.trim()).length > 0 &&
    Array.from(name.trim()).length <= 255 &&
    (!nodeChanged || !!agentId)
  const settingsPatch = {
    ...(nameChanged ? { name: name.trim() } : {}),
    ...(nodeChanged ? { agentId } : {}),
  }
  const beforeNode = useQuery({
    ...agentNameOptions(edit.baseline.agentId ?? ""),
    enabled: !!edit.baseline.agentId,
  })
  const afterNode = useQuery({
    ...agentNameOptions(agentId),
    enabled: !!agentId,
  })
  const [readEpoch, setReadEpoch] = useState(refreshEpoch)
  if (readEpoch !== refreshEpoch) {
    setReadEpoch(refreshEpoch)
    setError(undefined)
  }
  useEffect(() => {
    onDirtyChange(edit.dirty)
  }, [edit.dirty, onDirtyChange])
  const disabled = pending || !canMutate
  async function update(fields: {
    name?: string
    agentId?: string
    desiredState?: FRPDesiredState
  }) {
    setError(undefined)
    try {
      const updated = await onUpdate(
        UpdateFRPServerRequest.create({
          frpServerId: server.frpServerId,
          expectedVersion:
            fields.desiredState === undefined
              ? edit.baseline.version
              : server.version,
          ...fields,
        })
      )
      edit.commit(updated)
      setConfirmation(undefined)
    } catch (failure) {
      setError(failure)
    }
  }
  async function confirm() {
    if (disabled) return
    if (confirmation === "bind") await update(settingsPatch)
    else if (confirmation === "stop")
      await update({ desiredState: FRPDesiredState.FRP_DESIRED_STATE_STOPPED })
  }
  return (
    <div className="flex w-full min-w-0 flex-col gap-4">
      {edit.stale && (
        <p role="status" className="text-ui color-warning">
          {t("edit.savedChanged")}
        </p>
      )}
      <FieldGroup>
        <form
          id="ingress-settings"
          className="flex flex-col gap-2"
          onSubmit={(event) => {
            event.preventDefault()
            if (disabled || !edit.dirty || !valid) return
            setError(undefined)
            if (nodeChanged) setConfirmation("bind")
            else void update(settingsPatch)
          }}
        >
          <FormInput
            id="ingress-settings-name"
            label={t("ingress.fields.name")}
            value={name}
            required
            disabled={disabled}
            onChange={(event) =>
              edit.setDraft({ ...edit.draft, name: event.target.value })
            }
          />
        </form>
        {server.agentId && (
          <>
            <AgentCombobox
              value={agentId}
              onChange={(next) =>
                edit.setDraft({ ...edit.draft, agentId: next })
              }
              disabled={disabled}
            />
            <Field>
              <FieldLabel className="text-ui">
                {t("agent.columns.desiredState")}
              </FieldLabel>
              <div className="flex gap-2">
                <Button
                  variant="outline"
                  disabled={
                    disabled ||
                    edit.dirty ||
                    server.desiredState ===
                      FRPDesiredState.FRP_DESIRED_STATE_RUNNING
                  }
                  onClick={() => {
                    void update({
                      desiredState: FRPDesiredState.FRP_DESIRED_STATE_RUNNING,
                    })
                  }}
                >
                  {t("ingress.start")}
                </Button>
                <Button
                  variant="outline"
                  disabled={
                    disabled ||
                    edit.dirty ||
                    server.desiredState ===
                      FRPDesiredState.FRP_DESIRED_STATE_STOPPED
                  }
                  onClick={() => {
                    setError(undefined)
                    setConfirmation("stop")
                  }}
                >
                  {t("ingress.stop")}
                </Button>
              </div>
            </Field>
          </>
        )}
      </FieldGroup>
      {edit.dirty && (
        <p role="status" className="text-ui color-warning">
          {t("edit.unsent")}
        </p>
      )}
      {active && (
        <PageActions>
          <Button
            variant="outline"
            disabled={pending || !edit.dirty}
            onClick={() => {
              edit.revert()
              setError(undefined)
              setConfirmation(undefined)
            }}
          >
            {t("ingress.revert")}
          </Button>
          <Button
            type="submit"
            form="ingress-settings"
            disabled={disabled || !edit.dirty || !valid || edit.stale}
          >
            {t("ingress.apply")}
          </Button>
        </PageActions>
      )}
      {!!error && !confirmation && <RequestError error={error} />}
      <DangerZone
        description={t(
          server.agentId
            ? "ingress.deleteNodeHint"
            : "ingress.deleteExternalHint"
        )}
        actionLabel={t("common.actions.delete")}
        disabled={disabled || edit.dirty}
        disabledReason={edit.dirty ? t("ingress.dirtyActions") : blockedReason}
        onAction={() => {
          setError(undefined)
          setConfirmation("delete")
        }}
      />
      <ConfigurationChangeDialog
        open={confirmation === "bind"}
        onOpenChange={(open) => {
          if (!open) setConfirmation(undefined)
        }}
        title={t("ingress.change", { name: server.name })}
        description={t("ingress.rebindHint")}
        changes={[
          ...(nameChanged
            ? [
                {
                  label: t("ingress.fields.name"),
                  before: edit.baseline.name,
                  after: name.trim(),
                },
              ]
            : []),
          {
            label: t("ingress.node"),
            before: beforeNode.data?.name ?? edit.baseline.agentId,
            after: afterNode.data?.name ?? agentId,
          },
        ]}
        preview={!!error && <RequestError error={error} />}
        confirmLabel={t("ingress.confirm")}
        pending={pending}
        onConfirm={() => {
          void confirm()
        }}
      />
      <FRPServerStopDialog
        server={server}
        open={confirmation === "stop"}
        error={error}
        pending={pending}
        blocked={!canMutate}
        onOpenChange={(open) => {
          if (!open) setConfirmation(undefined)
        }}
        onConfirm={() => {
          void confirm()
        }}
      />
      <FRPServerDeleteDialog
        server={server}
        open={confirmation === "delete"}
        pending={pending}
        disabled={!canMutate}
        onDelete={async () => {
          await onDelete()
          setConfirmation(undefined)
        }}
        onOpenChange={(open) => {
          if (!open) setConfirmation(undefined)
        }}
      />
    </div>
  )
}
