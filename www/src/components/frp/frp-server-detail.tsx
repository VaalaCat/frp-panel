import { useState } from "react"
import { Link, useSearchParams, useNavigate } from "react-router"
import { useStore } from "@nanostores/react"
import { useTranslation } from "react-i18next"
import { PlusIcon, RefreshCwIcon } from "lucide-react"
import {
  useQuery,
  useMutation,
  useQueryClient,
  useIsMutating,
} from "@tanstack/react-query"
import { $session, isSessionCurrent } from "@/lib/api/session"
import {
  frpServerDetailOptions,
  frpServerMutationOptions,
  frpServerMutationKey,
} from "@/lib/query/frp-server"
import { agentDetailOptions } from "@/lib/query/agent"
import { useFRPRuntime } from "@/lib/query/frp-runtime"
import { serviceIngressOptions } from "@/lib/query/service"
import { detailRefetchInterval } from "@/lib/query/client"
import { usePageVisible } from "@/lib/query/visibility"
import { refreshResourceQueries } from "@/lib/query/resource-refresh"
import type { FRPServerInfo } from "@/lib/pb/types_frp"
import { FRPConfigMode } from "@/lib/pb/types_frp"
import { desiredStateKey } from "@/lib/resource-status"
import {
  readFRPServerForm,
  buildFRPServerUpdateRequest,
} from "@/lib/frp-server-config"
import type { FRPServerFormValues } from "@/lib/frp-server-config"
import type { DraftBaselineRules } from "@/lib/draft-baseline"
import { useDraftBaseline } from "@/hooks/use-draft-baseline"
import { getReturnTarget } from "@/lib/return-path"
import type { ReturnTarget } from "@/lib/return-path"
import { notifySuccess } from "@/lib/notify"
import { DetailPageState } from "@/components/base/detail-page-state"
import { getBlockedReason } from "@/lib/blocked-reason"
import { PageLayout } from "@/components/base/page-layout"
import { entityIcons } from "@/lib/entity-icons"
import {
  OverviewLayout,
  OverviewSection,
  ResourceDetails,
} from "@/components/base/detail-overview"
import {
  InformationFields,
  InformationField,
} from "@/components/base/basic-information"
import { RequestError } from "@/components/base/request-error"
import { CopyButton } from "@/components/base/copy-button"
import { UnsavedChangesGuard } from "@/components/base/unsaved-changes-guard"
import { Button } from "@/components/ui/button"
import { ServiceList } from "@/components/service/service-list"
import { Tabs, TabsTrigger, TabsContent } from "@/components/ui/tabs"
import { ScrollableTabsList } from "@/components/base/scrollable-tabs-list"
import { Badge } from "@/components/ui/badge"
import { FRPRuntime } from "./frp-runtime"
import { GatewayRuntimeGraph } from "./frp-runtime-graph"
import { formatNumber, formatTimestamp } from "@/i18n"
import type { Locale } from "@/i18n"
import { FRPServerSettings } from "./frp-server-settings"
import { DeleteFRPServerRequest } from "@/lib/pb/api_frp"
import type { UpdateFRPServerRequest } from "@/lib/pb/api_frp"
import { FRPServerEditor } from "./frp-server-editor"

const serverFormRules: DraftBaselineRules<FRPServerInfo, FRPServerFormValues> =
  {
    readDraft: readFRPServerForm,
    isSameSaved: (a, b) => a.version === b.version,
    isSameDraft: (a, b) => JSON.stringify(a) === JSON.stringify(b),
  }

