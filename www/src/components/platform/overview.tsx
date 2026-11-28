import { useState } from "react"
import { useQuery } from "@tanstack/react-query"
import {
  Activity,
  CircleAlert,
  Info,
  PlusIcon,
  RefreshCwIcon,
} from "lucide-react"
import { Link, useLocation, useSearchParams } from "react-router"
import { useTranslation } from "react-i18next"
import { PageLayout } from "@/components/base/page-layout"
import { RequestError } from "@/components/base/request-error"
import { Button } from "@/components/ui/button"
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from "@/components/ui/popover"
import { Skeleton } from "@/components/ui/skeleton"
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group"
import { formatTimestamp, type Locale } from "@/i18n"
import { entityIcons } from "@/lib/entity-icons"
import type { GetPlatformOverviewResponse } from "@/lib/pb/api_user"
import {
  overviewAttention,
  overviewKPIs,
  overviewRange,
  overviewSlowWGLinks,
} from "@/lib/platform-overview"
import {
  overviewSnapshotOptions,
  overviewTrafficOptions,
} from "@/lib/query/platform"
import { usePageVisible } from "@/lib/query/visibility"
import { OverviewGeography } from "./overview-geography"
import { OverviewMonitoring } from "./overview-monitoring"
import { OverviewTraffic } from "./overview-traffic"

// 显示本次查询最后成功的时间，失败后的旧快照用空心点区分。
function SnapshotTime({ time, stale }: { time: string; stale: boolean }) {
  const { t } = useTranslation()
  // 1. 同步向读屏提供状态，时间只显示一次。
  return (
    <span className="inline-flex items-center gap-2 text-ui color-muted tabular-nums">
      <span
        aria-hidden
        className={`size-2 rounded-full border ${stale ? "border-current" : "border-success bg-success"}`}
      />
      {stale && <span className="sr-only">{t("metrics.stale")}</span>}
      <time>{time}</time>
    </span>
  )
}

const kpiCell = "flex min-w-0 flex-col items-start gap-1 bg-card p-3"
const kpiLabel = "flex items-center gap-2 text-ui color-muted"
const attentionLabels = {
  offline: "platform.overview.longOffline",
  waiting: "agent.connection.waiting",
  behind: "platform.overview.behindMaster",
} as const
const panelHeader =
  "flex items-center gap-2 border-b bg-muted/40 px-3 py-2 text-section"

