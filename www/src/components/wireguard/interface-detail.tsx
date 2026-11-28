import { getReturnTarget, parseLocalPath } from "@/lib/return-path"
import type { ReturnTarget } from "@/lib/return-path"
import { useEffect, useState } from "react"
import { useStore } from "@nanostores/react"
import { Link, useNavigate, useSearchParams } from "react-router"
import { useQuery, useMutation, useQueryClient } from "@tanstack/react-query"
import { useTranslation } from "react-i18next"
import { PlusIcon, RefreshCwIcon } from "lucide-react"
import {
  interfaceDetailOptions,
  networkDetailOptions,
  networkListOptions,
  wireguardMutationOptions,
} from "@/lib/query/wireguard"
import { agentNameOptions } from "@/lib/query/agent"
import { memberName } from "@/lib/wireguard-connections"
import { $session } from "@/lib/api/session"
import { detailRefetchInterval } from "@/lib/query/client"
import type { WireGuardConfig } from "@/lib/pb/types_wg"
import { DetailPageState } from "@/components/base/detail-page-state"
import { PageLayout } from "@/components/base/page-layout"
import { entityIcons } from "@/lib/entity-icons"
import { RequestError } from "@/components/base/request-error"
import { DangerZone } from "@/components/base/danger-zone"
import { notifySuccess } from "@/lib/notify"
import { OverviewSection } from "@/components/base/detail-overview"
import {
  InformationField,
  InformationFields,
} from "@/components/base/basic-information"
import { TagList } from "@/components/base/tag-list"
import { Tabs, TabsTrigger, TabsContent } from "@/components/ui/tabs"
import { ScrollableTabsList } from "@/components/base/scrollable-tabs-list"
import { Button } from "@/components/ui/button"
import { InterfaceAction } from "./interface-action"
import { InterfaceEditor } from "./interface-editor"
import { InterfaceAccess } from "./interface-access"
import { InterfaceRuntime } from "./interface-runtime"
import { ExternalConfig } from "./external-config"
import { ConnectionList } from "./connection-list"
import { useNetworkData } from "./network-data"
import { WGSelect } from "./controls"
const tabLabels = {
  overview: "wg.overview",
  connections: "wg.connections",
  access: "wg.access",
  configuration: "wg.configuration",
  settings: "wg.settings",
} as const

export function InterfaceDetail() {
  const { t } = useTranslation()
  const { user } = useStore($session)
  const [params] = useSearchParams()
  const id = params.get("id") ?? ""
  const query = useQuery({
    ...interfaceDetailOptions(id),
    refetchInterval: detailRefetchInterval,
  })
  const back = getReturnTarget(
    params.get("returnTo"),
    query.data
      ? `/wireguard/networks/detail?id=${query.data.networkUuid}`
      : "/wireguard"
  )
  return (
    <DetailPageState
      icon={entityIcons.interface}
      id={id}
      title={t("wg.interfaces")}
      entity={t("entities.interface.name")}
      back={back}
      missingIdText={t("wg.interfaceMissingId")}
      query={query}
    >
      {(config) => (
        <InterfaceDetailContent
          key={`${user?.tenantID}:${user?.userID}:${id}`}
          id={id}
          config={config}
          back={back}
          fetching={query.isFetching}
          error={query.error}
          refresh={() => void query.refetch()}
        />
      )}
    </DetailPageState>
  )
}

