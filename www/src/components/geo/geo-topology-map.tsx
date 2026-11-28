import {
  useCallback,
  useEffect,
  useId,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  type ReactNode,
} from "react"
import { useTranslation } from "react-i18next"
import {
  ReactFlow,
  ReactFlowProvider,
  ViewportPortal,
  useReactFlow,
  useStore,
  useStoreApi,
  type NodeOrigin,
} from "@xyflow/react"
import { Info, Minus, Plus, RotateCcw } from "lucide-react"
import { Button } from "@/components/ui/button"
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@/components/ui/tooltip"
import {
  buildGeoLayout,
  computeLandDotsPath,
  type GeoMapEdge,
  type GeoMapNode,
  type GeoPoint,
} from "@/lib/geo/geo-layout"
import { cn } from "@/lib/utils"
import { useGeoDrag } from "./use-geo-drag"
import { GeoEdge, type GeoFlowEdge } from "./geo-edge"
import {
  GeoLabelProvider,
  GeoNode,
  geoNodeSize,
  type GeoFlowNode,
  type GeoNodeLabels,
} from "./geo-node"
import "@xyflow/react/dist/style.css"

export type GeoMapView = "focus" | "world"

type GeoMapLabels = GeoNodeLabels & {
  map: string
  focus: string
  world: string
  zoomIn: string
  zoomOut: string
  reset: string
  connections: string
  candidates: string
  countryOnly: string
}

export type GeoTopologyMapProps = {
  nodes: readonly GeoMapNode[]
  edges?: readonly GeoMapEdge[]
  interactive?: boolean
  view?: GeoMapView
  defaultView?: GeoMapView
  onViewChange?(view: GeoMapView): void
  showConnections?: boolean
  onShowConnectionsChange?(show: boolean): void
  showCandidates?: boolean
  onShowCandidatesChange?(show: boolean): void
  selectedNodeId?: string
  onNodeSelect?(id: string): void
  selectedEdgeId?: string
  onEdgeSelect?(edgeId: string | undefined): void
  highlightedPath?: readonly string[]
  labels?: Partial<GeoMapLabels>
  heading?: ReactNode
  sidebar?(changeView: (view: GeoMapView) => void): ReactNode
  className?: string
}

const nodeTypes = { geo: GeoNode }
const edgeTypes = { geo: GeoEdge }
const nodeOrigin: NodeOrigin = [0.5, 0.5]
const noEdges: readonly GeoMapEdge[] = []
const fitOptions = { padding: 0.12 }
const minZoom = 0.15
const maxZoom = 2
const edgePairKey = (source: string, target: string) =>
  JSON.stringify(source < target ? [source, target] : [target, source])

export function GeoTopologyMap(props: GeoTopologyMapProps) {
  return (
    <ReactFlowProvider>
      <GeoTopologyCanvas {...props} />
    </ReactFlowProvider>
  )
}