function OverviewKPIs({ data }: { data: GetPlatformOverviewResponse }) {
  const { t, i18n } = useTranslation()
  const [agentDetailsOpen, setAgentDetailsOpen] = useState(false)
  const { agents, wireguard, frp, attention } = overviewKPIs(data, false)
  const format = new Intl.NumberFormat(i18n.language).format
  const agentDetails = [
    ["agent.connection.offline", agents.offline],
    ["agent.connection.waiting", agents.waiting],
    ["common.unknown", agents.unknown],
  ] as const
  const frpDetails = [
    ["ingress.title", frp.runningServers, frp.servers, "/frp/servers"],
    ["connector.title", frp.runningClients, frp.clients, "/frp/clients"],
    ["worker.title", frp.runningWorkers, frp.workers, "/workers"],
  ] as const

  return (
    <div className="grid grid-cols-2 gap-px border bg-border @min-[40rem]/overview:grid-cols-4">
      <Popover open={agentDetailsOpen} onOpenChange={setAgentDetailsOpen}>
        <PopoverTrigger
          openOnHover
          delay={150}
          className={`${kpiCell} cursor-pointer text-left focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-ring`}
          onFocus={(event) => {
            if (event.currentTarget.matches(":focus-visible"))
              setAgentDetailsOpen(true)
          }}
        >
          <span className="flex w-full items-start justify-between gap-1">
            <span className={kpiLabel}>
              <entityIcons.node aria-hidden className="size-4 shrink-0" />
              {t("platform.overview.onlineNodes")}
            </span>
            <Info aria-hidden className="mt-0.5 size-3 shrink-0 color-muted" />
          </span>
          <span className="flex flex-wrap items-baseline gap-x-1 tabular-nums">
            <span className="text-metric color-success">
              {format(agents.online)}
            </span>
            <span className="text-ui color-muted">
              / {format(agents.total)}
            </span>
          </span>
        </PopoverTrigger>
        <PopoverContent
          align="start"
          initialFocus={false}
          aria-label={t("platform.overview.onlineNodes")}
          className="w-fit min-w-40 border shadow-sm ring-0"
        >
          <dl className="grid grid-cols-[1fr_auto] gap-x-3 gap-y-1 tabular-nums">
            {agentDetails.map(([key, count]) => (
              <div className="contents" key={key}>
                <dt>{t(key)}</dt>
                <dd className="text-right">{format(count)}</dd>
              </div>
            ))}
          </dl>
          <Link to="/agents" className="w-fit text-link">
            {t("agent.title")}
          </Link>
        </PopoverContent>
      </Popover>
      <div className={kpiCell}>
        <Link to="/wireguard" className={kpiLabel}>
          <entityIcons.network aria-hidden className="size-4 shrink-0" />
          <span className="text-link">{t("wg.networks")}</span>
        </Link>
        <span className="text-metric tabular-nums">
          {format(wireguard.networks)}
        </span>
        <span className="text-ui color-muted tabular-nums">
          {t("platform.overview.runningInterfaces", {
            running: format(wireguard.runningInterfaces),
            total: format(wireguard.interfaces),
          })}
        </span>
      </div>
      <div className={kpiCell}>
        <span className={kpiLabel}>
          <entityIcons.service aria-hidden className="size-4 shrink-0" />
          {t("platform.overview.frpResources")}
        </span>
        <Link
          to="/services"
          className="flex flex-wrap items-baseline gap-x-1 text-link tabular-nums"
        >
          <span className="text-metric">{format(frp.services)}</span>
          <span className="text-ui">{t("service.title")}</span>
        </Link>
        <div className="flex flex-wrap gap-x-2 gap-y-1 text-ui tabular-nums">
          {frpDetails.map(([key, running, total, to]) => {
            const count = t("platform.overview.runningCount", {
              running: format(running),
              total: format(total),
            })
            return (
              <Link key={key} to={to} title={count} className="text-link">
                {t(key)}{" "}
                <span aria-hidden="true">
                  {format(running)}/{format(total)}
                </span>
                <span className="sr-only"> {count}</span>
              </Link>
            )
          })}
        </div>
      </div>
      <div className={kpiCell}>
        <span className={kpiLabel}>
          <CircleAlert aria-hidden className="size-4 shrink-0" />
          {t("platform.overview.attention")}
        </span>
        <span
          className={`text-metric tabular-nums ${attention ? "color-warning" : ""}`}
        >
          {format(attention)}
        </span>
      </div>
    </div>
  )
}