export function FRPServerDetail() {
  const { t } = useTranslation()
  const { user } = useStore($session)
  const [params] = useSearchParams()
  const visible = usePageVisible()
  const id = params.get("id") ?? ""
  const back = getReturnTarget(params.get("returnTo"), "/frp/servers")
  const server = useQuery({
    ...frpServerDetailOptions(id),
    enabled: !!id && visible,
    refetchInterval: detailRefetchInterval,
  })
  return (
    <DetailPageState
      icon={entityIcons.gateway}
      id={id}
      title={t("ingress.detailTitle")}
      entity={t("entities.gateway.name")}
      back={back}
      missingIdText={t("ingress.missingId")}
      query={{
        data: server.data?.server,
        error: server.error,
        refetch: server.refetch,
      }}
    >
      {(info) => (
        <FRPServerDetailEditor
          key={`${user?.tenantID}:${user?.userID}:${id}`}
          server={info}
          back={back}
          refresh={() => {
            void server.refetch()
          }}
          fetching={server.isFetching}
          error={server.error}
        />
      )}
    </DetailPageState>
  )
}
function FRPServerDetailEditor({
  server,
  back,
  refresh,
  fetching,
  error,
}: {
  server: FRPServerInfo
  back: ReturnTarget
  refresh: () => void
  fetching: boolean
  error: unknown
}) {
  const { t, i18n } = useTranslation()
  const language = i18n.resolvedLanguage as Locale
  const [params, setParams] = useSearchParams()
  const client = useQueryClient()
  const visible = usePageVisible()
  const [refreshEpoch, setRefreshEpoch] = useState(0)
  function refreshDetails() {
    setRefreshEpoch((epoch) => epoch + 1)
    void refreshResourceQueries(client)
  }
  const mutation = useMutation(
    frpServerMutationOptions(client, server.frpServerId)
  )
  const pending =
    useIsMutating({ mutationKey: frpServerMutationKey(server.frpServerId) }) > 0
  const edit = useDraftBaseline({
    saved: server,
    pending,
    rules: serverFormRules,
  })
  const navigate = useNavigate()
  const [settingsDirty, setSettingsDirty] = useState(false)
  const tab = ["configuration", "settings"].includes(params.get("tab") ?? "")
    ? params.get("tab")!
    : "overview"
  const node = useQuery({
    ...agentDetailOptions(server.agentId ?? ""),
    enabled: !!server.agentId && visible,
  })
  const runtime = useFRPRuntime(server, visible && !error)
  const projection = useQuery({
    ...serviceIngressOptions(server.frpServerId),
    enabled: tab === "overview",
  })
  const summary = readFRPServerForm(projection.data?.server ?? server)
  async function update(request: UpdateFRPServerRequest) {
    if (
      client.isMutating({
        mutationKey: frpServerMutationKey(server.frpServerId),
      })
    )
      throw Error("An operation is pending")
    const response = await mutation.mutateAsync({ action: "update", request })
    if (!("server" in response) || !response.server)
      throw Error("Missing updated public gateway")
    return response.server
  }
  return (
    <PageLayout
      icon={entityIcons.gateway}
      title={server.name}
      titleExtra={
        <>
          <Badge variant="outline">
            {t(server.agentId ? "ingress.nodeMode" : "ingress.externalManaged")}
          </Badge>
          {server.agentId && <FRPRuntime runtime={runtime} />}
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
                onClick={() => edit.revert()}
              >
                {t("ingress.revert")}
              </Button>
              <Button
                type="submit"
                form="ingress-editor"
                disabled={pending || settingsDirty || !edit.dirty || edit.stale}
              >
                {t("ingress.apply")}
              </Button>
            </>
          )}
          <Button
            variant="outline"
            disabled={pending || fetching || runtime.isFetching}
            focusableWhenDisabled
            onClick={refreshDetails}
          >
            <RefreshCwIcon data-icon="inline-start" />
            {t("common.actions.refresh")}
          </Button>
        </>
      }
    >
      <UnsavedChangesGuard
        dirty={edit.dirty || settingsDirty}
        enabled={!!$session.get().user}
      />
      {!!error && <RequestError error={error} onRetry={refresh} />}
      {!!runtime.agentError && <RequestError error={runtime.agentError} />}
      {!!runtime.runtimeError && <RequestError error={runtime.runtimeError} />}
      <Tabs
        value={tab}
        className="gap-4"
        onValueChange={(next) =>
          setParams((previous) => {
            const params = new URLSearchParams(previous)
            params.set("tab", String(next))
            return params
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
          <GatewayRuntimeGraph
            server={server}
            active={visible && tab === "overview" && !error}
          />
          <OverviewLayout
            balanced
            aside={
              <OverviewSection title={t("agent.instances.runtime")}>
                <InformationFields>
                  <InformationField label={t("ingress.node")}>
                    {server.agentId ? (
                      <Link
                        className="text-link"
                        to={`/agents/detail?id=${encodeURIComponent(server.agentId)}`}
                      >
                        {node.data?.agent?.name || server.agentId}
                      </Link>
                    ) : (
                      t("ingress.externalManaged")
                    )}
                  </InformationField>
                  {server.agentId && (
                    <InformationField label={t("agent.columns.desiredState")}>
                      {t(desiredStateKey(server.desiredState))}
                    </InformationField>
                  )}
                  <InformationField label={t("agent.instances.runtime")}>
                    {server.agentId ? (
                      <FRPRuntime runtime={runtime} />
                    ) : (
                      t("ingress.externalRuntimeHint")
                    )}
                  </InformationField>
                </InformationFields>
                {runtime.diagnostics.map((message, index) => (
                  <p key={index} className="wrap-anywhere color-destructive">
                    {message}
                  </p>
                ))}
              </OverviewSection>
            }
          >
            <OverviewSection title={t("ingress.accessCapabilities")}>
              {!!projection.error && <RequestError error={projection.error} />}
              <InformationFields>
                <InformationField label={t("ingress.fields.vhostHTTPPort")}>
                  {summary.vhostHTTPPort || t("common.notEnabled")}
                </InformationField>
                <InformationField label={t("ingress.fields.vhostHTTPSPort")}>
                  {summary.vhostHTTPSPort || t("common.notEnabled")}
                </InformationField>
                <InformationField label={t("ingress.fields.subDomainHost")}>
                  {summary.subDomainHost || t("common.notProvided")}
                </InformationField>
                {server.agentId && (
                  <InformationField label={t("address.servicePorts")}>
                    {summary.allowPorts.length
                      ? summary.allowPorts
                          .map(
                            (range) =>
                              range.single ?? `${range.start}–${range.end}`
                          )
                          .join(", ")
                      : t("ingress.unlimited")}
                  </InformationField>
                )}
                <InformationField
                  label={t("ingress.fields.connectUrl")}
                  className="@min-[30rem]:col-span-2"
                >
                  <div className="flex min-w-0 flex-col gap-2">
                    {server.connectUrls.length
                      ? server.connectUrls.map((url, index) => (
                          <div
                            key={url}
                            className="flex min-w-0 items-start gap-2"
                          >
                            <span className="min-w-0 wrap-anywhere">{url}</span>
                            {index === 0 && (
                              <Badge variant="outline">
                                {t("address.default")}
                              </Badge>
                            )}
                            <CopyButton
                              value={url}
                              label={t("common.actions.copyLabel", {
                                label: t("ingress.fields.connectUrl"),
                              })}
                            />
                          </div>
                        ))
                      : t("ingress.noConnectAddress")}
                  </div>
                </InformationField>
              </InformationFields>
              {!server.agentId && (
                <p className="text-ui">
                  {t("ingress.authentication")} ·{" "}
                  {server.configMode === FRPConfigMode.FRP_CONFIG_MODE_RAW
                    ? t("ingress.raw")
                    : "Token"}
                </p>
              )}
            </OverviewSection>
          </OverviewLayout>
          <OverviewSection
            title={t("service.title")}
            actions={
              <>
                <Button
                  variant="outline"
                  nativeButton={false}
                  render={
                    <Link
                      to={`/services?serverId=${encodeURIComponent(server.frpServerId)}&returnTo=${encodeURIComponent("/frp/servers/detail?" + params.toString())}`}
                    />
                  }
                >
                  {t("service.title")}
                </Button>
                <Button
                  variant="outline"
                  nativeButton={false}
                  render={
                    <Link
                      to={`/services/create?serverId=${encodeURIComponent(server.frpServerId)}&returnTo=${encodeURIComponent("/frp/servers/detail?" + params.toString())}`}
                    />
                  }
                >
                  <PlusIcon data-icon="inline-start" />
                  {t("service.create")}
                </Button>
              </>
            }
          >
            <ServiceList
              serverId={server.frpServerId}
              embedded
              queryPrefix="services."
            />
          </OverviewSection>
          <ResourceDetails>
            <InformationFields>
              <InformationField label={t("ingress.id")}>
                <div className="flex min-w-0 items-center gap-2">
                  <span className="min-w-0 wrap-anywhere">
                    {server.frpServerId}
                  </span>
                  <CopyButton
                    value={server.frpServerId}
                    label={t("common.actions.copyLabel", {
                      label: t("ingress.id"),
                    })}
                  />
                </div>
              </InformationField>
              <InformationField label={t("common.targetConfigVersion")}>
                {formatNumber(
                  runtime.response &&
                    runtime.response.targetVersion > server.version
                    ? runtime.response.targetVersion
                    : server.version,
                  language
                )}
              </InformationField>
              {server.agentId && (
                <>
                  <InformationField label={t("common.appliedConfigVersion")}>
                    {runtime.response?.runtime
                      ? formatNumber(
                          runtime.response.runtime.appliedVersion,
                          language
                        )
                      : t("common.notReported")}
                  </InformationField>
                  <InformationField
                    label={t("connector.attemptedConfigVersion")}
                  >
                    {runtime.response?.runtime
                      ? formatNumber(
                          runtime.response.runtime.attemptedVersion,
                          language
                        )
                      : t("common.notReported")}
                  </InformationField>
                  <InformationField label={t("common.reportedAt")}>
                    {formatTimestamp(
                      runtime.response?.receivedAtMs ?? 0n,
                      language
                    ) ?? t("common.notReported")}
                  </InformationField>
                </>
              )}
            </InformationFields>
          </ResourceDetails>
        </TabsContent>
        <TabsContent value="configuration" keepMounted>
          <div className="flex flex-col gap-4">
            {edit.stale && (
              <p role="status" className="text-ui color-warning">
                {t("edit.savedChanged")}
              </p>
            )}
            {settingsDirty && (
              <p role="status" className="text-ui color-warning">
                {t("ingress.dirtyActions")}
              </p>
            )}
            <FRPServerEditor
              key={edit.revision}
              values={edit.draft}
              onChange={edit.setDraft}
              pending={pending}
              creation={false}
              dirty={edit.dirty}
              onSubmit={async (candidate) => {
                if (
                  settingsDirty ||
                  client.isMutating({
                    mutationKey: frpServerMutationKey(server.frpServerId),
                  })
                )
                  return
                const origin = $session.get()
                const response = await mutation.mutateAsync({
                  action: "update",
                  request: buildFRPServerUpdateRequest(
                    edit.baseline,
                    candidate
                  ),
                })
                if (!isSessionCurrent(origin)) return
                if (!("server" in response) || !response.server)
                  throw Error("Missing updated public gateway")
                edit.commit(response.server)
              }}
            />
          </div>
        </TabsContent>
        <TabsContent value="settings" keepMounted>
          <div className="flex flex-col gap-4">
            {edit.dirty && (
              <p role="status" className="text-ui color-warning">
                {t("ingress.dirtyActions")}
              </p>
            )}
            <FRPServerSettings
              server={server}
              active={tab === "settings"}
              refreshEpoch={refreshEpoch}
              pending={pending}
              canMutate={!edit.dirty && !error}
              // 配置页签有未提交修改时，本页签顶部已经显示了提示，这里只补刷新失败
              blockedReason={getBlockedReason(t, { error, dirty: false })}
              onDirtyChange={setSettingsDirty}
              onUpdate={update}
              onDelete={async () => {
                const origin = $session.get()
                if (
                  client.isMutating({
                    mutationKey: frpServerMutationKey(server.frpServerId),
                  })
                )
                  return
                await mutation.mutateAsync({
                  action: "delete",
                  request: DeleteFRPServerRequest.create({
                    frpServerId: server.frpServerId,
                    expectedVersion: server.version,
                  }),
                })
                if (isSessionCurrent(origin)) {
                  client.removeQueries({
                    queryKey: ["frpServers", server.frpServerId],
                  })
                  notifySuccess(t("edit.deleted", { name: server.name }))
                  void navigate(back.to)
                }
              }}
            />
          </div>
        </TabsContent>
      </Tabs>
    </PageLayout>
  )
}
