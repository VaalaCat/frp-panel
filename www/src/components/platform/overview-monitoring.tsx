import { useLayoutEffect, useRef, useState } from "react"
import { Link, useLocation } from "react-router"
import { useTranslation } from "react-i18next"
import { ArrowDown, CircleArrowUp } from "lucide-react"
import { entityIcons } from "@/lib/entity-icons"
import {
  ResourceMetricLabel,
  ResourceUsageCell,
  ResourceUsagePanel,
} from "@/components/agent/resource-usage"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import type { GetPlatformOverviewResponse } from "@/lib/pb/api_user"
import {
  overviewLoad,
  overviewNodeTop,
  overviewTrend,
  overviewVersions,
  type OverviewNodeSort,
} from "@/lib/platform-overview"
import { cn, updateOverflowTitle } from "@/lib/utils"

type MonitoringProps = {
  data: GetPlatformOverviewResponse
  historical: boolean
  snapshotMs: number
}

const columns = [
  { metric: "cpu", label: "metrics.cpu" },
  { metric: "memory", label: "metrics.memory" },
  { metric: "disk", label: "metrics.disk" },
] as const

// AgentVersions 将在线版本和未知版本分组，标出可升级的节点。
function AgentVersions({ data }: { data: GetPlatformOverviewResponse }) {
  const { t } = useTranslation()
  // 1. 读取同一快照中的 Master 版本和节点版本分组。
  const groups = overviewVersions(data.agents, data.masterVersion)
  const unversionedLabels = {
    onlineUnknown: "metrics.onlineUnknown",
    offline: "metrics.offlineUnknown",
    unknown: "common.unknown",
  } as const

  // 2. 横条与节点总数使用相同分母，较旧版本提供节点列表入口。
  return (
    <section className="min-w-0 border bg-card">
      <h3 className="flex flex-wrap items-center gap-2 border-b bg-muted/40 px-4 py-2 text-section">
        <entityIcons.master aria-hidden className="size-4 color-muted" />
        {t("metrics.masterVersion")}
        <span className="ml-auto text-table tabular-nums">
          {data.masterVersion || "—"}
        </span>
      </h3>
      <ul className="grid gap-2 p-4 empty:hidden">
        {groups.map((group) => {
          const label =
            group.kind === "version"
              ? group.version
              : t(unversionedLabels[group.kind])
          return (
            <li
              key={
                group.kind === "version"
                  ? `version:${group.version}`
                  : group.kind
              }
              className="grid grid-cols-[minmax(0,1.4fr)_minmax(1.5rem,1fr)_auto_1.25rem] items-center gap-2 text-table"
            >
              <span className="flex min-w-0 items-center gap-2">
                {group.kind !== "version" && (
                  <span
                    aria-hidden
                    className="size-2 shrink-0 rounded-full border border-current color-muted"
                  />
                )}
                <span className="truncate" onMouseEnter={updateOverflowTitle}>
                  {label}
                </span>
              </span>
              <span aria-hidden className="h-2 bg-muted">
                <span
                  className={cn(
                    "block h-full",
                    group.kind === "version"
                      ? "bg-primary"
                      : "bg-muted-foreground/60"
                  )}
                  style={{
                    width: `${(100 * group.count) / data.agents.length}%`,
                  }}
                />
              </span>
              <span className="text-right tabular-nums">{group.count}</span>
              {group.behind && (
                <Link
                  className="grid size-5 place-items-center color-muted hover:color-default focus-visible:outline-2 focus-visible:outline-ring"
                  to="/agents"
                  title={t("metrics.upgradeAgents", {
                    version: data.masterVersion,
                  })}
                  aria-label={t("metrics.upgradeAgents", {
                    version: data.masterVersion,
                  })}
                >
                  <CircleArrowUp aria-hidden className="size-4" />
                </Link>
              )}
            </li>
          )
        })}
      </ul>
    </section>
  )
}

