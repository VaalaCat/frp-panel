import { useState } from "react"
import { ArrowDownLeftIcon, ArrowUpRightIcon } from "lucide-react"
import { entityIcons } from "@/lib/entity-icons"
import { useTranslation } from "react-i18next"
import { Link } from "react-router"
import type { GetOverviewTrafficResponse } from "@/lib/pb/api_user"
import { overviewTrafficSeries } from "@/lib/platform-overview"
import { runtimeBytes } from "@/lib/wireguard-runtime"

type TrafficSeries = ReturnType<typeof overviewTrafficSeries>
const metrics = [
  {
    key: "total",
    label: "platform.overview.reported",
    Icon: entityIcons.traffic,
  },
  {
    key: "inBytes",
    label: "platform.overview.inbound",
    Icon: ArrowDownLeftIcon,
  },
  {
    key: "outBytes",
    label: "platform.overview.outbound",
    Icon: ArrowUpRightIcon,
  },
] as const
const inbound = "bg-[var(--info)]"
const outbound = "bg-foreground"

// 格式化流量并去掉整数后多余的小数位。
function bytes(value: bigint) {
  // 1. 沿用项目的二进制单位。
  return runtimeBytes(value).replace(/\.00 /, " ")
}

// DailyTraffic 按日期堆叠入出站流量，并显示当前选中日的读数。
function DailyTraffic({ days }: { days: TrafficSeries["days"] }) {
  const { t, i18n } = useTranslation()
  const [selected, setSelected] = useState<string>()
  const [hovered, setHovered] = useState<string>()
  // 1. 按每日合计确定纵轴单位、刻度和柱高。
  const peak = Math.max(
    1,
    ...days.map((day) => Number(day.inBytes + day.outBytes))
  )
  const units = ["B", "KiB", "MiB", "GiB", "TiB", "PiB", "EiB"]
  const unit = Math.min(units.length - 1, Math.floor(Math.log2(peak) / 10))
  const rawStep = Math.max(unit === 0 ? 1 : 0, peak / 1024 ** unit / 4)
  const magnitude = 10 ** Math.floor(Math.log10(rawStep))
  const step =
    ([1, 2, 2.5, 5, 10].find((n) => n * magnitude >= rawStep) ?? 10) * magnitude
  const axisMax = 4 * step * 1024 ** unit
  const active =
    days.find((day) => day.day === (hovered ?? selected)) ??
    days[days.length - 1]
  const tickFormat = new Intl.NumberFormat(i18n.language, {
    maximumFractionDigits: 2,
  })
  const dateFormat = new Intl.DateTimeFormat(i18n.language, {
    month: "numeric",
    day: "numeric",
    timeZone: "UTC",
  })

  // 2. 日期按钮覆盖整列；空日保留缺口，实测零在基线处留标记。
  return (
    <section className="min-w-0">
      <h3 className="text-section">
        {t("platform.overview.daily")}{" "}
        <span className="text-ui color-muted">· {units[unit]}</span>
      </h3>
      <div className="mt-1 flex flex-wrap items-center gap-x-3 gap-y-1 text-ui tabular-nums">
        {days.length === 30 ? (
          <select
            className="h-8 border bg-background px-2 focus-visible:outline-ring"
            aria-label={t("platform.overview.day")}
            value={active.day}
            onChange={(event) => {
              setHovered(undefined)
              setSelected(event.target.value)
            }}
          >
            {days.map((day) => (
              <option key={day.day} value={day.day}>
                {day.day}
              </option>
            ))}
          </select>
        ) : (
          <time className="color-muted">{active.day}</time>
        )}
        <span className="inline-flex items-center gap-1">
          <i className={`size-2 ${inbound}`} aria-hidden />
          {t("platform.overview.inbound")}
          {active.reported && <span>{bytes(active.inBytes)}</span>}
        </span>
        <span className="inline-flex items-center gap-1">
          <i className={`size-2 ${outbound}`} aria-hidden />
          {t("platform.overview.outbound")}
          {active.reported && <span>{bytes(active.outBytes)}</span>}
        </span>
        <span className="color-muted">
          {active.reported
            ? `${t("platform.overview.total")} ${bytes(active.inBytes + active.outBytes)}`
            : t("platform.overview.missing")}
        </span>
      </div>
      <div className="mt-4 grid grid-cols-[auto_minmax(0,1fr)] gap-x-3">
        <div
          aria-hidden
          className="relative text-right text-ui color-muted tabular-nums"
        >
          <span className="invisible">{tickFormat.format(step * 4)}</span>
          {[4, 3, 2, 1, 0].map((n) => (
            <span
              className="absolute right-0 -translate-y-1/2"
              key={n}
              style={{ top: `${(4 - n) * 25}%` }}
            >
              {tickFormat.format(step * n)}
            </span>
          ))}
        </div>
        <div
          className="relative flex h-36 sm:h-40"
          onPointerLeave={() => setHovered(undefined)}
        >
          {[0, 1, 2, 3, 4].map((n) => (
            <div
              aria-hidden
              key={n}
              className="pointer-events-none absolute inset-x-0 border-t"
              style={{ top: `${n * 25}%` }}
            />
          ))}
          {days.map((day) => {
            const total = day.inBytes + day.outBytes
            return (
              <button
                type="button"
                key={day.day}
                aria-pressed={active.day === day.day}
                aria-label={
                  day.reported
                    ? `${day.day}, ${t("platform.overview.inbound")} ${bytes(day.inBytes)}, ${t("platform.overview.outbound")} ${bytes(day.outBytes)}, ${t("platform.overview.total")} ${bytes(total)}`
                    : `${day.day}, ${t("platform.overview.missing")}`
                }
                className="relative flex min-w-0 flex-1 touch-pan-y flex-col items-center justify-end hover:bg-muted/50 focus-visible:z-10 focus-visible:outline-2 focus-visible:outline-ring aria-pressed:bg-muted/50"
                onPointerEnter={(event) => {
                  if (event.pointerType === "mouse") setHovered(day.day)
                }}
                onFocus={() => {
                  setHovered(undefined)
                  setSelected(day.day)
                }}
                onClick={() => setSelected(day.day)}
              >
                {day.reported && (
                  <>
                    <span
                      className={`w-3/5 max-w-12 ${outbound}`}
                      style={{
                        height: `${(Number(day.outBytes) / axisMax) * 100}%`,
                      }}
                    />
                    <span
                      className={`w-3/5 max-w-12 ${inbound}`}
                      style={{
                        height:
                          total === 0n
                            ? 2
                            : `${(Number(day.inBytes) / axisMax) * 100}%`,
                      }}
                    />
                  </>
                )}
              </button>
            )
          })}
        </div>
        <div
          aria-hidden
          className="col-start-2 mt-2 grid text-center text-ui color-muted tabular-nums"
          style={{
            gridTemplateColumns: `repeat(${days.length}, minmax(0, 1fr))`,
          }}
        >
          {days.map((day, index) => {
            const edge = index === 0 || index === days.length - 1
            if (!edge && index !== Math.floor(days.length / 2)) return null
            return (
              <span
                key={day.day}
                className={
                  edge && days.length === 30
                    ? index === 0
                      ? "justify-self-start"
                      : "justify-self-end"
                    : "justify-self-center"
                }
                style={{ gridColumn: index + 1 }}
              >
                {dateFormat.format(new Date(day.day))}
              </span>
            )
          })}
        </div>
      </div>
    </section>
  )
}