function OverviewExceptions({ data }: { data: GetPlatformOverviewResponse }) {
  const { t, i18n } = useTranslation()
  const attention = overviewAttention(data)
  const links = overviewSlowWGLinks(data.wgLinks)
  const agentNames = new Map(
    data.agents.map(({ agentId, name }) => [agentId, name || agentId])
  )
  const format = new Intl.NumberFormat(i18n.language).format

  return (
    <div className="grid min-w-0 gap-4 @min-[60rem]/overview:grid-cols-2">
      <section className="min-w-0 border bg-card">
        <h2 className={panelHeader}>
          <CircleAlert aria-hidden className="size-4 shrink-0 color-muted" />
          {t("platform.overview.attention")}
        </h2>
        {attention.length ? (
          <ul className="max-h-56 divide-y overflow-y-auto">
            {attention.map(({ agent, reason }) => (
              <li key={agent.agentId}>
                <Link
                  to={`/agents/detail?id=${encodeURIComponent(agent.agentId)}`}
                  className="flex min-w-0 items-center justify-between gap-3 px-3 py-2 text-table hover:bg-muted/40 focus-visible:-outline-offset-2"
                >
                  <span
                    className="min-w-0 truncate text-link"
                    title={agent.name || agent.agentId}
                  >
                    {agent.name || agent.agentId}
                  </span>
                  <span className="shrink-0 text-right text-ui color-muted">
                    {t(attentionLabels[reason])}
                  </span>
                </Link>
              </li>
            ))}
          </ul>
        ) : (
          <p className="px-3 py-2 text-ui color-muted">
            {t("platform.overview.noAttention")}
          </p>
        )}
      </section>
      <section className="min-w-0 border bg-card">
        <h2 className={panelHeader}>
          <Activity aria-hidden className="size-4 shrink-0 color-muted" />
          {t("platform.overview.slowLinks")}
        </h2>
        {links.length ? (
          <ul className="divide-y">
            {links.map(
              ({
                networkId,
                fromAgentId,
                toAgentId,
                unreachable,
                latencyMs,
              }) => {
                const from = agentNames.get(fromAgentId) ?? fromAgentId
                const to = agentNames.get(toAgentId) ?? toAgentId
                return (
                  <li
                    key={JSON.stringify([networkId, fromAgentId, toAgentId])}
                    className="flex min-w-0 items-center justify-between gap-3 px-3 py-2 text-table"
                  >
                    <span className="truncate" title={`${from} ↔ ${to}`}>
                      {from} ↔ {to}
                    </span>
                    <span
                      className={`shrink-0 tabular-nums ${unreachable ? "color-destructive" : ""}`}
                    >
                      {unreachable
                        ? t("platform.overview.unreachable")
                        : `${format(latencyMs)} ms`}
                    </span>
                  </li>
                )
              }
            )}
          </ul>
        ) : (
          <p className="px-3 py-2 text-ui color-muted">
            {t("platform.overview.noSlowLinks")}
          </p>
        )}
      </section>
    </div>
  )
}

