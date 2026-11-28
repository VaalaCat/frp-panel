import { useMemo, useState } from "react"
import { useNavigate } from "react-router"
import { Layers3, Network, Server, Share2, Waypoints } from "lucide-react"
import { useTranslation } from "react-i18next"
import { GeoTopologyMap } from "@/components/geo/geo-topology-map"
import { Button } from "@/components/ui/button"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { getAgentConnectionStatus } from "@/lib/agent-connection"
import type { GeoMapEdge, GeoMapNode } from "@/lib/geo/geo-layout"
import type { GetPlatformOverviewResponse } from "@/lib/pb/api_user"
import { GeoLocation, GeoSource } from "@/lib/pb/common"
import {
  buildOverviewFrpLinks,
  overviewLocations,
} from "@/lib/platform-overview"

const masterId = "overview:master"
const masterLAN = GeoLocation.create({ source: GeoSource.LAN })
const mapLayers = [
  { value: "master", label: "Master", Icon: Server },
  { value: "wireguard", label: "WireGuard", Icon: Network },
  { value: "frp", label: "FRP", Icon: Share2 },
  { value: "none", label: undefined, Icon: Waypoints },
] as const
type MapLayer = (typeof mapLayers)[number]["value"]

export function OverviewGeography({
  agents,
  wgLinks,
  clients,
  servers,
  masterLocation,
  masterVersion,
}: Pick<
  GetPlatformOverviewResponse,
  | "agents"
  | "wgLinks"
  | "clients"
  | "servers"
  | "masterLocation"
  | "masterVersion"
>) {
  const { t, i18n } = useTranslation()
  const navigate = useNavigate()
  const [mode, setMode] = useState<MapLayer>("master")
  const regions = useMemo(
    () => new Intl.DisplayNames(i18n.resolvedLanguage, { type: "region" }),
    [i18n.resolvedLanguage]
  )
  const agentNodes = useMemo(
    () =>
      agents.map((agent): GeoMapNode => {
        const { labelKey } = getAgentConnectionStatus(agent)
        return {
          id: agent.agentId,
          label: agent.name || agent.agentId,
          status:
            labelKey === "agent.connection.online"
              ? "online"
              : labelKey === "agent.connection.offline"
                ? "offline"
                : "unknown",
          location: agent.location,
          ip: agent.remoteIp,
        }
      }),
    [agents]
  )
  const nodes = useMemo<GeoMapNode[]>(
    () =>
      mode === "master"
        ? [
            ...agentNodes,
            {
              id: masterId,
              label: "Master",
              kind: "master",
              status: "online",
              location: masterLocation ?? masterLAN,
              version: masterVersion,
            },
          ]
        : agentNodes,
    [mode, agentNodes, masterLocation, masterVersion]
  )
  const edges = useMemo<GeoMapEdge[]>(() => {
    switch (mode) {
      case "master":
        return agentNodes
          .filter(({ status }) => status === "online")
          .map(({ id }) => ({
            id,
            source: id,
            target: masterId,
            color: "primary",
            opacity: 0.32,
          }))
      case "wireguard":
        return wgLinks.map((link) => ({
          id: JSON.stringify([
            link.networkId,
            link.fromAgentId,
            link.toAgentId,
          ]),
          source: link.fromAgentId,
          target: link.toAgentId,
          dashed: false,
          latencyMs: link.latencyMs,
          unreachable: link.unreachable,
        }))
      case "frp":
        return buildOverviewFrpLinks(clients, servers, agents).map(
          ({ source, target, running }) => ({
            id: JSON.stringify([source, target]),
            source,
            target,
            dashed: true,
            color: running ? "success" : "muted-foreground",
          })
        )
      case "none":
        return []
    }
  }, [mode, agentNodes, wgLinks, clients, servers, agents])
  const { places, located, others, lan, unlocated } = overviewLocations(agents)
  const docks = (
    [
      { key: "geo.lan", ...lan },
      { key: "geo.unlocated", ...unlocated },
    ] as const
  ).filter(({ total }) => total > 0)
  const peak = Math.max(
    1,
    places[0]?.total ?? 0,
    others.total,
    lan.total,
    unlocated.total
  )

  return (
    <GeoTopologyMap
      interactive={false}
      nodes={nodes}
      edges={edges}
      defaultView="world"
      onNodeSelect={(id) =>
        void navigate(`/agents/detail?id=${encodeURIComponent(id)}`)
      }
      heading={
        <div className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1">
          <Select
            value={mode}
            onValueChange={(value) => value && setMode(value)}
          >
            <SelectTrigger size="sm" aria-label={t("geo.layer")}>
              <Layers3 aria-hidden />
              <SelectValue>
                {mapLayers.find((layer) => layer.value === mode)?.label ??
                  t("geo.nodesOnly")}
              </SelectValue>
            </SelectTrigger>
            <SelectContent align="start" alignItemWithTrigger={false}>
              {mapLayers.map((layer) => (
                <SelectItem key={layer.value} value={layer.value}>
                  <layer.Icon aria-hidden />
                  {layer.label ?? t("geo.nodesOnly")}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          <div className="flex flex-wrap gap-x-2 gap-y-1 text-ui color-muted tabular-nums">
            {located.total > 0 && (
              <span>
                {t("geo.located")} {located.total}
              </span>
            )}
            {docks.map((dock) => (
              <span key={dock.key}>
                {t(dock.key)} {dock.total}
              </span>
            ))}
          </div>
        </div>
      }
      sidebar={(changeView) => (
        <section className="min-w-0 border-t @min-[60rem]/geo:border-t-0 @min-[60rem]/geo:border-l">
          <div className="flex items-baseline justify-between gap-2 border-b bg-muted/40 px-3 py-2">
            <h3 className="text-section">{t("platform.overview.locations")}</h3>
            <span className="text-ui color-muted">
              {t("platform.overview.onlineTotal")}
            </span>
          </div>
          <ul className="divide-y">
            {agents.length === 0 && (
              <li className="px-3 py-2 text-ui color-muted">
                {t("agent.empty.title")}
              </li>
            )}
            {places.map(({ key, country, city, online, total }) => {
              const region = /^[A-Z]{2}$/.test(country)
                ? regions.of(country)
                : country
              return (
                <li key={key} className="px-3 py-1">
                  <LocationBar
                    label={[city, region].filter(Boolean).join(", ") || "—"}
                    online={online}
                    total={total}
                    peak={peak}
                  />
                </li>
              )
            })}
            {others.total > 0 && (
              <li className="px-3 py-1">
                <LocationBar
                  label={t("platform.overview.otherLocations")}
                  {...others}
                  peak={peak}
                />
              </li>
            )}
            {docks.map(({ key, online, total }) => (
              <li key={key}>
                <Button
                  variant="ghost"
                  size="sm"
                  className="h-auto w-full px-3 py-1 font-normal"
                  onClick={() => changeView("world")}
                >
                  <LocationBar
                    label={t(key)}
                    online={online}
                    total={total}
                    peak={peak}
                  />
                </Button>
              </li>
            ))}
          </ul>
        </section>
      )}
    />
  )
}

function LocationBar({
  label,
  online,
  total,
  peak,
}: {
  label: string
  online: number
  total: number
  peak: number
}) {
  return (
    <span className="grid w-full min-w-0 grid-cols-[minmax(0,1.4fr)_minmax(1rem,1fr)_minmax(3rem,auto)] items-center gap-2 text-left text-table">
      <span className="truncate" title={label}>
        {label}
      </span>
      <span aria-hidden className="h-1 bg-muted">
        <span
          className="block h-full bg-primary/25"
          style={{ width: `${(100 * total) / peak}%` }}
        >
          <span
            className="block h-full bg-primary"
            style={{ width: `${total ? (100 * online) / total : 0}%` }}
          />
        </span>
      </span>
      <span className="text-right tabular-nums">
        {online}/{total}
      </span>
    </span>
  )
}
