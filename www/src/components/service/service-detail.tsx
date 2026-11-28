import { useState } from "react"
import { useNavigate, useSearchParams } from "react-router"
import { useStore } from "@nanostores/react"
import { useTranslation } from "react-i18next"
import { RefreshCwIcon } from "lucide-react"
import {
  useQuery,
  useMutation,
  useQueryClient,
  useIsMutating,
} from "@tanstack/react-query"
import { $session, isSessionCurrent } from "@/lib/api/session"
import {
  serviceDetailOptions,
  serviceMutationOptions,
  serviceMutationKey,
  servicePreviewOptions,
} from "@/lib/query/service"
import { agentDetailOptions } from "@/lib/query/agent"
import { frpClientReportOptions } from "@/lib/query/frp"
import { serviceIngressOptions } from "@/lib/query/service"
import { detailRefetchInterval } from "@/lib/query/client"
import { usePageVisible } from "@/lib/query/visibility"
import { refreshResourceQueries } from "@/lib/query/resource-refresh"
import {
  isSameServiceSnapshot,
  readServiceDraft,
  serviceUpdateRequest,
} from "@/lib/service-config"
import type { ServiceDraft } from "@/lib/service-config"
import type { DraftBaselineRules } from "@/lib/draft-baseline"
import { useDraftBaseline } from "@/hooks/use-draft-baseline"
import {
  getServiceRuntimeDisplay,
  getServiceRuntimeStatus,
  getServiceAccessPoints,
} from "@/lib/service-runtime"
import {
  GetFRPClientProxyResponse,
  UpdateFRPClientProxyRequest,
  DeleteFRPClientProxyRequest,
  PreviewFRPClientProxyConfigRequest,
} from "@/lib/pb/api_frp"
import {
  encodeConfigJson,
  decodeConfigText,
  encodeConfigText,
} from "@/lib/api/frp/config"
import { getPathAfterReclaim, getReturnTarget } from "@/lib/return-path"
import type { ReturnTarget } from "@/lib/return-path"
import { isConnectorReclaimed, notifyServiceDeleted } from "./service-delete"
import { formatNumber, formatTimestamp } from "@/i18n"
import type { Locale } from "@/i18n"
import { DetailPageState } from "@/components/base/detail-page-state"
import { getBlockedReason } from "@/lib/blocked-reason"
import { PageLayout } from "@/components/base/page-layout"
import { entityIcons } from "@/lib/entity-icons"
import {
  OverviewSection,
  ResourceDetails,
} from "@/components/base/detail-overview"
import {
  InformationFields,
  InformationField,
} from "@/components/base/basic-information"
import { CopyButton } from "@/components/base/copy-button"
import { RequestError } from "@/components/base/request-error"
import { ResourceStatusBadge } from "@/components/base/status-badge"
import { UnsavedChangesGuard } from "@/components/base/unsaved-changes-guard"
import { Button } from "@/components/ui/button"
import { Badge } from "@/components/ui/badge"
import { Tabs, TabsTrigger, TabsContent } from "@/components/ui/tabs"
import { ScrollableTabsList } from "@/components/base/scrollable-tabs-list"
import { WorkerTarget } from "@/components/worker/worker-target"
import { ServiceFlow } from "./service-flow"
import { ConfigurationChangeDialog } from "@/components/base/configuration-change-dialog"
import { agentNameOptions } from "@/lib/query/agent"
import { ServiceEditor } from "./service-editor"
import { ServiceSettings } from "./service-settings"
import { ServiceStopDialog } from "./service-stop-dialog"

const serviceRules: DraftBaselineRules<
  GetFRPClientProxyResponse,
  ServiceDraft
> = {
  readDraft: readServiceDraft,
  isSameSaved: isSameServiceSnapshot,
  isSameDraft: (a, b) => JSON.stringify(a) === JSON.stringify(b),
}

