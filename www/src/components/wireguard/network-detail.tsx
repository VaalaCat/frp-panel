import { getReturnTarget } from "@/lib/return-path"
import type { ReturnTarget } from "@/lib/return-path"
import { useState } from "react"
import { useStore } from "@nanostores/react"
import { Link, useLocation, useNavigate, useSearchParams } from "react-router"
import { useTranslation } from "react-i18next"
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { PlusIcon, RefreshCwIcon } from "lucide-react"
import {
  networkDetailOptions,
  wireguardMutationOptions,
} from "@/lib/query/wireguard"
import { $session } from "@/lib/api/session"
import { detailRefetchInterval } from "@/lib/query/client"
import type { Network } from "@/lib/pb/types_wg"
import { DetailPageState } from "@/components/base/detail-page-state"
import { PageLayout } from "@/components/base/page-layout"
import { entityIcons } from "@/lib/entity-icons"
import { RequestError } from "@/components/base/request-error"
import { DangerZone } from "@/components/base/danger-zone"
import { OverviewSection } from "@/components/base/detail-overview"
import {
  InformationField,
  InformationFields,
} from "@/components/base/basic-information"
import { Button } from "@/components/ui/button"
import { Skeleton } from "@/components/ui/skeleton"
import { Tabs, TabsList, TabsTrigger, TabsContent } from "@/components/ui/tabs"
import { ScrollableTabsList } from "@/components/base/scrollable-tabs-list"
import { NetworkEditor } from "./network-editor"
import { NetworkDelete } from "./network-list"
import { InterfaceList } from "./interface-list"
import { ConnectionList } from "./connection-list"
import { useNetworkData } from "./network-data"
import { NetworkGeoTopology } from "./network-geo-topology"
import { NetworkTopology } from "./network-topology"
import { RouteEvents } from "./route-events"
const tabLabels = {
  overview: "wg.overview",
  interfaces: "wg.interfaces",
  connections: "wg.connections",
  events: "wg.events",
  configuration: "wg.configuration",
  settings: "wg.settings",
} as const

export function NetworkDetail() {
  const { t } = useTranslation()
  const { user } = useStore($session)
  const [params] = useSearchParams()
  const id = params.get("id") ?? ""
  const back = getReturnTarget(params.get("returnTo"), "/wireguard")
  const query = useQuery({
    ...networkDetailOptions(id),
    refetchInterval: detailRefetchInterval,
  })
  return (
    <DetailPageState
      icon={entityIcons.network}
      id={id}
      title={t("wg.network")}
      entity={t("entities.network.name")}
      back={back}
      missingIdText={t("wg.networkMissingId")}
      query={query}
    >
      {(network) => (
        <NetworkDetailContent
          key={`${user?.tenantID}:${user?.userID}:${id}`}
          id={id}
          network={network}
          back={back}
          fetching={query.isFetching}
          error={query.error}
          refresh={() => void query.refetch()}
        />
      )}
    </DetailPageState>
  )
}

