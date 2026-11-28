import { useState } from "react"
import { Link, useSearchParams, useLocation, useNavigate } from "react-router"
import { useStore } from "@nanostores/react"
import { useTranslation } from "react-i18next"
import { useQuery, useQueryClient } from "@tanstack/react-query"
import { PlusIcon, RefreshCwIcon } from "lucide-react"
import { $session } from "@/lib/api/session"
import { frpClientDetailOptions } from "@/lib/query/frp-client"
import { useFRPRuntime } from "@/lib/query/frp-runtime"
import { frpServerDetailOptions } from "@/lib/query/frp-server"
import { detailRefetchInterval } from "@/lib/query/client"
import { usePageVisible } from "@/lib/query/visibility"
import { refreshResourceQueries } from "@/lib/query/resource-refresh"
import {
  getPathAfterConnectorReclaimed,
  getReturnTarget,
} from "@/lib/return-path"
import type { ReturnTarget } from "@/lib/return-path"
import { FRPConfigMode } from "@/lib/pb/types_frp"
import { desiredStateKey } from "@/lib/resource-status"
import type { FRPClientInfo } from "@/lib/pb/types_frp"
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
import { Badge } from "@/components/ui/badge"
import {
  InformationFields,
  InformationField,
} from "@/components/base/basic-information"
import { UnsavedChangesGuard } from "@/components/base/unsaved-changes-guard"
import { CopyButton } from "@/components/base/copy-button"
import { RequestError } from "@/components/base/request-error"
import { Button } from "@/components/ui/button"
import { Tabs, TabsTrigger, TabsContent } from "@/components/ui/tabs"
import { ScrollableTabsList } from "@/components/base/scrollable-tabs-list"
import { FRPRuntime } from "./frp-runtime"
import { FRPClientConfiguration } from "./frp-client-configuration"
import { ServiceList } from "@/components/service/service-list"
import { FRPClientVisitors } from "./frp-client-visitors"
import { FRPClientSettings } from "./frp-client-settings"
import { FRPResourceGraph } from "./frp-resource-graph"
import { connectorProxiesPath } from "@/lib/frp-visitor"

export function FRPClientDetail() {
  const { t } = useTranslation()
  const { user } = useStore($session)
  const [params] = useSearchParams()
  const visible = usePageVisible()
  const id = params.get("id") ?? ""
  const back = getReturnTarget(params.get("returnTo"), "/frp/clients")
  const detail = useQuery({
    ...frpClientDetailOptions(id),
    enabled: !!id && visible,
    refetchInterval: detailRefetchInterval,
  })
  return (
    <DetailPageState
      icon={entityIcons.connector}
      id={id}
      title={t("connector.detailTitle")}
      entity={t("entities.connector.name")}
      back={back}
      missingIdText={t("connector.missingId")}
      query={{
        data: detail.data?.client,
        error: detail.error,
        refetch: detail.refetch,
      }}
    >
      {(client) => (
        <FRPClientDetailView
          key={`${user?.tenantID}:${user?.userID}:${id}`}
          client={client}
          back={back}
          error={detail.error}
          fetching={detail.isFetching}
        />
      )}
    </DetailPageState>
  )
}

