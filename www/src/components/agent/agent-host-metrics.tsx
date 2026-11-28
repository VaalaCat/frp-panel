import { useId } from "react"
import { useTranslation } from "react-i18next"
import { useQuery } from "@tanstack/react-query"
import { Activity, Clock, Tag } from "lucide-react"
import { Card, CardContent, CardHeader } from "@/components/ui/card"
import { RequestError } from "@/components/base/request-error"
import { formatNumber, formatTimestamp, type Locale } from "@/i18n"
import { getAgentMetricsFreshness } from "@/lib/agent-metrics"
import type { AgentInfo } from "@/lib/pb/types_agent"
import {
  agentMetricsLoad,
  agentMetricsTrend,
  bucketStartMs,
} from "@/lib/platform-overview"
import { agentMetricsOptions } from "@/lib/query/agent"
import { cn } from "@/lib/utils"
import { ResourceUsagePanel } from "./resource-usage"

// formatUptime 按本地语言分组显示开机时长，保留最大的两个相邻时间单位。
function formatUptime(seconds: bigint | undefined, language: Locale) {
  // 1. 从天到秒分解时长，跳过开头的零值。
  if (seconds === undefined) return ["—"]
  let remaining = seconds
  const parts: string[] = []
  for (const [unit, length] of [
    ["day", 86_400n],
    ["hour", 3_600n],
    ["minute", 60n],
    ["second", 1n],
  ] as const) {
    const value = remaining / length
    remaining %= length
    if (value === 0n && unit !== "second") {
      if (parts.length) break
      continue
    }
    if (value > 0n || !parts.length) {
      parts.push(
        new Intl.NumberFormat(language, {
          style: "unit",
          unit,
          unitDisplay: "short",
        }).format(value)
      )
    }
    if (parts.length === 2) break
  }
  return parts
}

// AgentHostMetrics 在节点总览读取单机窗口，展示最近一次采样及趋势。
export function AgentHostMetrics({
  agent,
  active,
}: {
  agent: AgentInfo
  active: boolean
}) {
  const { t, i18n } = useTranslation()
  const language = i18n.resolvedLanguage as Locale
  const titleId = useId()

  // 1. 取该节点窗口最新的样本，在成功和失败刷新时都重算新鲜度。
  const query = useQuery(agentMetricsOptions(agent.agentId, active))
  const samples = query.data?.samples ?? []
  const sample = samples.at(-1)
  const nowMs = Math.max(query.dataUpdatedAt, query.errorUpdatedAt)
  const freshness = getAgentMetricsFreshness(agent, sample, nowMs)
  const metrics = freshness === "unknown" ? undefined : sample?.metrics
  const sampledAt = metrics?.sampledAtMs ?? 0n
  const timestamp = formatTimestamp(sampledAt, language)

  // 2. 新鲜窗口按当前时间对齐，过期窗口保留截至最后一次报告的历史。
  const endMs =
    freshness === "stale" && sample
      ? Math.min(nowMs, bucketStartMs(Number(sample.receivedAtMs)) + 30_000)
      : nowMs
  const series = query.data ? agentMetricsTrend(samples, endMs) : []
  const facts = [
    {
      label: t("metrics.load1m"),
      Icon: Activity,
      value:
        metrics?.load1M === undefined
          ? "—"
          : formatNumber(metrics.load1M, language),
      muted: freshness !== "fresh",
    },
    {
      label: t("metrics.uptime"),
      Icon: Clock,
      value: (
        <span className="inline-flex flex-wrap gap-x-1">
          {formatUptime(metrics?.uptimeSeconds, language).map((part) => (
            <span key={part} className="whitespace-nowrap">
              {part}
            </span>
          ))}
        </span>
      ),
      muted: freshness !== "fresh",
    },
    {
      label: t("metrics.agentVersion"),
      Icon: Tag,
      value: agent.connection?.programVersion || "—",
      muted: !agent.connection?.programVersion,
    },
  ]

  // 3. 采样时间跟随主机时钟，版本独立显示当前连接的报告值。
  return (
    <Card
      className="min-w-0"
      role="region"
      aria-labelledby={titleId}
      aria-busy={query.isLoading}
    >
      <CardHeader className="flex flex-row items-center justify-between gap-2">
        <h2 id={titleId} className="text-section">
          {t("metrics.hostResources")}
        </h2>
        <span className="inline-flex items-center gap-2 text-ui color-muted tabular-nums">
          <span
            aria-hidden="true"
            className={cn(
              "size-2 shrink-0 rounded-full border border-current",
              freshness === "fresh" && "bg-current color-success"
            )}
          />
          {freshness !== "fresh" && (
            <span className="sr-only">
              {t(
                freshness === "stale"
                  ? "metrics.stale"
                  : freshness === "missing"
                    ? "common.notReported"
                    : "common.unknown"
              )}
            </span>
          )}
          {timestamp ? (
            <time
              dateTime={new Date(Number(sampledAt)).toISOString()}
              title={timestamp}
            >
              {new Intl.DateTimeFormat(language, {
                timeStyle: "medium",
              }).format(Number(sampledAt))}
            </time>
          ) : (
            "—"
          )}
        </span>
      </CardHeader>
      <CardContent className="flex min-w-0 flex-col gap-4">
        {query.isError && (
          <RequestError
            error={query.error}
            onRetry={() => void query.refetch()}
          />
        )}
        <ResourceUsagePanel
          latest={agentMetricsLoad(metrics)}
          series={series}
          freshness={freshness}
        />
        <dl className="grid min-w-0 grid-cols-2 gap-2 sm:grid-cols-3">
          {facts.map(({ Icon, label, value, muted }) => (
            <div
              key={label}
              className="flex min-w-0 flex-col gap-1 border bg-card p-3"
            >
              <dt className="order-last mt-auto flex items-center gap-1 text-ui color-muted">
                <Icon aria-hidden="true" className="size-4 shrink-0" />
                {label}
              </dt>
              <dd
                className={cn(
                  "text-metric wrap-anywhere",
                  muted && "color-muted"
                )}
              >
                {value}
              </dd>
            </div>
          ))}
        </dl>
      </CardContent>
    </Card>
  )
}