function GeoTopologyCanvas({
  nodes,
  edges = noEdges,
  interactive = false,
  view,
  defaultView = "focus",
  onViewChange,
  showConnections = true,
  onShowConnectionsChange,
  showCandidates = false,
  onShowCandidatesChange,
  selectedNodeId,
  onNodeSelect,
  selectedEdgeId,
  onEdgeSelect,
  highlightedPath,
  labels: labelOverrides,
  heading,
  sidebar,
  className,
}: GeoTopologyMapProps) {
  const { t } = useTranslation()
  const id = useId()
  const labels = useMemo<GeoMapLabels>(
    () => ({
      map: t("geo.map"),
      focus: t("geo.focus"),
      world: t("geo.world"),
      zoomIn: t("common.flow.zoomIn"),
      zoomOut: t("common.flow.zoomOut"),
      reset: t("geo.reset"),
      connections: t("wg.connections"),
      candidates: t("geo.candidates"),
      countryOnly: t("geo.countryOnly"),
      lan: t("geo.lan"),
      unlocated: t("geo.unlocated"),
      online: t("agent.connection.online"),
      offline: t("agent.connection.offline"),
      unknown: t("common.unknown"),
      status: t("service.status"),
      version: t("agent.detail.version"),
      location: t("geo.location"),
      interfaceName: t("wg.interfaceName"),
      ip: "IP",
      ...labelOverrides,
    }),
    [t, labelOverrides]
  )
  const [localView, setLocalView] = useState(defaultView)
  const [activeNodeId, setActiveNodeId] = useState<string>()
  const pathNodeIds = useMemo(() => new Set(highlightedPath), [highlightedPath])
  const pathPairs = useMemo(
    () =>
      new Set(
        highlightedPath
          ?.slice(1)
          .map((target, index) => edgePairKey(highlightedPath[index], target))
      ),
    [highlightedPath]
  )
  const layout = useMemo(() => buildGeoLayout(nodes), [nodes])
  const dots = useMemo(
    () => computeLandDotsPath(layout.projection),
    [layout.projection]
  )

  const currentView = layout.focusBounds ? (view ?? localView) : "world"
  const bounds =
    currentView === "focus" ? layout.focusBounds! : layout.worldBounds
  const { x, y, width, height } = bounds
  const {
    fitBounds,
    getViewport,
    setViewport,
    zoomIn,
    zoomOut,
    viewportInitialized,
  } = useReactFlow<GeoFlowNode, GeoFlowEdge>()
  const mapRegion = useRef<HTMLDivElement>(null)
  const viewportWidth = useStore((state) => state.width)
  const viewportHeight = useStore((state) => state.height)
  useEffect(() => {
    if (viewportInitialized && viewportWidth > 0 && viewportHeight > 0) {
      void fitBounds({ x, y, width, height }, fitOptions)
    }
  }, [
    fitBounds,
    viewportInitialized,
    viewportWidth,
    viewportHeight,
    x,
    y,
    width,
    height,
  ])

  useEffect(() => {
    const region = mapRegion.current
    if (interactive || !region) return

    const handleWheel = (event: WheelEvent) => {
      if (!event.ctrlKey && !event.metaKey) return
      event.preventDefault()
      event.stopPropagation()
      const { left, top } = region.getBoundingClientRect()
      const cursorX = event.clientX - left
      const cursorY = event.clientY - top
      const viewport = getViewport()
      const unit =
        event.deltaMode === 1
          ? 16
          : event.deltaMode === 2
            ? region.clientHeight
            : 1
      const zoom = Math.max(
        minZoom,
        Math.min(
          maxZoom,
          viewport.zoom * Math.exp(-event.deltaY * unit * 0.002)
        )
      )
      const scale = zoom / viewport.zoom
      void setViewport({
        x: cursorX - (cursorX - viewport.x) * scale,
        y: cursorY - (cursorY - viewport.y) * scale,
        zoom,
      })
    }

    function handleTouchStart(event: TouchEvent) {
      if (event.touches.length > 1) event.preventDefault()
    }

    function handleTouchMove(event: TouchEvent) {
      // 单指滑动交给页面，双指移动交给 XYFlow。
      if (event.touches.length === 1) event.stopPropagation()
    }

    region.addEventListener("wheel", handleWheel, {
      capture: true,
      passive: false,
    })
    region.addEventListener("touchstart", handleTouchStart, {
      capture: true,
      passive: false,
    })
    region.addEventListener("touchmove", handleTouchMove, {
      capture: true,
      passive: true,
    })
    return () => {
      region.removeEventListener("wheel", handleWheel, true)
      region.removeEventListener("touchstart", handleTouchStart, true)
      region.removeEventListener("touchmove", handleTouchMove, true)
    }
  }, [getViewport, interactive, setViewport])

  const onTooltipChange = useCallback((id: string, open: boolean) => {
    setActiveNodeId((active) =>
      open ? id : active === id ? undefined : active
    )
  }, [])

  const flowNodes = useMemo(
    () =>
      nodes.map((node): GeoFlowNode => {
        const highlighted =
          node.id === selectedNodeId || pathNodeIds.has(node.id)
        const hovered = node.id === activeNodeId
        return {
          id: node.id,
          type: "geo",
          position: layout.positions.get(node.id)!,
          width: geoNodeSize,
          height: geoNodeSize,
          style: { pointerEvents: "auto" },
          zIndex: node.kind === "master" || highlighted || hovered ? 3 : 2,
          data: {
            node,
            highlighted,
            hovered,
            labels,
            onTooltipChange,
            onSelect: node.kind === "master" ? undefined : onNodeSelect,
          },
        }
      }),
    [
      nodes,
      selectedNodeId,
      pathNodeIds,
      layout.positions,
      activeNodeId,
      labels,
      onTooltipChange,
      onNodeSelect,
    ]
  )

  const store = useStoreApi<GeoFlowNode, GeoFlowEdge>()
  const previousLayout = useRef(layout)
  const { resetPositions, ...dragHandlers } = useGeoDrag(layout, interactive)
  useLayoutEffect(() => {
    const keepPositions = previousLayout.current === layout
    previousLayout.current = layout
    const { nodeLookup, setNodes } = store.getState()
    setNodes(flowNodes.map((node) => {
      const live = nodeLookup.get(node.id)
      // Retain measurements so an emphasis change cannot invalidate edge handles.
      return {
        ...node,
        measured: live?.measured,
        position: keepPositions && live ? live.position : node.position,
        dragging: keepPositions && live?.dragging,
      }
    }))
  }, [flowNodes, layout, store])

  const flowEdges = useMemo(() => {
    if (!showConnections) return []
    const seenPairs = new Map<string, number>()
    const result: GeoFlowEdge[] = []
    const active =
      activeNodeId && layout.positions.has(activeNodeId)
        ? activeNodeId
        : selectedNodeId
    for (const edge of [...edges].sort((a, b) =>
      a.id === b.id ? 0 : a.id < b.id ? -1 : 1
    )) {
      const { id, source, target } = edge
      if (
        source === target ||
        !layout.positions.has(source) ||
        !layout.positions.has(target)
      )
        continue
      const pair = edgePairKey(source, target)
      const parallelIndex = seenPairs.get(pair) ?? 0
      seenPairs.set(pair, parallelIndex + 1)
      if (edge.candidate && !showCandidates) continue
      const selected = id === selectedEdgeId
      const highlighted = pathPairs.has(pair)
      const related =
        selectedEdgeId === undefined &&
        !highlightedPath &&
        (source === active || target === active)
      result.push({
        id,
        type: "geo",
        source,
        target,
        sourceHandle: "out",
        targetHandle: "in",
        zIndex: selected || highlighted || related ? 1 : 0,
        data: {
          edge,
          parallelIndex,
          highlighted,
          related,
          dimmed:
            selectedEdgeId !== undefined ||
            !!highlightedPath ||
            (!!active && !related),
          selectable: Boolean(onEdgeSelect),
          selected,
        },
      })
    }
    return result
  }, [
    edges,
    showConnections,
    showCandidates,
    pathPairs,
    highlightedPath,
    layout.positions,
    activeNodeId,
    selectedNodeId,
    selectedEdgeId,
    onEdgeSelect,
  ])

  function changeView(next: GeoMapView) {
    if (view === undefined) setLocalView(next)
    onViewChange?.(next)
    if (next === currentView) void fitBounds(bounds, fitOptions)
  }

  return (
    <div className={cn("@container/geo min-w-0 border bg-card", className)}>
      <div className="flex flex-wrap items-center justify-between gap-2 border-b bg-muted/40 px-3 py-2">
        {heading}
        <div className="ml-auto flex max-w-full flex-wrap items-center gap-2">
          <div className="flex flex-wrap items-center gap-1">
            {layout.focusBounds && (
              <>
                <Button
                  size="xs"
                  variant={currentView === "focus" ? "secondary" : "ghost"}
                  aria-pressed={currentView === "focus"}
                  onClick={() => changeView("focus")}
                >
                  {labels.focus}
                </Button>
                <Button
                  size="xs"
                  variant={currentView === "world" ? "secondary" : "ghost"}
                  aria-pressed={currentView === "world"}
                  onClick={() => changeView("world")}
                >
                  {labels.world}
                </Button>
              </>
            )}
            {onShowConnectionsChange && (
              <Button
                size="xs"
                variant={showConnections ? "secondary" : "ghost"}
                aria-pressed={showConnections}
                onClick={() => onShowConnectionsChange(!showConnections)}
              >
                {labels.connections}
              </Button>
            )}
            {onShowCandidatesChange && (
              <Button
                size="xs"
                variant={showCandidates ? "secondary" : "ghost"}
                aria-pressed={showCandidates}
                disabled={!showConnections}
                onClick={() => onShowCandidatesChange(!showCandidates)}
              >
                {labels.candidates}
              </Button>
            )}
          </div>
          <div className="flex items-center gap-1">
            <Button
              size="icon-xs"
              variant="ghost"
              title={labels.zoomIn}
              aria-label={labels.zoomIn}
              onClick={() => void zoomIn()}
            >
              <Plus />
            </Button>
            <Button
              size="icon-xs"
              variant="ghost"
              title={labels.zoomOut}
              aria-label={labels.zoomOut}
              onClick={() => void zoomOut()}
            >
              <Minus />
            </Button>
            <Button
              size="icon-xs"
              variant="ghost"
              title={labels.reset}
              aria-label={labels.reset}
              onClick={() => {
                resetPositions()
                void fitBounds(bounds, fitOptions)
              }}
            >
              <RotateCcw />
            </Button>
            {layout.countryOnly && (
              <Tooltip>
                <TooltipTrigger
                  render={
                    <Button
                      size="icon-xs"
                      variant="ghost"
                      className="text-muted-foreground"
                      aria-label={t("geo.countryOnlyTitle")}
                    />
                  }
                >
                  <Info aria-hidden />
                </TooltipTrigger>
                <TooltipContent side="bottom" className="wrap-anywhere">
                  {labels.countryOnly}
                </TooltipContent>
              </Tooltip>
            )}
          </div>
        </div>
      </div>

      <div
        className={cn(
          "grid min-w-0",
          sidebar && "@min-[60rem]/geo:grid-cols-[minmax(0,1fr)_260px]"
        )}
      >
        <div
          ref={mapRegion}
          role="region"
          aria-label={labels.map}
          className="relative h-64 min-w-0 bg-background sm:h-96"
        >
          <GeoLabelProvider>
            <ReactFlow<GeoFlowNode, GeoFlowEdge>
              id={id}
              className={cn("geo-topology-canvas", !interactive && "geo-topology-overview")}
              defaultNodes={flowNodes}
              edges={flowEdges}
              nodeTypes={nodeTypes}
              edgeTypes={edgeTypes}
              nodeOrigin={nodeOrigin}
              minZoom={minZoom}
              maxZoom={maxZoom}
              nodesDraggable={interactive}
              nodesConnectable={false}
              nodesFocusable={false}
              edgesFocusable={false}
              elementsSelectable={false}
              panOnDrag
              zoomOnScroll={interactive}
              zoomOnPinch
              zoomOnDoubleClick={false}
              panActivationKeyCode={null}
              zoomActivationKeyCode={null}
              preventScrolling={interactive}
              noPanClassName={interactive ? undefined : "geo-topology-no-pan"}
              deleteKeyCode={null}
              onNodeClick={onNodeSelect && ((_, node) => node.data.onSelect?.(node.id))}
              onEdgeClick={onEdgeSelect && ((_, edge) => onEdgeSelect(edge.id))}
              onPaneClick={onEdgeSelect && (() => onEdgeSelect(undefined))}
              {...dragHandlers}
              proOptions={{ hideAttribution: true }}
            >
              <ViewportPortal>
                <svg
                  aria-hidden="true"
                  className="pointer-events-none absolute top-0 left-0 -z-10 overflow-visible"
                  width={layout.worldBounds.width}
                  height={layout.worldBounds.height}
                  fill="none"
                >
                  <path
                    d={dots}
                    stroke="var(--muted-foreground)"
                    strokeOpacity={0.38}
                    strokeWidth={2.8}
                    strokeLinecap="round"
                  />
                  {(["lan", "unlocated"] as const).map((kind) => {
                    const dock = layout.docks[kind]
                    if (!dock) return null
                    return (
                      <g key={kind}>
                        <rect
                          {...dock}
                          fill="var(--background)"
                          fillOpacity={0.82}
                          stroke="var(--muted-foreground)"
                          strokeOpacity={0.5}
                          strokeWidth={1}
                          strokeDasharray="4 3"
                          vectorEffect="non-scaling-stroke"
                        />
                        <text
                          x={dock.x}
                          y={dock.y - 5}
                          fill="var(--muted-foreground)"
                          className="text-ui"
                        >
                          {labels[kind]}
                        </text>
                      </g>
                    )
                  })}
                  <GeoLeaderLines anchors={layout.anchors} />
                </svg>
              </ViewportPortal>
            </ReactFlow>
          </GeoLabelProvider>
        </div>
        {sidebar?.(changeView)}
      </div>
    </div>
  )
}


function GeoLeaderLines({ anchors }: { anchors: ReadonlyMap<string, GeoPoint> }) {
  const nodes = useStore((state) => state.nodes as GeoFlowNode[])
  return (
    <g stroke="var(--muted-foreground)" fill="var(--muted-foreground)" opacity={0.45}>
      {nodes.map(({ id, position }) => {
        const anchor = anchors.get(id)
        if (!anchor) return null

        const distance = Math.hypot(position.x - anchor.x, position.y - anchor.y)
        if (distance <= 8) return null

        return (
          <g key={id} opacity={Math.min(1, (distance - 8) / 4)}>
            <line
              x1={anchor.x}
              y1={anchor.y}
              x2={position.x}
              y2={position.y}
              strokeWidth={1}
              vectorEffect="non-scaling-stroke"
            />
            <circle cx={anchor.x} cy={anchor.y} r={2.5} stroke="none" />
          </g>
        )
      })}
    </g>
  )
}
