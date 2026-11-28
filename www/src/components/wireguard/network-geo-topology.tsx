import { useMemo, useState } from "react"
import { useTranslation } from "react-i18next"
import { XIcon } from "lucide-react"
import { OverviewSection } from "@/components/base/detail-overview"
import { GeoTopologyMap } from "@/components/geo/geo-topology-map"
import { Button } from "@/components/ui/button"
import type { GeoMapEdge, GeoMapNode } from "@/lib/geo/geo-layout"
import { GetNetworkTopologyResponse } from "@/lib/pb/api_wg"
import type { AgentInfo } from "@/lib/pb/types_agent"
import type { WireGuardConfig } from "@/lib/pb/types_wg"
import { memberName, type ConnectionPair } from "@/lib/wireguard-connections"
import { traceRoute } from "@/lib/wireguard-routes"
import {
  getInterfaceRuntimeStatus,
  getInterfaceRuntimeSummary,
} from "@/lib/wireguard-runtime"
import { InterfaceName } from "./controls"
import { ConnectionDetails } from "./connection-details"
import { RoutePanel, RoutePath } from "./route-panel"

const emptyTopology = GetNetworkTopologyResponse.create()

export function NetworkGeoTopology({
  members,
  agents,
  pairs,
  planned = emptyTopology,
}: {
  members: readonly WireGuardConfig[]
  agents: readonly AgentInfo[] | undefined
  pairs: readonly ConnectionPair[]
  planned?: GetNetworkTopologyResponse
}) {
  const { t } = useTranslation()
  const [showCandidates, setShowCandidates] = useState(false)
  const [sourceId, setSourceId] = useState<string>()
  const [selectedPairKey, setSelectedPairKey] = useState<string>()
  const [selectedDest, setSelectedDest] = useState<string | null>(null)
  const source = members.find((member) => String(member.id) === sourceId)
  const routeSourceId = source?.id
  const selection = useMemo(() => {
    if (routeSourceId === undefined || selectedDest === null) return
    const links = planned.adjs[routeSourceId]?.links ?? []
    if (!links.some((link) => link.inUse && link.routes.includes(selectedDest)))
      return
    const trace = traceRoute(routeSourceId, selectedDest, members, planned)
    return {
      path: { cidr: selectedDest, trace },
      highlightedPath: trace.interfaceIds.map(String),
    }
  }, [routeSourceId, selectedDest, members, planned])
  const nodes = useMemo(() => {
    const directory = new Map(agents?.map((agent) => [agent.agentId, agent]))
    const managedInterfaceCounts = new Map<string, number>()
    for (const { memberKind, agentId } of members) {
      if (memberKind === "external") continue
      managedInterfaceCounts.set(
        agentId,
        (managedInterfaceCounts.get(agentId) ?? 0) + 1
      )
    }
    return members.map((member): GeoMapNode => {
      const external = member.memberKind === "external"
      const agent = external ? undefined : directory.get(member.agentId)
      const connection = agent?.connection
      const runtime = external
        ? undefined
        : getInterfaceRuntimeStatus(
            getInterfaceRuntimeSummary(member, connection),
            connection
          )
      const name = agent?.name || memberName(member)
      return {
        id: String(member.id),
        label:
          !external &&
          (managedInterfaceCounts.get(member.agentId) ?? 0) > 1 &&
          member.interfaceName &&
          name !== member.interfaceName
            ? `${name} · ${member.interfaceName}`
            : name,
        interfaceName: member.interfaceName,
        status:
          runtime?.tone === "success"
            ? "online"
            : runtime?.tone === "destructive"
              ? "offline"
              : "unknown",
        location: external ? member.location : agent?.location,
        ip: member.localAddress,
      }
    })
  }, [members, agents])
  const edges = useMemo(
    () =>
      pairs
        .filter(
          ({ used, directions }) =>
            used || directions.some(({ observed }) => observed)
        )
        .map(({ id, directions, used }): GeoMapEdge => ({
          id,
          source: String(directions[0].localId),
          target: String(directions[1].localId),
          candidate: !used,
          latencyMs: Math.max(
            ...directions.map(
              ({ observed, planned }) =>
                observed?.latencyMs || planned?.latencyMs || 0
            )
          ),
        })),
    [pairs]
  )

  const selectedEdge = edges.find(
    (edge) => edge.id === selectedPairKey && (!edge.candidate || showCandidates)
  )
  const selectedPair = selectedEdge
    ? pairs.find((pair) => pair.id === selectedEdge.id)
    : undefined
  if (selectedPairKey !== undefined && !selectedPair) {
    setSelectedPairKey(undefined)
  }

  function selectSource(id: string) {
    if (id === sourceId) return
    setSelectedPairKey(undefined)
    setSourceId(id)
    setSelectedDest(null)
  }

  function selectEdge(id: string | undefined) {
    setSourceId(undefined)
    setSelectedDest(null)
    setSelectedPairKey(id)
  }

  return (
    <div className="@container/wg-geo min-w-0">
      <div className="grid min-w-0 items-start gap-3 @min-[60rem]/wg-geo:grid-cols-[minmax(0,1fr)_20rem]">
        <GeoTopologyMap
          interactive
          nodes={nodes}
          edges={edges}
          showCandidates={showCandidates}
          onShowCandidatesChange={setShowCandidates}
          selectedNodeId={sourceId}
          onNodeSelect={selectSource}
          selectedEdgeId={selectedPair?.id}
          onEdgeSelect={selectEdge}
          highlightedPath={selection?.highlightedPath}
        />
        <aside className="grid min-w-0 gap-3" aria-label={t("wg.select")}>
          {selectedPair ? (
            <OverviewSection
              title={t("wg.connectionDetails")}
              actions={
                <Button
                  variant="ghost"
                  size="icon-sm"
                  aria-label={t("agentUpgrade.close")}
                  onClick={() => selectEdge(undefined)}
                >
                  <XIcon />
                </Button>
              }
            >
              <ConnectionDetails
                key={selectedPair.id}
                pair={selectedPair}
                localInterfaceId={selectedPair.directions[0].localId}
                members={members}
              />
            </OverviewSection>
          ) : source ? (
            <>
              <OverviewSection title={t("wg.routes")}>
                <InterfaceName config={source} />
                <RoutePanel
                  key={source.id}
                  sourceId={source.id}
                  members={members}
                  planned={planned}
                  onPath={({ cidr }) => setSelectedDest(cidr)}
                />
              </OverviewSection>
              {selection && (
                <OverviewSection
                  title={t("wg.pathDetails")}
                  actions={
                    <Button
                      variant="ghost"
                      size="icon-sm"
                      aria-label={t("wg.closePath")}
                      title={t("wg.closePath")}
                      onClick={() => setSelectedDest(null)}
                    >
                      <XIcon />
                    </Button>
                  }
                >
                  <RoutePath
                    path={selection.path}
                    members={members}
                    onSelect={(id) => selectSource(String(id))}
                  />
                </OverviewSection>
              )}
            </>
          ) : (
            <p className="border bg-card p-3 text-ui color-muted">
              {t(members.length ? "geo.selectSource" : "wg.empty")}
            </p>
          )}
        </aside>
      </div>
    </div>
  )
}