function InterfaceDetailContent({
  id,
  config,
  back,
  fetching,
  error,
  refresh,
}: {
  id: string
  config: WireGuardConfig
  back: ReturnTarget
  fetching: boolean
  error: unknown
  refresh: () => void
}) {
  const { t } = useTranslation()
  const [params, setParams] = useSearchParams()
  const tab = params.get("tab") || "overview"
  const network = useQuery(networkDetailOptions(config.networkUuid))
  const data = useNetworkData(tab === "connections" ? config.networkUuid : "")
  const agent = useQuery({
    ...agentNameOptions(config.agentId ?? ""),
    enabled: !!config.agentId,
  })
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const mutation = useMutation(wireguardMutationOptions(queryClient))
  const [action, setAction] = useState<
    "deleteInterface" | "restartInterface" | "rotateKey"
  >()
  const [editorDirty, setEditorDirty] = useState(false)
  const displayConfig = agent.data
    ? { ...config, displayName: agent.data.name }
    : config
  // 从本接口所在的网络进入时，保留「组网 › 网络名」两级。
  const backUrl = parseLocalPath(back.to)
  const fromNetwork =
    backUrl.pathname === "/wireguard/networks/detail" &&
    backUrl.searchParams.get("id") === config.networkUuid
  return (
    <PageLayout
      icon={entityIcons.interface}
      title={memberName(displayConfig)}
      back={back}
      parents={
        fromNetwork
          ? [
              { label: t("wg.title"), to: "/wireguard" },
              { label: network.data?.name || t("wg.network"), to: back.to },
            ]
          : undefined
      }
      actions={
        <>
          <Button
            variant="outline"
            disabled={fetching}
            onClick={() => {
              refresh()
              void data.refresh()
              void queryClient.invalidateQueries({
                queryKey: ["wireguard", "runtime", id],
              })
            }}
          >
            <RefreshCwIcon data-icon="inline-start" />
            {t("wg.refresh")}
          </Button>
        </>
      }
    >
      {!!error && <RequestError error={error} onRetry={refresh} />}
      <Tabs
        value={tab}
        onValueChange={(value) =>
          setParams((previous) => {
            const next = new URLSearchParams(previous)
            next.set("tab", value)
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
        <TabsContent value="overview">
          <div className="flex min-w-0 flex-col gap-4">
            <OverviewSection title={t("common.basicInformation")}>
              <InformationFields>
                <InformationField label={t("wg.type")}>
                  {t(
                    config.memberKind === "external"
                      ? "wg.external"
                      : "wg.managed"
                  )}
                </InformationField>
                <InformationField label={t("wg.interfaceName")}>
                  {config.interfaceName || "—"}
                </InformationField>
                <InformationField label={t("wg.address")}>
                  {config.localAddress}
                </InformationField>
                <InformationField label={t("wg.tags")}>
                  <TagList tags={config.tags} />
                </InformationField>
                {config.agentId && (
                  <InformationField label={t("wg.node")}>
                    <Link
                      className="text-link"
                      to={`/agents/detail?id=${encodeURIComponent(config.agentId)}`}
                    >
                      {memberName(displayConfig)}
                    </Link>
                  </InformationField>
                )}
                <InformationField label={t("wg.advertisedRoutes")}>
                  {config.advertisedRoutes.join(", ") || "—"}
                </InformationField>
              </InformationFields>
            </OverviewSection>
            <InterfaceRuntime config={displayConfig} />
            {config.memberKind === "external" && (
              <ExternalConfig
                key={String(config.confStale) + config.publicKey}
                config={config}
              />
            )}
          </div>
        </TabsContent>
        <TabsContent value="connections">
          {data.error && (
            <RequestError
              error={data.error}
              onRetry={() => void data.refresh()}
            />
          )}
          <ConnectionList
            networkId={config.networkUuid}
            members={data.displayMembers}
            pairs={data.pairs}
            interfaceId={config.id}
          />
        </TabsContent>
        <TabsContent value="access">
          <InterfaceAccess config={config} />
        </TabsContent>
        <TabsContent value="configuration" keepMounted>
          <InterfaceEditor
            key={id}
            networkId={config.networkId}
            networkUuid={config.networkUuid}
            saved={config}
            active={tab === "configuration"}
            pending={mutation.isPending}
            onDirtyChange={setEditorDirty}
            onSubmit={async (config) => {
              await mutation.mutateAsync({
                action: "updateInterface",
                config,
              })
              return queryClient.ensureQueryData(interfaceDetailOptions(id))
            }}
          />
        </TabsContent>
        <TabsContent value="settings" className="flex min-w-0 flex-col gap-4">
          <OverviewSection title={t("wg.settings")}>
            <InformationFields>
              <InformationField label="ID">{id}</InformationField>
            </InformationFields>
            <div className="flex flex-wrap gap-2">
              {config.memberKind !== "external" && (
                <Button
                  variant="outline"
                  onClick={() => setAction("restartInterface")}
                >
                  {t("wg.restart")}
                </Button>
              )}
              <Button
                variant="outline"
                disabled={
                  editorDirty ||
                  (config.memberKind === "external" && !config.privateKey)
                }
                title={
                  config.memberKind === "external" && !config.privateKey
                    ? t("wg.byokRotate")
                    : undefined
                }
                onClick={() => setAction("rotateKey")}
              >
                {t("wg.rotateKey")}
              </Button>
            </div>
            {editorDirty && (
              <p role="status" className="text-ui color-warning">
                {t("ingress.dirtyActions")}
              </p>
            )}
            {config.memberKind === "external" && !config.privateKey && (
              <p className="text-ui color-muted">{t("wg.byokRotate")}</p>
            )}
          </OverviewSection>
          <DangerZone
            description={t("wg.interfaceDeleteHelp")}
            actionLabel={t("wg.deleteInterface")}
            disabled={editorDirty}
            onAction={() => setAction("deleteInterface")}
          />
        </TabsContent>
      </Tabs>
      {action && (
        <InterfaceAction
          config={config}
          action={action}
          onClose={() => setAction(undefined)}
          onDone={() => {
            setAction(undefined)
            if (action === "deleteInterface") void navigate(back.to)
            else refresh()
          }}
        />
      )}
    </PageLayout>
  )
}
export function InterfaceCreate() {
  const { user } = useStore($session)
  return <InterfaceCreateContent key={`${user?.tenantID}:${user?.userID}`} />
}

function InterfaceCreateContent() {
  const { t } = useTranslation()
  const [params, setParams] = useSearchParams()
  const networkId = params.get("networkId") ?? ""
  const selectedNetwork = useQuery(networkDetailOptions(networkId))
  const list = useQuery(
    networkListOptions({ page: 1, pageSize: 100, keyword: "" })
  )
  const mutation = useMutation(wireguardMutationOptions(useQueryClient()))
  const navigate = useNavigate()
  const [createdTarget, setCreatedTarget] = useState<string>()
  const back = getReturnTarget(
    params.get("returnTo"),
    networkId
      ? `/wireguard/networks/detail?id=${networkId}&tab=interfaces`
      : "/wireguard"
  )
  useEffect(() => {
    if (createdTarget) void navigate(createdTarget)
  }, [createdTarget, navigate])
  return (
    <PageLayout
      title={t("wg.createInterface")}
      back={back}
      actions={
        <Button
          type="submit"
          form="interface-editor"
          disabled={mutation.isPending || !selectedNetwork.data}
        >
          <PlusIcon data-icon="inline-start" />
          {t("wg.create")}
        </Button>
      }
    >
      <WGSelect
        label={t("wg.network")}
        value={networkId}
        items={[
          { value: "", label: t("wg.selectNetwork") },
          ...(list.data?.networks ?? []).map((network) => ({
            value: network.uuid,
            label: network.name,
          })),
        ]}
        onChange={(id) =>
          setParams((previous) => {
            const next = new URLSearchParams(previous)
            next.set("networkId", String(id))
            return next
          })
        }
      />
      {list.error && (
        <RequestError error={list.error} onRetry={() => void list.refetch()} />
      )}{" "}
      {selectedNetwork.data && (
        <InterfaceEditor
          key={networkId}
          networkId={selectedNetwork.data.id}
          networkUuid={networkId}
          initialAgentId={params.get("agentId") ?? undefined}
          guard={!createdTarget}
          pending={mutation.isPending}
          onSubmit={async (config) => {
            const response = await mutation.mutateAsync({
              action: "createInterface",
              config,
            })
            const createdConfig = (
              response as import("@/lib/pb/api_wg").CreateWireGuardResponse
            ).wireguardConfig
            notifySuccess(
              t("edit.created", { name: memberName(createdConfig ?? config) })
            )
            setCreatedTarget(
              createdConfig?.uuid
                ? `/wireguard/interfaces/detail?id=${createdConfig.uuid}&returnTo=${encodeURIComponent(back.to)}`
                : back.to
            )
            return createdConfig ?? config
          }}
        />
      )}
    </PageLayout>
  )
}