function FRPClientDetailView({
  client,
  back,
  error,
  fetching,
}: {
  client: FRPClientInfo
  back: ReturnTarget
  error: unknown
  fetching: boolean
}) {
  const { t, i18n } = useTranslation()
  const queryClient = useQueryClient()
  const language = i18n.resolvedLanguage as Locale
  const [params, setParams] = useSearchParams()
  const navigate = useNavigate()
  const location = useLocation()
  const requestedTab = params.get("tab") ?? "overview"
  const tab = [
    "configuration",
    "settings",
    ...(client.configMode === FRPConfigMode.FRP_CONFIG_MODE_STRUCTURED
      ? ["proxies"]
      : []),
  ].includes(requestedTab)
    ? requestedTab
    : "overview"
  // 在服务页签创建服务后，回到这个页签
  const proxiesTab = connectorProxiesPath(location, client.frpClientId)
  const [configurationDirty, setConfigurationDirty] = useState(false)
  const [settingsDirty, setSettingsDirty] = useState(false)
  const [childrenDirty, setChildrenDirty] = useState(false)
  const visible = usePageVisible()
  const raw = client.configMode === FRPConfigMode.FRP_CONFIG_MODE_RAW
  const gateway = useQuery({
    ...frpServerDetailOptions(client.frpServerId ?? ""),
    enabled: visible && !!client.frpServerId,
  })
  const runtime = useFRPRuntime(client, visible && !error)
  function refreshDetails() {
    void refreshResourceQueries(queryClient)
  }
  return (
    <PageLayout
      icon={entityIcons.connector}
      title={client.name}
      titleExtra={
        client.agentId ? (
          <FRPRuntime runtime={runtime} />
        ) : (
          <Badge variant="outline">{t("connector.external")}</Badge>
        )
      }
      back={back}
      actions={
        <Button
          variant="outline"
          disabled={fetching || runtime.isFetching}
          onClick={refreshDetails}
        >
          <RefreshCwIcon data-icon="inline-start" />
          {t("common.actions.refresh")}
        </Button>
      }
    >
      <UnsavedChangesGuard
        dirty={configurationDirty || settingsDirty || childrenDirty}
        enabled={!!$session.get().user}
      />
      {!!error && <RequestError error={error} onRetry={refreshDetails} />}
      {!!runtime.agentError && (
        <RequestError error={runtime.agentError} onRetry={refreshDetails} />
      )}
      {!!gateway.error && (
        <RequestError error={gateway.error} onRetry={refreshDetails} />
      )}
      {!!runtime.runtimeError && (
        <RequestError error={runtime.runtimeError} onRetry={refreshDetails} />
      )}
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
          {!raw && (
            <TabsTrigger value="proxies">{t("connector.children")}</TabsTrigger>
          )}
          <TabsTrigger value="settings">{t("navigation.settings")}</TabsTrigger>
        </ScrollableTabsList>
        <TabsContent
          value="overview"
          keepMounted
          className="flex min-w-0 flex-col gap-4"
        >
          <FRPResourceGraph
            gateways={gateway.data?.server ? [gateway.data.server] : []}
            connectors={[client]}
            current={{ kind: "connector", id: client.frpClientId }}
            active={visible && tab === "overview" && !error}
          />
          <OverviewSection title={t("agent.instances.runtime")}>
            <InformationFields>
              <InformationField label={t("agent.instances.runtime")}>
                {client.agentId ? (
                  <FRPRuntime runtime={runtime} />
                ) : (
                  t("connector.externalRuntimeHint")
                )}
              </InformationField>
              {client.agentId && (
                <InformationField label={t("agent.columns.desiredState")}>
                  {t(desiredStateKey(client.desiredState))}
                </InformationField>
              )}
            </InformationFields>
            {runtime.diagnostics.map((message, index) => (
              <p key={index} className="wrap-anywhere color-destructive">
                {message}
              </p>
            ))}
          </OverviewSection>
          <ResourceDetails>
            <InformationFields>
              <InformationField label={t("connector.id")}>
                <div className="flex min-w-0 items-center gap-2">
                  <span className="min-w-0 wrap-anywhere">
                    {client.frpClientId}
                  </span>
                  <CopyButton
                    value={client.frpClientId}
                    label={t("common.actions.copyLabel", {
                      label: t("connector.id"),
                    })}
                  />
                </div>
              </InformationField>
              <InformationField label={t("connector.mode")}>
                {t(raw ? "configuration.manual" : "connector.formMode")}
              </InformationField>
            </InformationFields>
            {client.agentId && (
              <InformationFields>
                <InformationField label={t("common.targetConfigVersion")}>
                  {formatNumber(
                    runtime.response &&
                      runtime.response.targetVersion > client.version
                      ? runtime.response.targetVersion
                      : client.version,
                    language
                  )}
                </InformationField>
                <InformationField label={t("common.appliedConfigVersion")}>
                  {runtime.response?.runtime
                    ? formatNumber(
                        runtime.response.runtime.appliedVersion,
                        language
                      )
                    : t("common.notReported")}
                </InformationField>
                <InformationField label={t("connector.attemptedConfigVersion")}>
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
              </InformationFields>
            )}
          </ResourceDetails>
        </TabsContent>
        <TabsContent value="configuration" keepMounted>
          <FRPClientConfiguration
            client={client}
            active={visible && tab === "configuration"}
            canMutate={!error && visible && !settingsDirty && !childrenDirty}
            onDirtyChange={setConfigurationDirty}
          />
        </TabsContent>
        {!raw && (
          <TabsContent
            value="proxies"
            keepMounted
            className="flex min-w-0 flex-col gap-6"
          >
            <section className="flex min-w-0 flex-col gap-3">
              <div className="flex items-center justify-between gap-2">
                <h2 className="text-section">{t("service.title")}</h2>
                <Button
                  nativeButton={false}
                  render={
                    <Link
                      to={`/services/create?clientId=${encodeURIComponent(client.frpClientId)}&returnTo=${encodeURIComponent(proxiesTab)}`}
                    />
                  }
                >
                  <PlusIcon data-icon="inline-start" />
                  {t("service.create")}
                </Button>
              </div>
              <ServiceList
                clientId={client.frpClientId}
                embedded
                active={visible && tab === "proxies"}
                queryPrefix="services."
                onConnectorReclaimed={() =>
                  void navigate(
                    getPathAfterConnectorReclaimed(back.to, "/services")
                  )
                }
              />
            </section>
            <FRPClientVisitors
              client={client}
              active={visible && tab === "proxies"}
              disabledReason={
                error ? t("edit.refreshFailedBlocked") : undefined
              }
              onDirtyChange={setChildrenDirty}
            />
          </TabsContent>
        )}
        <TabsContent value="settings" keepMounted>
          <FRPClientSettings
            client={client}
            active={tab === "settings"}
            back={back}
            canMutate={
              !error && visible && !configurationDirty && !childrenDirty
            }
            blockedReason={getBlockedReason(t, {
              error,
              dirty: configurationDirty || childrenDirty,
            })}
            onDirtyChange={setSettingsDirty}
          />
        </TabsContent>
      </Tabs>
    </PageLayout>
  )
}