function NetworkDetailContent({
  id,
  network,
  back,
  fetching,
  error,
  refresh,
}: {
  id: string
  network: Network
  back: ReturnTarget
  fetching: boolean
  error: unknown
  refresh: () => void
}) {
  const [params, setParams] = useSearchParams()
  const location = useLocation()
  const { t } = useTranslation()
  const client = useQueryClient()
  const navigate = useNavigate()
  const tab = params.get("tab") || "overview"
  const data = useNetworkData(
    id,
    ["overview", "connections"].includes(tab),
    ["overview", "interfaces", "connections"].includes(tab)
  )
  const mutation = useMutation(wireguardMutationOptions(client))
  const [deleting, setDeleting] = useState(false)
  const [editorDirty, setEditorDirty] = useState(false)
  // 等成员和连线查询都完成后再挂载拓扑图，避免首次渲染先按零连线排成网格并被交互状态缓存。
  const topologyReady =
    !!data.members.data &&
    !data.links.isPending &&
    (!data.members.data.length ||
      (!data.planned.isPending && !data.candidates.isPending))
  return (
    <PageLayout
      icon={entityIcons.network}
      title={network.name || t("wg.network")}
      back={back}
      actions={
        <>
          <Button
            variant="outline"
            disabled={fetching || data.members.isFetching}
            onClick={() => {
              refresh()
              void data.refresh()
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
        <div className="flex min-w-0 flex-wrap items-start justify-between gap-2">
          <ScrollableTabsList>
            {Object.entries(tabLabels).map(([value, label]) => (
              <TabsTrigger key={value} value={value}>
                {t(label)}
              </TabsTrigger>
            ))}
          </ScrollableTabsList>
          {tab === "interfaces" && (
            <Button
              nativeButton={false}
              render={
                <Link
                  to={`/wireguard/interfaces/create?networkId=${id}&returnTo=${encodeURIComponent(location.pathname + location.search)}`}
                />
              }
            >
              <PlusIcon data-icon="inline-start" />
              {t("wg.createInterface")}
            </Button>
          )}
        </div>
        <TabsContent value="overview" keepMounted>
          {data.error && (
            <RequestError
              error={data.error}
              onRetry={() => void data.refresh()}
            />
          )}
          {topologyReady ? (
            <Tabs defaultValue="geographic">
              <TabsList aria-label={t("wg.topology")}>
                <TabsTrigger value="geographic">{t("geo.view")}</TabsTrigger>
                <TabsTrigger value="logical">
                  {t("geo.logicalView")}
                </TabsTrigger>
              </TabsList>
              <TabsContent value="geographic" keepMounted>
                <NetworkGeoTopology
                  members={data.displayMembers}
                  agents={data.agents.data}
                  pairs={data.pairs}
                  planned={data.planned.data}
                />
              </TabsContent>
              <TabsContent value="logical">
                <NetworkTopology
                  networkId={id}
                  members={data.displayMembers}
                  pairs={data.pairs}
                  planned={data.planned.data}
                />
              </TabsContent>
            </Tabs>
          ) : (
            <Skeleton className="h-64 w-full" />
          )}
        </TabsContent>
        <TabsContent value="interfaces">
          <InterfaceList networkId={id} active={tab === "interfaces"} />
        </TabsContent>
        <TabsContent value="connections">
          {data.error && (
            <RequestError
              error={data.error}
              onRetry={() => void data.refresh()}
            />
          )}
          <ConnectionList
            networkId={id}
            members={data.displayMembers}
            pairs={data.pairs}
          />
        </TabsContent>
        <TabsContent value="events">
          <RouteEvents networkId={id} />
        </TabsContent>
        <TabsContent value="configuration" keepMounted>
          <NetworkEditor
            key={id}
            saved={network}
            active={tab === "configuration"}
            pending={mutation.isPending}
            onDirtyChange={setEditorDirty}
            onSubmit={async (network) => {
              await mutation.mutateAsync({
                action: "updateNetwork",
                network,
              })
              return client.ensureQueryData(networkDetailOptions(id))
            }}
          />
        </TabsContent>
        <TabsContent value="settings" className="flex min-w-0 flex-col gap-4">
          <OverviewSection title={t("wg.network")}>
            <InformationFields>
              <InformationField label="ID">{network.uuid}</InformationField>
              <InformationField label={t("wg.cidr")}>
                {network.cidr}
              </InformationField>
            </InformationFields>
          </OverviewSection>
          <DangerZone
            description={t("wg.networkDeleteHelp")}
            actionLabel={t("wg.deleteNetwork")}
            disabled={editorDirty}
            disabledReason={t("ingress.dirtyActions")}
            onAction={() => setDeleting(true)}
          />
        </TabsContent>
      </Tabs>
      {deleting && (
        <NetworkDelete
          network={network}
          onClose={() => setDeleting(false)}
          onDeleted={() => void navigate(back.to)}
        />
      )}
    </PageLayout>
  )
}
