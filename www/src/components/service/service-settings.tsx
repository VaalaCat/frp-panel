import { useEffect, useState } from "react"
import { useTranslation } from "react-i18next"
import type { GetFRPClientProxyResponse } from "@/lib/pb/api_frp"
import { isSameServiceSnapshot } from "@/lib/service-config"
import type { ServiceDraft } from "@/lib/service-config"
import { CodeBlock } from "@/components/base/code-block"
import { FormInput } from "@/components/base/form-input"
import { RequestError } from "@/components/base/request-error"
import { Button } from "@/components/ui/button"
import { ConfigurationChangeDialog } from "@/components/base/configuration-change-dialog"
import { DangerZone } from "@/components/base/danger-zone"
import { ServiceDeleteDialog } from "./service-delete-dialog"
import { PageActions } from "@/components/base/page-layout"
import { useDraftBaseline } from "@/hooks/use-draft-baseline"
import type { DraftBaselineRules } from "@/lib/draft-baseline"

const nameRules: DraftBaselineRules<GetFRPClientProxyResponse, string> = {
  readDraft: (r) => r.proxy!.name,
  isSameSaved: isSameServiceSnapshot,
  isSameDraft: (a, b) => a.trim() === b.trim(),
}

export function ServiceSettings({
  response,
  active,
  pending,
  canMutate,
  blockedReason,
  onPreviewName,
  onRename,
  onDelete,
  onDirtyChange,
}: {
  response: GetFRPClientProxyResponse
  active: boolean
  pending: boolean
  canMutate: boolean
  blockedReason?: string // canMutate 为 false 的原因，显示在危险操作的说明下
  onRename: (
    baseline: GetFRPClientProxyResponse,
    draft: ServiceDraft
  ) => Promise<GetFRPClientProxyResponse | undefined>
  onPreviewName: (
    read: GetFRPClientProxyResponse,
    name: string
  ) => Promise<ServiceDraft | undefined>
  onDelete: (read: GetFRPClientProxyResponse) => Promise<void>
  onDirtyChange: (dirty: boolean) => void
}) {
  const { t } = useTranslation()
  const edit = useDraftBaseline({
    saved: response,
    pending,
    rules: nameRules,
  })
  const [confirmation, setConfirmation] = useState<GetFRPClientProxyResponse>()
  const [candidate, setCandidate] = useState<{
    read: GetFRPClientProxyResponse
    draft: ServiceDraft
  }>()
  const [error, setError] = useState<unknown>()
  const [renameError, setRenameError] = useState<unknown>()
  useEffect(() => onDirtyChange(edit.dirty), [edit.dirty, onDirtyChange])
  return (
    <div className="flex w-full min-w-0 flex-col gap-4">
      {edit.stale && (
        <p role="status" className="text-ui color-warning">
          {t("edit.savedChanged")}
        </p>
      )}
      <form
        id="service-settings"
        className="flex flex-col gap-4"
        onSubmit={(event) => {
          event.preventDefault()
          setError(undefined)
          void onPreviewName(edit.baseline, edit.draft.trim())
            .then((draft) => {
              if (draft) setCandidate({ read: edit.baseline, draft })
            })
            .catch(setError)
        }}
      >
        <FormInput
          id="service-settings-name"
          label={t("service.name")}
          value={edit.draft}
          required
          disabled={pending || !canMutate}
          onChange={(event) => edit.setDraft(event.target.value)}
        />
        {active && (
          <PageActions>
            <Button
              type="button"
              variant="outline"
              disabled={pending || !edit.dirty}
              onClick={() => {
                edit.revert()
                setError(undefined)
              }}
            >
              {t("ingress.revert")}
            </Button>
            <Button
              type="submit"
              form="service-settings"
              disabled={
                pending ||
                !canMutate ||
                !edit.dirty ||
                !edit.draft.trim() ||
                edit.stale
              }
            >
              {t("ingress.apply")}
            </Button>
          </PageActions>
        )}
      </form>
      {edit.dirty && (
        <p role="status" className="text-ui color-warning">
          {t("edit.unsent")}
        </p>
      )}
      <ConfigurationChangeDialog
        open={!!candidate}
        onOpenChange={(open) => {
          if (!open) {
            setCandidate(undefined)
            setRenameError(undefined)
          }
        }}
        title={t("service.renameTitle", {
          name: (candidate?.read ?? response).proxy!.name,
        })}
        changes={
          candidate
            ? [
                {
                  label: t("service.name"),
                  before: candidate.read.proxy!.name,
                  after: edit.draft.trim(),
                },
              ]
            : []
        }
        preview={
          candidate && (
            <>
              {!!renameError && <RequestError error={renameError} />}
              <CodeBlock
                value={candidate.draft.rawConfig}
                label={t("configuration.after")}
                copyLabel={t("common.actions.copy")}
              />
            </>
          )
        }
        confirmLabel={t("ingress.update")}
        pending={pending}
        onConfirm={() => {
          if (!candidate) return
          setError(undefined)
          setRenameError(undefined)
          void onRename(candidate.read, candidate.draft)
            .then((updated) => {
              if (updated) {
                edit.commit(updated)
                setCandidate(undefined)
              }
            })
            .catch(setRenameError)
        }}
      />
      {!!error && <RequestError error={error} />}
      <DangerZone
        description={t("service.deleteHint")}
        actionLabel={t("common.actions.delete")}
        disabled={pending || !canMutate || edit.dirty}
        disabledReason={edit.dirty ? t("ingress.dirtyActions") : blockedReason}
        onAction={() => setConfirmation(response)}
      />
      <ServiceDeleteDialog
        open={!!confirmation}
        onOpenChange={(open) => {
          if (!open) setConfirmation(undefined)
        }}
        name={(confirmation ?? response).proxy!.name}
        client={(confirmation ?? response).client!}
        pending={pending}
        onDelete={async () => {
          await onDelete(confirmation!)
          setConfirmation(undefined)
        }}
      />
    </div>
  )
}