// TopNodes 按所选指标排名，固定节点名并将选中列滚入视野。
function TopNodes({ data, historical, snapshotMs }: MonitoringProps) {
  const { t } = useTranslation()
  const location = useLocation()
  const [metric, setMetric] = useState<OverviewNodeSort>("cpu")
  const container = useRef<HTMLDivElement>(null)
  // 1. 排名仅使用当前快照中具有该指标的在线节点。
  const rows = overviewNodeTop(data, metric, snapshotMs)
  const items = columns.map(({ metric: value, label }) => ({
    value,
    label: t(label),
  }))
  const returnTo = location.pathname + location.search

  // 2. 切换指标或重新取得样本后，定位到固定节点名右侧。
  const hasRows = rows.length > 0
  useLayoutEffect(() => {
    const viewport = container.current
    const header = viewport?.querySelector<HTMLElement>(
      `[data-metric="${metric}"]`
    )
    const first = viewport?.querySelector("th")
    if (!viewport || !header || !first) return
    const cell = header.getBoundingClientRect()
    const frame = viewport.getBoundingClientRect()
    if (cell.right > frame.right)
      viewport.scrollLeft += cell.right - frame.right
    else if (cell.left < frame.left + first.offsetWidth)
      viewport.scrollLeft += cell.left - frame.left - first.offsetWidth
  }, [metric, hasRows])

  // 3. 渲染排序控件、列高亮与共享读数单元格。
  return (
    <section className="min-w-0 border bg-card">
      <div className="flex items-center justify-between gap-2 p-4">
        <h3 className="text-section">{t("metrics.nodeTop")}</h3>
        <Select
          items={items}
          value={metric}
          onValueChange={(value) => {
            if (value) setMetric(value)
          }}
        >
          <SelectTrigger aria-label={t("metrics.sortBy")} className="text-ui">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {items.map(({ value, label }) => (
              <SelectItem key={value} value={value}>
                {label}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>
      {rows.length ? (
        <div ref={container} className="relative min-w-0 overflow-x-auto">
          <table className="w-full min-w-[34rem] table-fixed text-left text-table">
            <thead className="border-y bg-muted/40 text-ui color-muted">
              <tr>
                <th className="sticky left-0 z-10 w-[28%] bg-card px-4 py-2 font-normal">
                  {t("agent.title")}
                </th>
                {columns.map(({ metric: column }) => (
                  <th
                    key={column}
                    data-metric={column}
                    aria-sort={metric === column ? "descending" : undefined}
                    className={cn(
                      "px-3 py-2 font-normal",
                      metric === column && "bg-primary/10 color-default"
                    )}
                  >
                    <button
                      type="button"
                      onClick={() => setMetric(column)}
                      className="flex items-center gap-1 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
                    >
                      <ResourceMetricLabel metric={column} />
                      {metric === column && (
                        <ArrowDown aria-hidden className="size-3" />
                      )}
                    </button>
                  </th>
                ))}
              </tr>
            </thead>
            <tbody>
              {rows.map(({ agent, load }) => (
                <tr key={agent.agentId} className="border-b last:border-0">
                  <td className="sticky left-0 z-10 bg-card px-4 py-2">
                    <div className="flex items-start gap-2">
                      <entityIcons.node
                        aria-hidden
                        className="size-4 shrink-0 color-muted"
                      />
                      <div className="min-w-0">
                        <Link
                          className="block w-fit max-w-full truncate text-link"
                          onMouseEnter={updateOverflowTitle}
                          onFocus={updateOverflowTitle}
                          to={
                            "/agents/detail?" +
                            new URLSearchParams({ id: agent.agentId, returnTo })
                          }
                        >
                          {agent.name || t("common.notProvided")}
                        </Link>
                        <div
                          className="truncate text-ui color-muted"
                          onMouseEnter={updateOverflowTitle}
                        >
                          {agent.connection?.programVersion || "—"}
                        </div>
                      </div>
                    </div>
                  </td>
                  {columns.map(({ metric: column }) => (
                    <td
                      key={column}
                      className={cn(
                        "px-3 py-2",
                        column === metric && "bg-primary/5"
                      )}
                    >
                      <ResourceUsageCell
                        metric={column}
                        value={load}
                        freshness={historical ? "stale" : "fresh"}
                      />
                    </td>
                  ))}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      ) : (
        <p className="border-t p-4 text-ui color-muted">
          {t("metrics.noFreshNodes")}
        </p>
      )}
    </section>
  )
}

// OverviewMonitoring 以同一采集时间展示负载、节点排行和版本分布。
export function OverviewMonitoring({
  data,
  historical,
  snapshotMs,
}: MonitoringProps) {
  // 1. 汇总当前有效单机样本，按快照边界对齐趋势。
  const load = overviewLoad(data.agents, snapshotMs)
  const series = overviewTrend(data, snapshotMs)

  return (
    <div className={cn("grid min-w-0 gap-3", historical && "grayscale")}>
      <ResourceUsagePanel
        latest={load}
        series={series}
        freshness={
          historical ? "stale" : load.contributingAgents ? "fresh" : "missing"
        }
      />
      <TopNodes data={data} historical={historical} snapshotMs={snapshotMs} />
      <AgentVersions data={data} />
    </div>
  )
}
