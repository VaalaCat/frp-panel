import * as React from "react"
import {
  ArrowDown,
  ArrowDownUp,
  ArrowUp,
  Cpu,
  HardDrive,
  MemoryStick,
} from "lucide-react"
import { useTranslation } from "react-i18next"
import { RingProgress } from "@/components/base/ring-progress"
import type { AgentMetricsFreshness } from "@/lib/agent-metrics"
import type { OverviewTrendPoint, ResourceLoad } from "@/lib/platform-overview"

const capacityMetrics = ["cpu", "memory", "disk"] as const
type CapacityMetric = (typeof capacityMetrics)[number]
type Metric = CapacityMetric | "network"
const metricIcons = {
  cpu: Cpu,
  memory: MemoryStick,
  disk: HardDrive,
  network: ArrowDownUp,
}
const metricLabels = {
  cpu: "metrics.cpu",
  memory: "metrics.memory",
  disk: "metrics.disk",
  network: "metrics.network",
} as const
const gibibyte = 1024 ** 3
const numberOptions = { maximumFractionDigits: 2 }
const rateUnits = ["B/s", "KiB/s", "MiB/s", "GiB/s", "TiB/s"]

// capacityReading 返回单元格与磁贴共用的百分比、核数或 GiB。
function capacityReading(metric: CapacityMetric, load: ResourceLoad) {
  // 1. CPU 核数已由数据层换算，存储容量按二进制单位展示。
  if (metric === "cpu")
    return {
      percent: load.cpuPercent,
      used: load.cpuUsedCores,
      total: load.cpuTotalCores,
    }
  const value = load[metric]
  return {
    percent: value?.percent,
    used: value && Number(value.usedBytes) / gibibyte,
    total: value && Number(value.totalBytes) / gibibyte,
  }
}

// formatReading 保留有效小数并将缺测显示为破折号。
function formatReading(value: number | undefined, language: string) {
  // 1. 零是有效值。
  return value === undefined
    ? "—"
    : value.toLocaleString(language, numberOptions)
}

// percentReading 将占比四舍五入成便于扫读的整数。
function percentReading(value: number | undefined, language: string) {
  // 1. 使用本地百分比符号与数字间距。
  return value === undefined
    ? "—"
    : (value / 100).toLocaleString(language, {
        style: "percent",
        maximumFractionDigits: 0,
      })
}

// ResourceMetricLabel 在表头和磁贴中显示统一的图标与指标名称。
export function ResourceMetricLabel({ metric }: { metric: Metric }) {
  const { t } = useTranslation()
  const Icon = metricIcons[metric]
  // 1. 允许长译名换行。
  return (
    <span className="inline-flex min-w-0 items-center gap-1">
      <Icon aria-hidden className="size-4 shrink-0" />
      {t(metricLabels[metric])}
    </span>
  )
}

// StaleDot 为旧读数增加空心状态点与读屏状态。
function StaleDot() {
  const { t } = useTranslation()
  // 1. 文本藏在视觉标记内供读屏读取。
  return (
    <span
      className="inline-flex size-2 shrink-0 rounded-full border border-current"
      title={t("metrics.stale")}
    >
      <span className="sr-only">{t("metrics.stale")}</span>
    </span>
  )
}

// ResourceUsageCell 显示百分比和已用／总量，列表与 Top 5 使用同一份排版。
export function ResourceUsageCell({
  metric,
  value,
  freshness,
}: {
  metric: CapacityMetric
  value: ResourceLoad
  freshness: AgentMetricsFreshness
}) {
  const { t, i18n } = useTranslation()
  // 1. 未确认的连接或报告不显示旧值。
  const missing = freshness === "unknown" || freshness === "missing"
  const { percent, used, total } = capacityReading(metric, value)
  if (missing || (percent === undefined && used === undefined))
    return (
      <span
        className="color-muted"
        aria-label={t(
          freshness === "unknown" ? "common.unknown" : "common.notReported"
        )}
      >
        —
      </span>
    )

  // 2. 两行数字左对齐；采样过期时保留原值。
  const unit = metric === "cpu" ? t("metrics.cores") : "GiB"
  return (
    <div
      className={`grid gap-1 text-table whitespace-nowrap tabular-nums ${freshness === "stale" ? "color-muted" : ""}`}
    >
      <span className="flex items-center gap-1 font-medium">
        {freshness === "stale" && <StaleDot />}
        {percentReading(percent, i18n.language)}
      </span>
      <span className="text-ui color-muted">
        {used !== undefined && total !== undefined
          ? `${formatReading(used, i18n.language)} / ${formatReading(total, i18n.language)} ${unit}`
          : "—"}
      </span>
    </div>
  )
}