export function ServiceDetail() {
  const { user } = useStore($session)
  const [params] = useSearchParams()
  const { t } = useTranslation()
  const visible = usePageVisible()
  const id = params.get("id") ?? ""
  const clientId = params.get("clientId") ?? ""
  const back = getReturnTarget(params.get("returnTo"), "/services")
  // 删除后不再读取这个服务；记下已删的 ID，同一页面切换到别的服务时不受影响。
  const [deletedId, setDeletedId] = useState<string>()
  const detail = useQuery({
    ...serviceDetailOptions(id, clientId),
    enabled: !!id && visible && deletedId !== id,
    refetchInterval: detailRefetchInterval,
  })
  return (
    <DetailPageState
      icon={entityIcons.service}
      id={id}
      title={t("service.detailTitle")}
      entity={t("entities.service.name")}
      back={back}
      missingIdText={t("service.missingId")}
      query={detail}
    >
      {(response) => (
        <ServiceDetailEditor
          key={`${user?.tenantID}:${user?.userID}:${id}:${clientId}`}
          response={response}
          back={back}
          onDeleted={() => setDeletedId(id)}
          error={detail.error}
          fetching={detail.isFetching}
        />
      )}
    </DetailPageState>
  )
}
function ServiceDetailEditor({
  response,
  back,
  error,
  fetching,
  onDeleted,
}: {
  onDeleted: () => void
  response: GetFRPClientProxyResponse
  back: ReturnTarget
  error: unknown
  fetching: boolean
}) {
  const { t, i18n } = useTranslation()
  const language = i18n.resolvedLanguage as Locale
  const [params, setParams] = useSearchParams()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const visible = usePageVisible()
  const proxy = response.proxy!,
    parent = response.client!
  const [formDirty, setFormDirty] = useState(false)
  const [settingsDirty, setSettingsDirty] = useState(false)
  const [actionError, setActionError] = useState<unknown>()
  const [confirmation, setConfirmation] = useState<
    | { action: "stop"; request: UpdateFRPClientProxyRequest }
    | {
        action: "move"
        draft: ServiceDraft
        baseline: GetFRPClientProxyResponse
      }
  >()
  const [updating, setUpdating] = useState(false)
  const mutation = useMutation(
    serviceMutationOptions(queryClient, proxy.frpClientProxyId)
  )
  const preview = useMutation(servicePreviewOptions)
  const pending =
    useIsMutating({ mutationKey: serviceMutationKey(proxy.frpClientProxyId) }) >
      0 ||
    preview.isPending ||
    updating
  const edit = useDraftBaseline({
    saved: response,
    pending,
    localDirty: formDirty,
    rules: serviceRules,
  })
  const allDirty = edit.dirty || settingsDirty
  const tab = ["configuration", "settings"].includes(params.get("tab") ?? "")
    ? params.get("tab")!
    : "overview"
  const node = useQuery({
    ...agentDetailOptions(parent.agentId ?? ""),
    enabled: !!parent.agentId && visible,
  })
  const server = useQuery({
    ...serviceIngressOptions(parent.frpServerId ?? ""),
    enabled: !!parent.frpServerId && visible,
  })
  const nextNode = useQuery({
    ...agentNameOptions(
      confirmation?.action === "move" ? confirmation.draft.agentId : ""
    ),
    enabled: confirmation?.action === "move",
  })
  const nextEntry = useQuery({
    ...serviceIngressOptions(
      confirmation?.action === "move" ? confirmation.draft.serverId : ""
    ),
    enabled: confirmation?.action === "move",
  })
  const runtime = useQuery(
    frpClientReportOptions(
      parent.agentId ?? "",
      parent.frpClientId,
      node,
      visible
    )
  )
  const display = getServiceRuntimeDisplay(
    proxy,
    parent,
    runtime.data,
    node.data?.agent,
    !!runtime.error || !!node.error || !!error
  )
  const status = getServiceRuntimeStatus(display)
  const addresses = getServiceAccessPoints(
    proxy,
    server.data?.server,
    display.proxyStatus
  )
  function refreshDetails() {
    void refreshResourceQueries(queryClient)
  }
  function accept(next: GetFRPClientProxyResponse) {
    edit.commit(next)
    setFormDirty(false)
  }
  async function update(request: UpdateFRPClientProxyRequest) {
    if (
      queryClient.isMutating({
        mutationKey: serviceMutationKey(proxy.frpClientProxyId),
      })
    )
      return
    const origin = $session.get()
    setUpdating(true)
    try {
      await mutation.mutateAsync({ action: "update", request })
      if (!isSessionCurrent(origin)) return
      const updated = await queryClient.ensureQueryData(
        serviceDetailOptions(
          params.get("id") ?? "",
          params.get("clientId") ?? ""
        )
      )
      if (isSessionCurrent(origin)) {
        accept(updated)
        return updated
      }
    } finally {
      if (isSessionCurrent(origin)) setUpdating(false)
    }
  }

  function apply(candidate: ServiceDraft, read = edit.baseline) {
    return update(serviceUpdateRequest(read, candidate))
  }
  return (
    <PageLayout
      icon={entityIcons.service}
      title={proxy.name}
      titleExtra={
        <>
          <Badge variant="outline">
            {proxy.proxyType.toUpperCase() || t("common.unknown")}
          </Badge>
          <ResourceStatusBadge status={status} />
        </>
      }
      back={back}
      actions={
        <>
          {tab === "configuration" && (
            <>
              <Button
                variant="outline"
                disabled={pending || !edit.dirty}
                onClick={() => {
                  edit.revert()
                  setFormDirty(false)
                }}
              >
                {t("ingress.revert")}
              </Button>
              <Button
                type="submit"
                form="service-editor"
                disabled={pending || !edit.dirty || edit.stale}
              >
                {t("ingress.apply")}
              </Button>
            </>
          )}
          <Button
            variant="outline"
            disabled={pending || allDirty || !!error || fetching}
            focusableWhenDisabled
            onClick={() => {
              setActionError(undefined)
              const request = UpdateFRPClientProxyRequest.create({
                frpClientId: parent.frpClientId,
                frpClientProxyId: proxy.frpClientProxyId,
                expectedVersion: response.version,
                stopped: !proxy.stopped,
              })
              // 启用直接生效，停用先确认
              if (proxy.stopped) void update(request).catch(setActionError)
              else setConfirmation({ action: "stop", request })
            }}
          >
            {t(proxy.stopped ? "service.enable" : "service.disable")}
          </Button>
          <Button
            variant="outline"
            disabled={pending || fetching}
            focusableWhenDisabled
            onClick={refreshDetails}
          >
            <RefreshCwIcon data-icon="inline-start" />
            {t("common.actions.refresh")}
          </Button>
        </>
      }
    >
      <UnsavedChangesGuard dirty={allDirty} enabled={!!$session.get().user} />
      {!!error && <RequestError error={error} onRetry={refreshDetails} />}
      {!!actionError && !confirmation && <RequestError error={actionError} />}
      <Tabs
        value={tab}
        className="gap-4"
        onValueChange={(next) =>
          setParams((previous) => {
            const result = new URLSearchParams(previous)
            result.set("tab", next)
            return result
          })
        }
      >
        <ScrollableTabsList>
          <TabsTrigger value="overview">{t("navigation.overview")}</TabsTrigger>
          <TabsTrigger value="configuration">
            {t("ingress.configuration")}
          </TabsTrigger>
          <TabsTrigger value="settings">{t("ingress.settings")}</TabsTrigger>
        </ScrollableTabsList>
        <TabsContent
          value="overview"
          keepMounted
          className="flex min-w-0 flex-col gap-4"
        >
          {proxy.workerId && <WorkerTarget id={proxy.workerId} />}
          <ServiceFlow
            display={display}
            active={visible && tab === "overview" && !error}
            response={response}
            server={server.data?.server}
            accessPoints={addresses}
            nodeName={node.data?.agent?.name}
          />
          <OverviewSection title={t("agent.instances.runtime")}>
            <InformationFields>
              <InformationField label={t("agent.instances.runtime")}>
                <ResourceStatusBadge status={status} />
              </InformationField>
              <InformationField label={t("agent.columns.desiredState")}>
                {t(
                  proxy.stopped
                    ? "agent.desiredState.stopped"
                    : "agent.desiredState.running"
                )}
              </InformationField>
            </InformationFields>
            {display.diagnostics.map((message, index) => (
              <p key={index} className="wrap-anywhere color-destructive">
                {message}
              </p>
            ))}
          </OverviewSection>
          <ResourceDetails>
            <InformationFields>
              <InformationField label={t("service.id")}>
                <div className="flex min-w-0 items-center gap-2">
                  <span className="min-w-0 wrap-anywhere">
                    {proxy.frpClientProxyId}
                  </span>
                  <CopyButton
                    value={proxy.frpClientProxyId}
                    label={t("common.actions.copyLabel", {
                      label: t("service.id"),
                    })}
                  />
                </div>
              </InformationField>
            </InformationFields>
            <InformationFields>
              <InformationField label={t("common.targetConfigVersion")}>
                {formatNumber(
                  runtime.data?.targetVersion ?? parent.version,
                  language
                )}
              </InformationField>
              <InformationField label={t("common.appliedConfigVersion")}>
                {runtime.data?.runtime
                  ? formatNumber(runtime.data.runtime.appliedVersion, language)
                  : t("common.notReported")}
              </InformationField>
              <InformationField label={t("common.reportedAt")}>
                {formatTimestamp(runtime.data?.receivedAtMs ?? 0n, language) ??
                  t("common.notReported")}
              </InformationField>
            </InformationFields>
          </ResourceDetails>
          {!!runtime.error && <RequestError error={runtime.error} />}
          {!!node.error && <RequestError error={node.error} />}
          {!!server.error && <RequestError error={server.error} />}
        </TabsContent>
        <TabsContent value="configuration" keepMounted>
          {edit.stale && (
            <p role="status" className="text-ui color-warning">
              {t("edit.savedChanged")}
            </p>
          )}
          <ServiceEditor
            workerId={proxy.workerId}
            visitorConnectorId={response.client!.frpClientId}
            key={edit.revision}
            value={edit.draft}
            onChange={edit.setDraft}
            onDirtyChange={setFormDirty}
            dirty={edit.dirty}
            disabled={pending || settingsDirty}
            creation={false}
            onSubmit={async (candidate) => {
              const old = readServiceDraft(edit.baseline)
              if (
                old.agentId !== candidate.agentId ||
                old.serverId !== candidate.serverId ||
                old.connectUrl !== candidate.connectUrl
              )
                setConfirmation({
                  action: "move",
                  draft: candidate,
                  baseline: edit.baseline,
                })
              else await apply(candidate)
            }}
          />
        </TabsContent>
        <TabsContent value="settings" keepMounted>
          <ServiceSettings
            response={response}
            active={tab === "settings"}
            pending={pending}
            canMutate={!edit.dirty && !error}
            blockedReason={getBlockedReason(t, { error, dirty: edit.dirty })}
            onDirtyChange={setSettingsDirty}
            onPreviewName={async (read, name) => {
              const origin = $session.get()
              const original = readServiceDraft(read)
              const converted = await preview.mutateAsync(
                PreviewFRPClientProxyConfigRequest.create({
                  rawConfig: encodeConfigText(original.rawConfig),
                  configFormat: original.configFormat,
                  targetFormat: original.configFormat,
                  formPatchJson: encodeConfigJson({ name }),
                })
              )
              if (!isSessionCurrent(origin)) return
              return {
                ...original,
                rawConfig: decodeConfigText(converted.rawConfig),
              }
            }}
            onRename={(read, candidate) => apply(candidate, read)}
            onDelete={async (read) => {
              if (
                queryClient.isMutating({
                  mutationKey: serviceMutationKey(proxy.frpClientProxyId),
                })
              )
                return
              const origin = $session.get()
              const result = await mutation.mutateAsync({
                action: "delete",
                request: DeleteFRPClientProxyRequest.create({
                  frpClientId: read.client!.frpClientId,
                  frpClientProxyId: read.proxy!.frpClientProxyId,
                  expectedVersion: read.version,
                }),
              })
              if (!isSessionCurrent(origin)) return
              onDeleted() // 跳转前先停止轮询已删除的服务
              notifyServiceDeleted(t, result, {
                name: read.proxy!.name,
                connector: read.client!.name,
              })
              // 来源是被一起回收的连接器时，回到它的详情会是「不存在」
              const target = getPathAfterReclaim(
                back.to,
                isConnectorReclaimed(result)
                  ? read.client!.frpClientId
                  : undefined,
                "/services"
              )
              setTimeout(() => void navigate(target), 0)
            }}
          />
        </TabsContent>
      </Tabs>
      <ServiceStopDialog
        name={proxy.name}
        open={confirmation?.action === "stop"}
        error={actionError}
        pending={pending}
        onOpenChange={(open) => {
          if (!open) setConfirmation(undefined)
        }}
        onConfirm={() => {
          if (confirmation?.action !== "stop") return
          setActionError(undefined)
          void update(confirmation.request)
            .then(() => setConfirmation(undefined))
            .catch(setActionError)
        }}
      />
      <ConfigurationChangeDialog
        open={confirmation?.action === "move"}
        onOpenChange={(open) => {
          if (!open) setConfirmation(undefined)
        }}
        title={t("service.moveTitle", { name: proxy.name })}
        description={t("service.moveHint")}
        changes={
          confirmation?.action === "move"
            ? [
                ...(confirmation.baseline.client!.agentId !==
                confirmation.draft.agentId
                  ? [
                      {
                        label: t("service.node"),
                        before:
                          (node.data?.agent?.agentId ===
                          confirmation.baseline.client!.agentId
                            ? node.data?.agent?.name
                            : undefined) ??
                          confirmation.baseline.client!.agentId,
                        after:
                          nextNode.data?.name ?? confirmation.draft.agentId,
                      },
                    ]
                  : []),
                ...(confirmation.baseline.client!.frpServerId !==
                confirmation.draft.serverId
                  ? [
                      {
                        label: t("service.ingress"),
                        before:
                          (server.data?.server?.frpServerId ===
                          confirmation.baseline.client!.frpServerId
                            ? server.data?.server?.name
                            : undefined) ??
                          confirmation.baseline.client!.frpServerId,
                        after:
                          nextEntry.data?.server?.name ??
                          confirmation.draft.serverId,
                      },
                    ]
                  : []),
                ...(readServiceDraft(confirmation.baseline).connectUrl !==
                confirmation.draft.connectUrl
                  ? [
                      {
                        label: t("address.connection"),
                        before: readServiceDraft(confirmation.baseline)
                          .connectUrl,
                        after: confirmation.draft.connectUrl,
                      },
                    ]
                  : []),
              ]
            : []
        }
        preview={!!actionError && <RequestError error={actionError} />}
        confirmLabel={t("ingress.apply")}
        pending={pending}
        onConfirm={() => {
          if (confirmation?.action !== "move") return
          setActionError(undefined)
          void update(
            serviceUpdateRequest(confirmation.baseline, confirmation.draft)
          )
            .then(() => setConfirmation(undefined))
            .catch(setActionError)
        }}
      />
    </PageLayout>
  )
}