// PlatformOverview 独立加载所选窗口的流量与最新运行快照。
export function PlatformOverview() {
  const { t, i18n } = useTranslation()
  const language = i18n.resolvedLanguage as Locale
  const [params, setParams] = useSearchParams()
  const location = useLocation()
  // 1. 按 URL 中的日期范围查询流量，快照独立刷新。
  const days = params.get("days") === "30" ? 30 : 7
  const range = overviewRange(days, new Date())
  const visible = usePageVisible()
  const traffic = useQuery(overviewTrafficOptions(range, visible))
  const snapshot = useQuery(overviewSnapshotOptions(visible))
  const snapshotTime =
    snapshot.data && formatTimestamp(snapshot.data.capturedAtMs, language)
  const trafficTime = formatTimestamp(BigInt(traffic.dataUpdatedAt), language)
  const loading = (
    <Skeleton
      role="status"
      aria-label={t("platform.loading")}
      className="h-24 w-full"
    />
  )

  // 2. 保留最近一次成功的结果，分别展示错误和重试入口。
  return (
    <PageLayout
      title={t("navigation.overview")}
      actions={
        <Button
          variant="outline"
          disabled={traffic.isFetching && snapshot.isFetching}
          onClick={() => {
            void traffic.refetch()
            void snapshot.refetch()
          }}
        >
          <RefreshCwIcon data-icon="inline-start" />
          {t("common.actions.refresh")}
        </Button>
      }
    >
      <div className="@container/overview flex min-w-0 flex-col gap-4">
        <header className="flex flex-wrap items-baseline justify-between gap-2">
          <h2 className="text-section">
            {t(
              snapshot.data && snapshot.isError
                ? "platform.overview.previous"
                : "platform.overview.current"
            )}
          </h2>
          {snapshotTime && (
            <SnapshotTime time={snapshotTime} stale={snapshot.isError} />
          )}
        </header>
        {snapshot.isPending && loading}
        {snapshot.isError && (
          <RequestError
            error={snapshot.error}
            onRetry={() => void snapshot.refetch()}
          />
        )}
        {snapshot.data && (
          <>
            <OverviewKPIs data={snapshot.data} />
            {!snapshot.data.agents.length && (
              <div className="flex flex-wrap gap-2">
                <Button
                  nativeButton={false}
                  render={<Link to="/agents?dialog=join" />}
                >
                  <PlusIcon data-icon="inline-start" />
                  {t("agentAccess.join")}
                </Button>
                <Button
                  variant="outline"
                  nativeButton={false}
                  render={<Link to="/agents?dialog=create" />}
                >
                  <PlusIcon data-icon="inline-start" />
                  {t("agent.create.action")}
                </Button>
              </div>
            )}
            <OverviewGeography
              agents={snapshot.data.agents}
              wgLinks={snapshot.data.wgLinks}
              clients={snapshot.data.clients}
              servers={snapshot.data.servers}
              masterLocation={snapshot.data.masterLocation}
              masterVersion={snapshot.data.masterVersion}
            />
            <OverviewExceptions data={snapshot.data} />
          </>
        )}
        <div className="grid min-w-0 items-start gap-4 @min-[60rem]/overview:grid-cols-2">
          {snapshot.data && (
            <OverviewMonitoring
              data={snapshot.data}
              historical={snapshot.isError}
              snapshotMs={
                Number(snapshot.data.capturedAtMs) || snapshot.dataUpdatedAt
              }
            />
          )}
          <section className="@container/traffic flex min-w-0 flex-col gap-2 border bg-card">
            <header className="flex flex-wrap items-center justify-between gap-2 border-b bg-muted/40 px-3 py-2">
              <div className="flex flex-wrap items-baseline gap-x-3 gap-y-1">
                <h2 className="text-section">
                  {t("platform.overview.traffic")}
                </h2>
                <span className="text-ui color-muted tabular-nums">
                  {range.startDay} — {range.endDay}
                </span>
              </div>
              <ToggleGroup
                variant="outline"
                spacing={0}
                aria-label={t("platform.overview.range")}
                aria-describedby="traffic-day-boundary"
                title={t("platform.overview.dailyNote")}
                value={[String(days)]}
                onValueChange={([value]) => {
                  if (!value) return
                  const next = new URLSearchParams(params)
                  if (value === "30") next.set("days", value)
                  else next.delete("days")
                  setParams(next)
                }}
              >
                {([7, 30] as const).map((n) => (
                  <ToggleGroupItem
                    className="text-ui aria-pressed:bg-primary aria-pressed:text-primary-foreground"
                    key={n}
                    value={String(n)}
                  >
                    {t("platform.overview.lastDays", { days: n })}
                  </ToggleGroupItem>
                ))}
              </ToggleGroup>
              <span className="sr-only" id="traffic-day-boundary">
                {t("platform.overview.dailyNote")}
              </span>
            </header>
            <div className="flex min-w-0 flex-col gap-2 p-3">
              {traffic.isPending && loading}
              {traffic.isError && (
                <>
                  {traffic.data && trafficTime && (
                    <SnapshotTime time={trafficTime} stale />
                  )}
                  <RequestError
                    error={traffic.error}
                    onRetry={() => void traffic.refetch()}
                  />
                </>
              )}
              {traffic.data && (
                <div
                  className={`flex min-w-0 flex-col gap-2 ${traffic.isError ? "text-muted-foreground grayscale" : ""}`}
                >
                  <OverviewTraffic
                    data={traffic.data}
                    returnTo={location.pathname + location.search}
                  />
                </div>
              )}
            </div>
          </section>
        </div>
      </div>
    </PageLayout>
  )
}