// OverviewTraffic 展示同一统计区间的总量、趋势、协议占比和服务排行。
export function OverviewTraffic({
  data,
  returnTo,
}: {
  data: GetOverviewTrafficResponse
  returnTo: string
}) {
  const { t, i18n } = useTranslation()
  // 1. 从日期桶汇总流量，榜单直接使用服务端同窗结果。
  const series = overviewTrafficSeries(data)
  const total = series.inBytes + series.outBytes
  const percentage = new Intl.NumberFormat(i18n.language, {
    style: "percent",
    maximumFractionDigits: 1,
  })
  const source = encodeURIComponent(returnTo)

  // 2. 区分没有上报和实测为零的窗口，两种空态各显示一行。
  if (total === 0n) {
    return (
      <p className="text-ui color-muted">
        {t(
          data.buckets.length
            ? "platform.overview.noTraffic"
            : "platform.overview.empty"
        )}
      </p>
    )
  }

  // 3. 并排展示每日趋势与构成、排行，窄屏依次堆叠。
  return (
    <>
      <dl className="flex min-w-0 flex-wrap items-center gap-x-5 gap-y-1 text-table tabular-nums">
        {metrics.map(({ key, label, Icon }) => (
          <div
            key={key}
            className="inline-flex items-center gap-2"
            title={t(label)}
          >
            <dt>
              <Icon aria-hidden className="size-4 color-muted" />
              <span className="sr-only">{t(label)}</span>
            </dt>
            <dd>{bytes(key === "total" ? total : series[key])}</dd>
          </div>
        ))}
      </dl>
      <div className="grid min-w-0 gap-4 border-t pt-3 @min-[44rem]/traffic:grid-cols-[minmax(0,2fr)_minmax(0,1fr)] @min-[44rem]/traffic:gap-6">
        <DailyTraffic days={series.days} />
        <div className="grid min-w-0 content-start gap-3 @min-[44rem]/traffic:border-l @min-[44rem]/traffic:pl-4">
          <section>
            <h3 className="text-section">{t("platform.overview.protocols")}</h3>
            <ul className="mt-1 grid grid-cols-[auto_minmax(1rem,1fr)_auto_auto] items-center gap-x-2 text-table tabular-nums">
              {series.protocols.map(({ protocol, bytes: count }) => {
                const share = Number(count) / Number(total)
                return (
                  <li
                    key={protocol}
                    className="col-span-full grid grid-cols-subgrid items-center"
                  >
                    <Link
                      className="w-fit text-link"
                      aria-label={t("platform.overview.protocolServices", {
                        protocol: protocol.toUpperCase(),
                      })}
                      to={`/services?protocol=${encodeURIComponent(protocol)}&returnTo=${source}`}
                    >
                      {protocol.toUpperCase()}
                    </Link>
                    <span aria-hidden className="h-1 bg-muted">
                      <span
                        className="block h-full bg-muted-foreground"
                        style={{ width: `${share * 100}%` }}
                      />
                    </span>
                    <span className="text-right color-muted">
                      {bytes(count)}
                    </span>
                    <span className="text-right">
                      {percentage.format(share)}
                    </span>
                  </li>
                )
              })}
            </ul>
          </section>
          {data.topServices.length > 0 && (
            <section>
              <h3 className="text-section">{t("platform.overview.top")}</h3>
              <table className="mt-1 w-full text-left text-table">
                <thead className="sr-only">
                  <tr>
                    <th>{t("platform.overview.rank")}</th>
                    <th>{t("service.name")}</th>
                    <th>{t("common.protocol")}</th>
                    <th>{t("platform.overview.total")}</th>
                  </tr>
                </thead>
                <tbody>
                  {data.topServices.map((item, index) => (
                    <tr key={JSON.stringify([item.proxyType, item.proxyName])}>
                      <td className="w-4 pr-1 color-muted tabular-nums">
                        {index + 1}
                      </td>
                      <td className="pr-2">
                        <span className="flex items-baseline gap-1">
                          <entityIcons.service
                            aria-hidden
                            className="mt-1 size-3 shrink-0 self-start color-muted"
                          />
                          {item.frpClientProxyId ? (
                            <Link
                              className="wrap-anywhere text-link"
                              to={`/services/detail?id=${encodeURIComponent(item.frpClientProxyId)}&returnTo=${source}`}
                            >
                              {item.proxyName}
                            </Link>
                          ) : (
                            <span className="wrap-anywhere">
                              {item.proxyName}
                            </span>
                          )}
                        </span>
                      </td>
                      <td className="pr-2 color-muted">
                        {item.proxyType.toUpperCase()}
                      </td>
                      <td className="text-right whitespace-nowrap tabular-nums">
                        {bytes(item.trafficIn + item.trafficOut)}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </section>
          )}
        </div>
      </div>
    </>
  )
}
