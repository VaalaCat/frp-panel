import { useState } from "react"
import { useTranslation } from "react-i18next"
import { RouteIcon } from "lucide-react"
import type { GetNetworkTopologyResponse } from "@/lib/pb/api_wg"
import type { WireGuardConfig } from "@/lib/pb/types_wg"
import { traceRoute, type RouteTrace } from "@/lib/wireguard-routes"
import { memberName } from "@/lib/wireguard-connections"
import { ListSearch } from "@/components/base/list-search"
import { Button } from "@/components/ui/button"
import { StatusBadge } from "@/components/base/status-badge"
import { RuntimeGraphField } from "@/components/base/runtime-graph"
import { InterfaceName } from "./controls"

const statusLabels = {
  reached: "wg.reached",
  missing: "wg.missing",
  ambiguous: "wg.ambiguous",
  loop: "wg.loop",
  "unknown-target": "wg.unknown-target",
} as const satisfies Record<RouteTrace["status"], string>

export type SelectedRoute = { cidr: string; trace: RouteTrace }
export function RoutePanel({
  sourceId,
  members,
  planned,
  onPath,
}: {
  sourceId: number
  members: readonly WireGuardConfig[]
  planned: GetNetworkTopologyResponse
  onPath(path: SelectedRoute): void
}) {
  const { t } = useTranslation()
  const [keyword, setKeyword] = useState("")
  const [limit, setLimit] = useState(10)
  const targets = [
    ...new Set(
      (planned.adjs[sourceId]?.links ?? [])
        .filter((link) => link.inUse)
        .flatMap((link) => link.routes)
    ),
  ]
    .map((cidr) => ({
      cidr,
      trace: traceRoute(sourceId, cidr, members, planned),
    }))
    .sort(
      (a, b) =>
        (a.trace.status === "reached"
          ? a.trace.interfaceIds.length
          : Infinity) -
          (b.trace.status === "reached"
            ? b.trace.interfaceIds.length
            : Infinity) || a.cidr.localeCompare(b.cidr)
    )
  const filtered = targets.filter((route) =>
    (
      route.cidr +
      " " +
      memberName(members.find((member) => member.id === route.trace.targetId))
    )
      .toLowerCase()
      .includes(keyword.toLowerCase())
  )
  return (
    <section
      className="flex min-w-0 flex-col gap-3"
      aria-label={t("wg.targets")}
    >
      <form
        onSubmit={(event) => {
          event.preventDefault()
          setKeyword(
            String(new FormData(event.currentTarget).get("keyword") ?? "")
          )
          setLimit(10)
        }}
      >
        <ListSearch
          keyword={keyword}
          aria-label={t("wg.routeSearch")}
          placeholder={t("wg.routeSearch")}
          onClear={() => {
            setKeyword("")
            setLimit(10)
          }}
        />
      </form>
      <ol className="flex min-w-0 flex-col gap-1">
        {filtered.slice(0, limit).map((route) => (
          <li
            key={route.cidr}
            className="flex min-w-0 items-start gap-2 border p-2"
          >
            <div className="flex min-w-0 flex-1 flex-col gap-1">
              <InterfaceName
                config={members.find(
                  (member) => member.id === route.trace.targetId
                )}
                address={false}
              />
              <span className="text-ui wrap-anywhere color-muted">
                {route.cidr}
              </span>
            </div>
            <StatusBadge
              tone={route.trace.status === "reached" ? "neutral" : "warning"}
            >
              {route.trace.status === "reached"
                ? t("wg.hops", { count: route.trace.interfaceIds.length - 1 })
                : t(statusLabels[route.trace.status])}
            </StatusBadge>
            <Button
              size="icon-sm"
              variant="outline"
              title={t("wg.path")}
              aria-label={`${t("wg.path")} ${route.cidr}`}
              onClick={() => onPath(route)}
            >
              <RouteIcon />
            </Button>
          </li>
        ))}
      </ol>
      {filtered.length > limit && (
        <Button
          variant="outline"
          className="self-start"
          onClick={() => setLimit(limit + 10)}
        >
          {t("wg.moreRoutes")}
        </Button>
      )}
      {!filtered.length && (
        <p className="text-ui color-muted">{t("wg.empty")}</p>
      )}
    </section>
  )
}
export function RoutePath({
  path,
  members,
  onSelect,
}: {
  path: SelectedRoute
  members: readonly WireGuardConfig[]
  onSelect(id: number): void
}) {
  const { t } = useTranslation()
  return (
    <section className="flex min-w-0 flex-col gap-2" aria-label={t("wg.path")}>
      <StatusBadge
        tone={path.trace.status === "reached" ? "success" : "warning"}
      >
        {t(statusLabels[path.trace.status])}
      </StatusBadge>
      <RuntimeGraphField label={t("wg.targetCIDR")}>
        {path.cidr}
      </RuntimeGraphField>
      <ol className="flex flex-col gap-2">
        {path.trace.interfaceIds.map((id, index) => (
          <li key={id} className="flex items-start gap-1">
            <span className="flex size-6 shrink-0 items-center justify-center bg-foreground text-ui text-background">
              {index}
            </span>
            <div
              tabIndex={0}
              role="group"
              className="min-w-0 flex-1 cursor-pointer border p-2"
              onClick={(event) => {
                if (!(event.target as HTMLElement).closest("a,button"))
                  onSelect(id)
              }}
              onKeyDown={(event) => {
                if (
                  event.target === event.currentTarget &&
                  (event.key === "Enter" || event.key === " ")
                ) {
                  event.preventDefault()
                  onSelect(id)
                }
              }}
            >
              <InterfaceName
                config={members.find((member) => member.id === id)}
              />
            </div>
          </li>
        ))}
      </ol>
    </section>
  )
}