// chartValues 提取所选资源在各采样桶的实际纵轴值。
function chartValues(metric: Metric, series: readonly OverviewTrendPoint[]) {
  // 1. 网络收发共享同一刻度，两条曲线独立保留缺口。
  if (metric === "network")
    return [
      series.map((p) => p.netRxBytesPerSecond),
      series.map((p) => p.netTxBytesPerSecond),
    ]
  return [
    series.map((p) =>
      metric === "cpu" ? p.cpuPercent : capacityReading(metric, p).used
    ),
  ]
}

// chartSegments 遇到缺测或会话变化时另起一段曲线。
function chartSegments(
  values: readonly (number | undefined)[],
  series: readonly OverviewTrendPoint[],
  ceiling: number
) {
  type Point = { x: number; y: number }
  const segments: Point[][] = []
  let current: Point[] = []
  // 1. 只有相邻且同会话的有效点可以连线。
  for (const [index, value] of values.entries()) {
    if (
      value === undefined ||
      (index > 0 && series[index - 1].sessionId !== series[index].sessionId)
    )
      current = []
    if (value === undefined) continue
    if (current.length === 0) segments.push(current)
    current.push({
      x: 2 + (996 * index) / Math.max(1, values.length - 1),
      y: 99 - 98 * Math.min(1, Math.max(0, value / ceiling)),
    })
  }
  return segments
}

// axisCeiling 为实际容量或速率选择可读的刻度上限。
function axisCeiling(max: number) {
  // 1. 使用十进制的 1、2、5 或 10 倍刻度。
  if (max <= 0) return 1
  const magnitude = 10 ** Math.floor(Math.log10(max))
  return (
    ([1, 2, 5, 10].find((step) => step * magnitude >= max) ?? 10) * magnitude
  )
}

