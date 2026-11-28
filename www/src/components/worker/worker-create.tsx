import { useEffect, useState } from "react"
import { Link, useNavigate, useSearchParams } from "react-router"
import { useStore } from "@nanostores/react"
import { useTranslation } from "react-i18next"
import { notifySuccess } from "@/lib/notify"
import { useMutation, useQueryClient } from "@tanstack/react-query"
import { PlusIcon } from "lucide-react"
import { $session, isSessionCurrent } from "@/lib/api/session"
import { ApiError } from "@/lib/api/request"
import { Worker } from "@/lib/pb/common"
import { CreateWorkerRequest } from "@/lib/pb/api_worker"
import { workerCreateKey, workerCreateOptions } from "@/lib/query/worker"
import {
  workerDefaultCode,
  workerDefaultTemplate,
  workerDraftValid,
} from "@/lib/worker-config"
import { getReturnTarget, type ReturnTarget } from "@/lib/return-path"
import { PageLayout } from "@/components/base/page-layout"
import { ConfigurationLayout } from "@/components/base/configuration-layout"
import { FormInput } from "@/components/base/form-input"
import { UnsavedChangesGuard } from "@/components/base/unsaved-changes-guard"
import { RequestError } from "@/components/base/request-error"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { Field, FieldLabel, FieldDescription } from "@/components/ui/field"
import { WorkerEditor } from "./worker-editor"
import { WorkerNodePicker } from "./worker-node-picker"
export function WorkerCreate() {
  const { user } = useStore($session)
  const [params] = useSearchParams()
  return (
    <WorkerCreateContent
      key={`${user?.tenantID}:${user?.userID}:${params.get("agentId")}`}
      agentId={params.get("agentId") ?? ""}
      back={getReturnTarget(params.get("returnTo"), "/workers")}
    />
  )
}
function WorkerCreateContent({
  agentId,
  back,
}: {
  agentId: string
  back: ReturnTarget
}) {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const client = useQueryClient()
  const [initial] = useState(() =>
    Worker.create({
      name: "",
      codeEntry: "entry.js",
      code: workerDefaultCode,
      agentIds: agentId ? [agentId] : [],
    })
  )
  const [draft, setDraft] = useState(initial)
  const [uncertain, setUncertain] = useState(false)
  const [createdId, setCreatedId] = useState<string>()
  const mutation = useMutation(workerCreateOptions(client))
  const dirty =
    !createdId && Worker.toJsonString(draft) !== Worker.toJsonString(initial)
  useEffect(() => {
    if (createdId)
      void navigate(
        `/workers/detail?id=${encodeURIComponent(createdId)}&returnTo=${encodeURIComponent(back.to)}`
      )
  }, [createdId, navigate, back.to])
  const change = (patch: Partial<Worker>) => setDraft({ ...draft, ...patch })
  return (
    <PageLayout
      title={t("worker.createTitle")}
      back={back}
      actions={
        <Button
          form="worker-create"
          type="submit"
          disabled={
            mutation.isPending || uncertain || !workerDraftValid(draft, true)
          }
        >
          <PlusIcon data-icon="inline-start" />
          {t("worker.createDeploy")}
        </Button>
      }
    >
      <UnsavedChangesGuard
        dirty={dirty}
        enabled={!createdId && !!$session.get().user}
      />
      {mutation.error && <RequestError error={mutation.error} />}
      {uncertain && (
        <p role="status" className="text-ui color-warning">
          <Link className="text-link" to={back.to}>
            {t("service.uncertain")}
          </Link>
        </p>
      )}
      <form
        id="worker-create"
        className="flex min-w-0 flex-col gap-4"
        onSubmit={(event) => {
          event.preventDefault()
          if (
            uncertain ||
            !workerDraftValid(draft, true) ||
            client.isMutating({ mutationKey: workerCreateKey })
          )
            return
          const origin = $session.get()
          void mutation
            .mutateAsync(
              CreateWorkerRequest.create({
                worker: draft,
                agentIds: draft.agentIds,
              })
            )
            .then((response) => {
              if (!isSessionCurrent(origin)) return
              const workerId = response.workerId ?? response.worker!.workerId
              setCreatedId(workerId)
              notifySuccess(
                t("edit.created", {
                  name: response.worker?.name || draft.name || workerId,
                })
              )
            })
            .catch((error: unknown) => {
              if (
                isSessionCurrent(origin) &&
                error instanceof ApiError &&
                (error.kind === "network" || error.kind === "decode")
              )
                setUncertain(true)
            })
        }}
      >
        <fieldset
          disabled={mutation.isPending || uncertain}
          className="flex min-w-0 flex-col gap-4"
        >
          <ConfigurationLayout title={t("worker.name")}>
            <FormInput
              id="worker-name"
              label={t("worker.name")}
              className="[&_[data-slot=field-label]]:sr-only"
              value={draft.name ?? ""}
              required
              onChange={(event) => change({ name: event.target.value })}
            />
          </ConfigurationLayout>
          <ConfigurationLayout title={t("worker.deployments")}>
            <WorkerNodePicker
              selected={draft.agentIds}
              onChange={(agentIds) => change({ agentIds })}
              disabled={mutation.isPending || uncertain}
            />
          </ConfigurationLayout>
          <ConfigurationLayout title={t("worker.code")}>
            <FormInput
              id="worker-entry"
              label={t("worker.entry")}
              value={draft.codeEntry ?? ""}
              required
              onChange={(event) => change({ codeEntry: event.target.value })}
            />
            <WorkerEditor
              value={draft.code ?? ""}
              language="javascript"
              label={t("worker.code")}
              name={draft.codeEntry}
              disabled={mutation.isPending || uncertain}
              onChange={(code) => change({ code })}
            />
          </ConfigurationLayout>
          <ConfigurationLayout title={t("worker.template")} defaultOpen={false}>
            <Field orientation="horizontal">
              <Checkbox
                id="worker-custom-template"
                checked={draft.configTemplate !== undefined}
                onCheckedChange={(checked) =>
                  change({
                    configTemplate: checked ? workerDefaultTemplate : undefined,
                  })
                }
              />
              <FieldLabel htmlFor="worker-custom-template" className="text-ui">
                {t("worker.customTemplate")}
              </FieldLabel>
            </Field>
            <FieldDescription className="text-ui">
              {t("worker.defaultTemplate")}
            </FieldDescription>
            {draft.configTemplate !== undefined && (
              <WorkerEditor
                value={draft.configTemplate}
                language="capnp"
                label={t("worker.template")}
                name="config.capnp"
                disabled={mutation.isPending || uncertain}
                onChange={(configTemplate) => change({ configTemplate })}
              />
            )}
          </ConfigurationLayout>
        </fieldset>
      </form>
    </PageLayout>
  )
}
