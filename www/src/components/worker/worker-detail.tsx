import { useState } from "react"
import { Link, useLocation, useNavigate, useSearchParams } from "react-router"
import { useStore } from "@nanostores/react"
import { useTranslation } from "react-i18next"
import {
  useIsMutating,
  useMutation,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query"
import { PlusIcon, RefreshCwIcon } from "lucide-react"
import { $session, isSessionCurrent } from "@/lib/api/session"
import { Worker } from "@/lib/pb/common"
import {
  UpdateWorkerRequest,
  RemoveWorkerRequest,
  RedeployWorkerRequest,
} from "@/lib/pb/api_worker"
import { InstallAgentWorkerdRequest } from "@/lib/pb/api_agent"
import {
  workerDetailOptions,
  workerInstallOptions,
  workerMutationKey,
  workerMutationOptions,
} from "@/lib/query/worker"
import { refreshResourceQueries } from "@/lib/query/resource-refresh"
import { workerDraftValid } from "@/lib/worker-config"
import type { DraftBaselineRules } from "@/lib/draft-baseline"
import { useDraftBaseline } from "@/hooks/use-draft-baseline"
import { detailRefetchInterval } from "@/lib/query/client"
import { usePageVisible } from "@/lib/query/visibility"
import { getReturnTarget } from "@/lib/return-path"
import type { ReturnTarget } from "@/lib/return-path"
import { notifySuccess } from "@/lib/notify"
import { DetailPageState } from "@/components/base/detail-page-state"
import { PageLayout } from "@/components/base/page-layout"
import { entityIcons } from "@/lib/entity-icons"
import { ConfigurationLayout } from "@/components/base/configuration-layout"
import { ConfigurationChangeDialog } from "@/components/base/configuration-change-dialog"
import { DangerZone } from "@/components/base/danger-zone"
import { FormInput } from "@/components/base/form-input"
import { UnsavedChangesGuard } from "@/components/base/unsaved-changes-guard"
import { RequestError } from "@/components/base/request-error"
import { DataTableId } from "@/components/base/data-table"
import { Button } from "@/components/ui/button"
import { Badge } from "@/components/ui/badge"
import { Tabs, TabsTrigger, TabsContent } from "@/components/ui/tabs"
import { ScrollableTabsList } from "@/components/base/scrollable-tabs-list"
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  DialogDescription,
  DialogFooter,
} from "@/components/ui/dialog"
import { ServiceList } from "@/components/service/service-list"
import { WorkerEditor } from "./worker-editor"
import { WorkerNodePicker } from "./worker-node-picker"
import { WorkerDeleteDialog } from "./worker-delete"
import { WorkerDeployments } from "./worker-deployments"
import { useWorkerDeployments, useWorkerServices } from "./worker-data"
import { WorkerOverview } from "./worker-overview"

const tabLabels = {
  overview: "worker.overview",
  code: "worker.code",
  configuration: "worker.configuration",
  settings: "worker.settings",
} as const

const workerRules: DraftBaselineRules<Worker, Worker> = {
  readDraft: (w) => w,
  isSameSaved: (a, b) => a.version === b.version,
  isSameDraft: (a, b) => Worker.toJsonString(a) === Worker.toJsonString(b),
}