// TrendChart 绘制趋势，鼠标、触屏和键盘均可逐桶读取时间、值与节点数。
function TrendChart({
  metric,
  series,
  stale,
}: {
  metric: Metric
  series: readonly OverviewTrendPoint[]
  stale: boolean
}) {
  const { t, i18n } = useTranslation()
  const [selected, setSelected] = React.useState<number>()
  // 1. CPU 使用固定百分比轴，网络收发和 GiB 按当前序列的峰值缩放。
  const lines = chartValues(metric, series)
  const peak = Math.max(0, ...lines.flat().map((value) => value ?? 0))
  const ceiling = metric === "cpu" ? 100 : axisCeiling(peak)
  const unit = metric === "cpu" ? "%" : metric === "network" ? "B/s" : "GiB"
  const tick = new Intl.NumberFormat(i18n.language, {
    notation: metric === "network" ? "compact" : "standard",
    maximumFractionDigits: 2,
  })
  const time = new Intl.DateTimeFormat(i18n.language, {
    hour: "2-digit",
    minute: "2-digit",
    hourCycle: "h23",
  })
  const current = selected === undefined ? undefined : series[selected]
  const cursorX = (100 * (selected ?? 0)) / Math.max(1, series.length - 1)
  const legend = [
    t("platform.overview.inbound"),
    t("platform.overview.outbound"),
  ]
  const hint =
    current && selected !== undefined
      ? [
          time.format(current.bucketMs),
          ...lines.map(
            (line, index) =>
              `${metric === "network" ? legend[index] + " " : ""}${formatReading(line[selected], i18n.language)} ${unit}`
          ),
          t("metrics.nodes", { count: current.nodeCount }),
        ].join(" · ")
      : ""

  // 2. 断线两侧各自填充，独立样本保留短线标记，真实零贴近基线。
  return (
    <div className="space-y-4 border bg-card p-4">
      <div className="flex flex-wrap items-center justify-between gap-2 text-ui">
        <span className="inline-flex items-center gap-2 font-medium">
          {t(metricLabels[metric])}
          <span className="color-muted">{unit}</span>
        </span>
        <div className="flex flex-wrap items-center gap-3 color-muted">
          {metric === "network" &&
            legend.map((label, index) => (
              <span key={label} className="inline-flex items-center gap-1">
                <i
                  className={`w-3 border-t-2 ${index ? "border-dashed border-foreground" : "border-[var(--info)]"}`}
                />
                {label}
              </span>
            ))}
          <span>{t("metrics.window")}</span>
        </div>
      </div>
      <div className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-2 gap-y-1">
        <div
          aria-hidden
          className="flex flex-col justify-between text-right text-ui color-muted tabular-nums"
        >
          {[ceiling, ceiling / 2, 0].map((n) => (
            <span key={n}>{tick.format(n)}</span>
          ))}
        </div>
        <div className="relative my-2 h-28 sm:h-32">
          {[0, 50, 100].map((y) => (
            <div
              key={y}
              aria-hidden
              className="pointer-events-none absolute inset-x-0 border-t border-dashed"
              style={{ top: `${y}%` }}
            />
          ))}
          <svg
            aria-hidden
            viewBox="0 0 1000 100"
            preserveAspectRatio="none"
            className="absolute size-full overflow-visible"
          >
            {lines.map((line, index) => (
              <g
                key={index}
                className={
                  stale
                    ? "color-muted"
                    : index
                      ? "text-foreground"
                      : "text-[var(--info)]"
                }
              >
                {chartSegments(line, series, ceiling).map((segment) => {
                  const first = segment[0],
                    last = segment[segment.length - 1]
                  const path =
                    segment.length === 1
                      ? `M${first.x - 2},${first.y}H${first.x + 2}`
                      : "M" + segment.map(({ x, y }) => `${x},${y}`).join(" L")
                  return (
                    <g key={first.x}>
                      <path
                        d={`${path} L${last.x},100 L${first.x},100 Z`}
                        fill="currentColor"
                        opacity={index ? ".07" : ".14"}
                      />
                      <path
                        d={path}
                        fill="none"
                        stroke="currentColor"
                        strokeWidth="2"
                        strokeLinejoin="round"
                        strokeLinecap="round"
                        strokeDasharray={index ? "5 4" : undefined}
                        vectorEffect="non-scaling-stroke"
                      />
                    </g>
                  )
                })}
              </g>
            ))}
          </svg>
          {current && (
            <div
              aria-hidden
              className="pointer-events-none absolute inset-y-0 border-l border-foreground/40"
              style={{ left: `${cursorX}%` }}
            />
          )}
          {series.length > 0 && (
            <input
              aria-label={`${t(metricLabels[metric])} · ${t("metrics.window")}`}
              aria-valuetext={hint || undefined}
              type="range"
              min="0"
              max={series.length - 1}
              value={selected ?? series.length - 1}
              className="absolute inset-0 size-full cursor-crosshair appearance-none bg-transparent opacity-0 focus-visible:opacity-100 focus-visible:outline-2 focus-visible:outline-ring [&::-moz-range-thumb]:opacity-0 [&::-webkit-slider-thumb]:appearance-none"
              onPointerMove={(e) => {
                const bounds = e.currentTarget.getBoundingClientRect()
                setSelected(
                  Math.min(
                    series.length - 1,
                    Math.max(
                      0,
                      Math.round(
                        ((e.clientX - bounds.left) / bounds.width) *
                          (series.length - 1)
                      )
                    )
                  )
                )
              }}
              onPointerLeave={(e) => {
                if (document.activeElement !== e.currentTarget)
                  setSelected(undefined)
              }}
              onChange={(e) => setSelected(Number(e.currentTarget.value))}
              onFocus={() => setSelected((value) => value ?? series.length - 1)}
              onBlur={() => setSelected(undefined)}
            />
          )}
          {current && (
            <div
              aria-hidden
              className={`pointer-events-none absolute top-1 z-10 max-w-full border bg-popover px-2 py-1 text-ui text-popover-foreground shadow-sm ${cursorX > 50 ? "right-0" : "left-0"}`}
            >
              {hint}
            </div>
          )}
        </div>
        {series.length > 0 && (
          <div className="col-start-2 flex justify-between text-ui color-muted tabular-nums">
            <span>{time.format(series[0].bucketMs)}</span>
            <span>{time.format(series[series.length - 1].bucketMs)}</span>
          </div>
        )}
      </div>
    </div>
  )
}