export function WorkerDetail() {
  const { user } = useStore($session)
  const [params] = useSearchParams()
  const id = params.get("id") ?? ""
  const { t } = useTranslation()
  const visible = usePageVisible()
  const back = getReturnTarget(params.get("returnTo"), "/workers")
  const query = useQuery({
    ...workerDetailOptions(id),
    enabled: !!id && visible,
    refetchInterval: detailRefetchInterval,
  })
  return (
    <DetailPageState
      icon={entityIcons.worker}
      id={id}
      title={t("worker.detailTitle")}
      entity={t("entities.worker.name")}
      back={back}
      missingIdText={t("worker.missingId")}
      query={query}
    >
      {(saved) => (
        <WorkerDetailEditor
          key={`${user?.tenantID}:${user?.userID}:${id}`}
          saved={saved}
          back={back}
          fetching={query.isFetching}
          error={query.error}
        />
      )}
    </DetailPageState>
  )
}
function WorkerDetailEditor({
  saved,
  back,
  error,
  fetching,
}: {
  saved: Worker
  back: ReturnTarget
  error: unknown
  fetching: boolean
}) {
  const { t } = useTranslation()
  const [params, setParams] = useSearchParams()
  const location = useLocation()
  const navigate = useNavigate()
  const client = useQueryClient()
  const [actionError, setActionError] = useState<unknown>()
  const [notice, setNotice] = useState("")
  const [confirmation, setConfirmation] = useState<"delete" | "remove">()
  const [redeployIds, setRedeployIds] = useState<string[]>()
  const [installId, setInstallId] = useState<string>()
  const [downloadUrl, setDownloadUrl] = useState("")
  const [deleted, setDeleted] = useState(false)
  const mutation = useMutation(workerMutationOptions(client, saved.workerId!))
  const install = useMutation(workerInstallOptions(saved.workerId!))
  const pending =
    useIsMutating({ mutationKey: workerMutationKey(saved.workerId!) }) > 0
  const edit = useDraftBaseline({ saved, pending, rules: workerRules })
  const tab = ["code", "configuration", "settings"].includes(
    params.get("tab") ?? ""
  )
    ? params.get("tab")!
    : "overview"
  const visible = usePageVisible() && !deleted
  const deployments = useWorkerDeployments(
    saved,
    visible &&
      (tab === "overview" || !!redeployIds || confirmation === "remove")
  )
  const resources = useWorkerServices(
    saved.workerId!,
    visible && (tab === "overview" || confirmation === "remove")
  )
  const selfPath = location.pathname + location.search
  const change = (patch: Partial<Worker>) => {
    edit.setDraft({ ...edit.draft, ...patch })
    setActionError(undefined)
    setNotice("")
  }
  const removed = edit.baseline.agentIds.filter(
    (id) => !edit.draft.agentIds.includes(id)
  )
  async function apply() {
    if (pending || !workerDraftValid(edit.draft)) return
    const origin = $session.get()
    setActionError(undefined)
    try {
      const response = await mutation.mutateAsync({
        action: "update",
        request: UpdateWorkerRequest.create({
          worker: edit.draft,
          expectedVersion: edit.baseline.version,
          agentIds: edit.draft.agentIds,
        }),
      })
      if (isSessionCurrent(origin) && response) {
        edit.commit(response)
        setConfirmation(undefined)
      }
    } catch (failure) {
      if (isSessionCurrent(origin)) setActionError(failure)
    }
  }
  async function redeploy() {
    const ids =
      redeployIds?.filter((id) =>
        deployments.some(
          (node) =>
            node.id === id && node.agent?.connection?.online && !node.agentError
        )
      ) ?? []
    if (pending || !ids.length) return
    const origin = $session.get()
    setActionError(undefined)
    try {
      await mutation.mutateAsync({
        action: "redeploy",
        request: RedeployWorkerRequest.create({
          workerId: saved.workerId!,
          expectedVersion: saved.version,
          agentIds: ids,
        }),
      })
      if (isSessionCurrent(origin)) {
        setRedeployIds(undefined)
        setNotice(t("worker.redeploySent"))
      }
    } catch (failure) {
      if (isSessionCurrent(origin)) setActionError(failure)
    }
  }
  // 失败由 DeleteImpactDialog 显示在弹窗内
  async function remove() {
    const origin = $session.get()
    await mutation.mutateAsync({
      action: "delete",
      request: RemoveWorkerRequest.create({
        workerId: saved.workerId,
        expectedVersion: saved.version,
      }),
    })
    if (!isSessionCurrent(origin)) return
    setDeleted(true)
    setConfirmation(undefined)
    notifySuccess(t("edit.deleted", { name: saved.name }))
    setTimeout(() => void navigate(back.to), 0)
  }
  const confirmError = actionError || resources.error
  return (
    <PageLayout
      icon={entityIcons.worker}
      title={saved.name ?? t("worker.detailTitle")}
      back={back}
      titleExtra={<Badge variant="outline">v{String(saved.version)}</Badge>}
      actions={
        <>
          <Button
            variant="outline"
            disabled={pending || !edit.dirty}
            onClick={() => {
              edit.revert()
              setActionError(undefined)
            }}
          >
            {t("worker.revert")}
          </Button>
          <Button
            disabled={
              pending ||
              !edit.dirty ||
              edit.stale ||
              !workerDraftValid(edit.draft)
            }
            onClick={() => {
              if (removed.length) setConfirmation("remove")
              else void apply()
            }}
          >
            {t("worker.apply")}
          </Button>
          <Button
            variant="outline"
            disabled={pending}
            onClick={() =>
              setRedeployIds(
                deployments
                  .filter(
                    (node) => node.agent?.connection?.online && !node.agentError
                  )
                  .map((node) => node.id)
              )
            }
          >
            {t("worker.redeploy")}
          </Button>
          <Button
            variant="outline"
            disabled={fetching || pending}
            onClick={() => void refreshResourceQueries(client)}
          >
            <RefreshCwIcon data-icon="inline-start" />
            {t("common.actions.refresh")}
          </Button>
        </>
      }
    >
      <UnsavedChangesGuard
        dirty={!deleted && edit.dirty}
        enabled={!!$session.get().user}
      />
      {!!(error || actionError) && (
        <RequestError error={actionError || error} />
      )}
      {edit.stale && (
        <p role="status" className="text-ui color-warning">
          {t("edit.savedChanged")}
        </p>
      )}
      {edit.dirty && !workerDraftValid(edit.draft) && (
        <p role="alert" className="text-ui color-destructive">
          {t("worker.invalid")}
        </p>
      )}
      {notice && (
        <p role="status" className="text-ui">
          {notice}
        </p>
      )}
      <Tabs
        value={tab}
        className="gap-4"
        onValueChange={(tab) =>
          setParams((previous) => {
            const next = new URLSearchParams(previous)
            if (tab === "overview") next.delete("tab")
            else next.set("tab", tab)
            return next
          })
        }
      >
        <ScrollableTabsList>
          {Object.entries(tabLabels).map(([value, label]) => (
            <TabsTrigger key={value} value={value}>
              {t(label)}
            </TabsTrigger>
          ))}
        </ScrollableTabsList>
        <TabsContent
          value="overview"
          keepMounted
          className="flex min-w-0 flex-col gap-4"
        >
          <WorkerOverview
            worker={saved}
            resources={resources}
            active={visible && tab === "overview"}
          />
          <section className="flex min-w-0 flex-col gap-3">
            <h2 className="text-section">{t("worker.deployments")}</h2>
            <WorkerDeployments
              deployments={deployments}
              returnTo={selfPath}
              pending={pending}
              onRedeploy={(id) => setRedeployIds([id])}
              onInstall={(id) => {
                setDownloadUrl("")
                setInstallId(id)
              }}
            />
          </section>
          <section className="flex min-w-0 flex-col gap-3">
            <div className="flex min-w-0 items-center justify-between gap-2">
              <h2 className="text-section">{t("worker.publishedServices")}</h2>
              <Button
                nativeButton={false}
                render={
                  <Link
                    to={`/workers/publish?id=${encodeURIComponent(saved.workerId!)}&returnTo=${encodeURIComponent(selfPath)}`}
                  />
                }
              >
                <PlusIcon data-icon="inline-start" />
                {t("worker.publish")}
              </Button>
            </div>
            <ServiceList
              workerId={saved.workerId!}
              showConnector
              embedded
              active={visible && tab === "overview"}
              queryPrefix="services."
            />
          </section>
        </TabsContent>
        <TabsContent value="code" keepMounted>
          <WorkerEditor
            fillViewport
            value={edit.draft.code ?? ""}
            language="javascript"
            label={t("worker.code")}
            name={saved.codeEntry}
            disabled={pending}
            onChange={(code) => change({ code })}
          />
        </TabsContent>
        <TabsContent
          value="configuration"
          keepMounted
          className="flex min-w-0 flex-col gap-4"
        >
          <ConfigurationLayout title={t("worker.deployments")}>
            <WorkerNodePicker
              selected={edit.draft.agentIds}
              onChange={(agentIds) => change({ agentIds })}
              disabled={pending}
            />
          </ConfigurationLayout>
          <ConfigurationLayout title={t("worker.template")}>
            <p className="text-ui color-muted">{t("worker.templateHelp")}</p>
            <WorkerEditor
              value={edit.draft.configTemplate ?? ""}
              language="capnp"
              label={t("worker.template")}
              name="config.capnp"
              disabled={pending}
              onChange={(configTemplate) => change({ configTemplate })}
            />
          </ConfigurationLayout>
          <ConfigurationLayout title={t("worker.socket")} defaultOpen={false}>
            <FormInput
              id="worker-socket"
              label={t("worker.socket")}
              className="[&_[data-slot=field-label]]:sr-only"
              description={t("worker.socketHelp")}
              value={edit.draft.socket?.address ?? ""}
              disabled={pending}
              onChange={(event) =>
                change({
                  socket: { ...edit.draft.socket, address: event.target.value },
                })
              }
            />
          </ConfigurationLayout>
        </TabsContent>
        <TabsContent
          value="settings"
          keepMounted
          className="flex min-w-0 flex-col gap-4"
        >
          <ConfigurationLayout title={t("worker.name")}>
            <FormInput
              id="worker-name"
              label={t("worker.name")}
              className="[&_[data-slot=field-label]]:sr-only"
              value={edit.draft.name ?? ""}
              disabled={pending}
              required
              onChange={(event) => change({ name: event.target.value })}
            />
            <DataTableId value={saved.workerId!} />
          </ConfigurationLayout>
          <DangerZone
            description={t("worker.deleteHint")}
            actionLabel={t("worker.delete")}
            disabled={pending || edit.dirty}
            disabledReason={edit.dirty ? t("ingress.dirtyActions") : undefined}
            onAction={() => {
              setActionError(undefined)
              setConfirmation("delete")
            }}
          />
        </TabsContent>
      </Tabs>
      <ConfigurationChangeDialog
        open={confirmation === "remove"}
        title={t("worker.applyTitle", { name: saved.name })}
        description={t("worker.removeConfirm", {
          names: removed
            .map(
              (id) =>
                deployments.find((node) => node.id === id)?.agent?.name ?? id
            )
            .join(", "),
        })}
        changes={[]}
        preview={
          confirmError ? <RequestError error={confirmError} /> : undefined
        }
        blocked={resources.loading || !!resources.error || edit.stale}
        pending={pending}
        destructive
        confirmLabel={t("worker.confirm")}
        onOpenChange={(open) => {
          if (!open) setConfirmation(undefined)
        }}
        onConfirm={() => void apply()}
      />
      <WorkerDeleteDialog
        worker={saved}
        open={confirmation === "delete"}
        pending={pending}
        onDelete={remove}
        onOpenChange={(open) => {
          if (!open) setConfirmation(undefined)
        }}
      />
      <Dialog
        open={redeployIds !== undefined}
        onOpenChange={(open) => {
          if (!open && !pending) setRedeployIds(undefined)
        }}
      >
        <DialogContent className="text-body">
          <DialogHeader>
            <DialogTitle className="text-section">
              {t("worker.redeployTitle", { name: saved.name })}
            </DialogTitle>
            <DialogDescription className="text-ui">
              {t(edit.dirty ? "worker.redeploySaved" : "worker.redeploySelect")}
            </DialogDescription>
          </DialogHeader>
          <WorkerNodePicker
            selected={redeployIds ?? []}
            onChange={setRedeployIds}
            disabled={pending}
            options={deployments.flatMap((node) =>
              node.agent && !node.agentError ? [node.agent] : []
            )}
          />
          {!!actionError && <RequestError error={actionError} />}
          <DialogFooter>
            <Button
              variant="outline"
              disabled={pending}
              onClick={() => setRedeployIds(undefined)}
            >
              {t("common.actions.cancel")}
            </Button>
            <Button
              disabled={
                pending ||
                !redeployIds?.some((id) =>
                  deployments.some(
                    (node) =>
                      node.id === id &&
                      node.agent?.connection?.online &&
                      !node.agentError
                  )
                )
              }
              onClick={() => void redeploy()}
            >
              {t("worker.redeploy")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
      <Dialog
        open={!!installId}
        onOpenChange={(open) => {
          if (!open && !install.isPending) setInstallId(undefined)
        }}
      >
        <DialogContent className="text-body">
          <DialogHeader>
            <DialogTitle className="text-section">
              {t("worker.installTitle", {
                name: saved.name,
                node:
                  deployments.find((node) => node.id === installId)?.agent
                    ?.name ?? installId,
              })}
            </DialogTitle>
            <DialogDescription className="text-ui">
              {t("worker.installHelp")}
            </DialogDescription>
          </DialogHeader>
          <FormInput
            id="workerd-url"
            type="url"
            label={t("worker.installUrl")}
            disabled={install.isPending}
            value={downloadUrl}
            onChange={(event) => setDownloadUrl(event.target.value)}
          />
          {!!install.error && <RequestError error={install.error} />}
          <DialogFooter>
            <Button
              disabled={install.isPending}
              onClick={() => {
                const origin = $session.get()
                void install
                  .mutateAsync(
                    InstallAgentWorkerdRequest.create({
                      agentId: installId,
                      downloadUrl,
                    })
                  )
                  .then(() => {
                    if (isSessionCurrent(origin)) {
                      setInstallId(undefined)
                      setNotice(t("worker.installSent"))
                    }
                  })
                  .catch(() => {})
              }}
            >
              {t("worker.install")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </PageLayout>
  )
}