// ResourceUsagePanel 使用同一组可选指标磁贴驱动首页与单节点趋势图。
export function ResourceUsagePanel({
  latest,
  series,
  freshness,
}: {
  latest: ResourceLoad
  series: readonly OverviewTrendPoint[]
  freshness: AgentMetricsFreshness
}) {
  const { t, i18n } = useTranslation()
  const [metric, setMetric] = React.useState<Metric>("cpu")
  // 1. 同一时刻的收发速率共用单位，缺项独立显示。
  const load = freshness === "unknown" || freshness === "missing" ? {} : latest
  const rates = [load.netRxBytesPerSecond, load.netTxBytesPerSecond]
  const peakRate = Math.max(...rates.map((rate) => rate ?? 0))
  const rateUnit = Math.min(
    rateUnits.length - 1,
    Math.max(0, Math.floor(Math.log(Math.max(1, peakRate)) / Math.log(1024)))
  )
  const stale = freshness === "stale"

  // 2. 四张磁贴始终共享同一张图和选择状态。
  return (
    <div className="@container min-w-0 space-y-3">
      <div className="grid grid-cols-2 gap-2 @min-[44rem]:grid-cols-4">
        {([...capacityMetrics, "network"] as const).map((key) => {
          const selected = metric === key
          const value =
            key === "network" ? undefined : capacityReading(key, load)
          const unit =
            key === "network"
              ? rateUnits[rateUnit]
              : key === "cpu"
                ? t("metrics.cores")
                : "GiB"
          return (
            <button
              key={key}
              type="button"
              aria-pressed={selected}
              onClick={() => setMetric(key)}
              className={`flex min-w-0 flex-col items-stretch justify-between gap-3 border p-3 text-left focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring ${selected ? "border-primary bg-primary text-primary-foreground" : "bg-card hover:bg-muted/60"}`}
            >
              <span className="flex flex-wrap items-center justify-between gap-1 text-ui">
                <ResourceMetricLabel metric={key} />
                {value && (
                  <span
                    className={`flex items-center gap-1 tabular-nums ${stale ? "opacity-70" : ""}`}
                  >
                    <RingProgress
                      total={100}
                      segments={[{ value: value.percent ?? 0, className: "" }]}
                      className="size-4"
                    />
                    {percentReading(value.percent, i18n.language)}
                  </span>
                )}
                {key === "network" && (
                  <span className="opacity-80">{unit}</span>
                )}
              </span>
              <span
                className={`flex flex-wrap items-baseline gap-x-1 gap-y-0 tabular-nums ${stale ? "opacity-70" : ""}`}
              >
                {stale && <StaleDot />}
                {value ? (
                  <>
                    <span className="text-metric">
                      {formatReading(value.used, i18n.language)}
                    </span>
                    <span className="text-ui opacity-80">
                      / {formatReading(value.total, i18n.language)} {unit}
                    </span>
                  </>
                ) : (
                  rates.map((rate, index) => {
                    const Arrow = index ? ArrowUp : ArrowDown
                    return (
                      <span
                        key={index}
                        className="inline-flex items-center gap-1"
                      >
                        <Arrow
                          aria-label={t(
                            index
                              ? "platform.overview.outbound"
                              : "platform.overview.inbound"
                          )}
                          className="size-3"
                        />
                        <span className="text-metric">
                          {formatReading(
                            rate === undefined ? rate : rate / 1024 ** rateUnit,
                            i18n.language
                          )}
                        </span>
                      </span>
                    )
                  })
                )}
              </span>
            </button>
          )
        })}
      </div>
      <TrendChart key={metric} metric={metric} series={series} stale={stale} />
    </div>
  )
}
