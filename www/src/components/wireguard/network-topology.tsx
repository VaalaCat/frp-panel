import {
  useCallback,
  useEffect,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
} from "react"
import { useTranslation } from "react-i18next"
import {
  ReactFlow,
  ReactFlowProvider,
  Background,
  Controls,
  useReactFlow,
} from "@xyflow/react"
import "@xyflow/react/dist/style.css"
import type { WireGuardConfig } from "@/lib/pb/types_wg"
import { GetNetworkTopologyResponse } from "@/lib/pb/api_wg"
import type { ConnectionPair } from "@/lib/wireguard-connections"
import { memberName } from "@/lib/wireguard-connections"
import { updateOverflowTitle } from "@/lib/utils"
import {
  forceLayout,
  nextTopologyView,
  type TopologyView,
} from "@/lib/wireguard-topology-layout"
import { useFlowAriaLabels } from "@/hooks/use-flow-aria-labels"
import { OverviewSection } from "@/components/base/detail-overview"
import { RuntimeGraphField } from "@/components/base/runtime-graph"
import { Button } from "@/components/ui/button"
import { Tabs, TabsList, TabsTrigger, TabsContent } from "@/components/ui/tabs"
import { MaximizeIcon, MinimizeIcon, PlusIcon, XIcon } from "lucide-react"
import { useForceDrag, useTopologyNodes } from "./graph-interaction"
import { MemberNode, type GraphNode, type GraphEdge } from "./member-node"
import { ConnectionEdge } from "./connection-edge"
import { WGSelect, InterfacePicker, InterfaceName } from "./controls"
import { InterfaceRuntime } from "./interface-runtime"
import { ConnectionDetails } from "./connection-details"
import { RoutePanel, RoutePath, type SelectedRoute } from "./route-panel"
import { LinkEditor } from "./link-editor"
import { DiagnoseDialog } from "./diagnose-dialog"
import "./wireguard.css"
const nodeTypes = { member: MemberNode }
const edgeTypes = { connection: ConnectionEdge }
const topologyFitView = { padding: 0.2, maxZoom: 1 }
// 节点标题 36px + 「N · 接口」行 36px；只有一个接口的节点不画节点框，画成一行。
const hostHeaderHeight = 72
// 有节点身份的接口画在所属节点里，图节点 id 是 `agent:<agentId>`；其余接口各自一个图节点。
const agentNodePrefix = "agent:"
const topologyNodeId = (member: WireGuardConfig) =>
  member.agentId && member.memberKind !== "external"
    ? agentNodePrefix + member.agentId
    : String(member.id)
const isAgentNode = (id: string) => id.startsWith(agentNodePrefix)
const isHostFrame = (id: string, children: readonly WireGuardConfig[]) =>
  isAgentNode(id) && children.length > 1
export function NetworkTopology(props: {
  networkId: string
  members: readonly WireGuardConfig[]
  pairs: readonly ConnectionPair[]
  planned?: GetNetworkTopologyResponse
}) {
  return (
    <ReactFlowProvider>
      <Topology {...props} />
    </ReactFlowProvider>
  )
}
function Topology({
  networkId,
  members,
  pairs,
  planned,
}: {
  networkId: string
  members: readonly WireGuardConfig[]
  pairs: readonly ConnectionPair[]
  planned?: GetNetworkTopologyResponse
}) {
  const { t } = useTranslation()
  const ariaLabelConfig = useFlowAriaLabels()
  const [selected, setSelected] = useState("")
  const [localPerspective, setLocalPerspective] = useState<number>()
  const [scope, setScope] = useState("whole")
  const [center, setCenter] = useState(members[0]?.id ?? 0)
  const [expanded, setExpanded] = useState(new Set<number>())
  const [history, setHistory] = useState<Set<number>[]>([])
  const [collapsed, setCollapsed] = useState(new Set<string>())
  const [path, setPath] = useState<SelectedRoute>()
  const [fullscreen, setFullscreen] = useState(false)
  const [creating, setCreating] = useState(false)
  const canvas = useRef<HTMLDivElement>(null)
  // 量到的容器尺寸和布局所用的宽高比；量到之前先按 1.5 排。
  const [view, setView] = useState<TopologyView>()
  const aspect = view?.aspect ?? 1.5
  useLayoutEffect(() => {
    const element = canvas.current!
    // 隐藏时量不出，沿用上一次。
    const measure = () => {
      if (element.clientWidth && element.clientHeight)
        setView((current) =>
          nextTopologyView(current, {
            width: element.clientWidth,
            height: element.clientHeight,
          })
        )
    }
    measure()
    const observer = new ResizeObserver(measure)
    observer.observe(element)
    return () => observer.disconnect()
  }, [])
  const { fitView } = useReactFlow<GraphNode, GraphEdge>()
  const select = useCallback((id: string) => setSelected(id), [])
  const toggleHost = useCallback(
    (id: string) =>
      setCollapsed((before) => {
        const next = new Set(before)
        if (next.has(id)) next.delete(id)
        else next.add(id)
        return next
      }),
    []
  )
  useEffect(() => {
    if (!fullscreen) return
    const onKey = (event: KeyboardEvent) => {
      if (event.key === "Escape") setFullscreen(false)
    }
    document.addEventListener("keydown", onKey)
    return () => document.removeEventListener("keydown", onKey)
  }, [fullscreen])
  const adjacent = useCallback(
    (ids: readonly number[]) =>
      new Set([
        ...ids,
        ...pairs.flatMap((pair) =>
          pair.directions.some((direction) => ids.includes(direction.localId))
            ? pair.directions.map((direction) => direction.localId)
            : []
        ),
      ]),
    [pairs]
  )
  const visibleIds = useMemo(() => {
    const ids =
      scope === "whole"
        ? new Set(members.map((member) => member.id))
        : new Set([...adjacent([center]), ...expanded])
    path?.trace.interfaceIds.forEach((id) => ids.add(id))
    return ids
  }, [scope, members, adjacent, center, expanded, path])
  const visible = useMemo(
    () => members.filter((member) => visibleIds.has(member.id)),
    [members, visibleIds]
  )
  const selectedMember = members.find(
    (member) => String(member.id) === selected
  )
  const selectedPair = pairs.find((pair) => `link:${pair.id}` === selected)
  const positions = useMemo(() => {
    const groups = new Map<string, WireGuardConfig[]>()
    for (const member of visible) {
      const root = topologyNodeId(member)
      groups.set(root, [...(groups.get(root) ?? []), member])
    }
    const boxes = [...groups].map(([id, children]) => ({
      id,
      width: 260,
      height: isHostFrame(id, children)
        ? hostHeaderHeight + (collapsed.has(id) ? 0 : children.length * 46 + 10)
        : 38,
    }))
    const roots = new Map(
      [...groups].flatMap(([id, children]) =>
        children.map((child) => [String(child.id), id] as const)
      )
    )
    // 只画两端接口都画出来的连接；局部范围按连接找邻居，接口可能不在 members 里。
    const drawnPairs = pairs.filter((pair) =>
      pair.directions.every((direction) => roots.has(String(direction.localId)))
    )
    const links = drawnPairs.flatMap((pair) => {
      const source = roots.get(String(pair.directions[0].localId))!,
        target = roots.get(String(pair.directions[1].localId))!
      return source !== target ? [{ source, target }] : []
    })
    const structureKey = [
      boxes
        .map((box) => box.id)
        .sort()
        .join(","),
      links
        .map((link) =>
          link.source < link.target
            ? `${link.source}<->${link.target}`
            : `${link.target}<->${link.source}`
        )
        .sort()
        .join(","),
    ].join("|")
    return {
      groups,
      roots,
      boxes,
      drawnPairs,
      structureKey,
      placed: forceLayout(boxes, links, aspect),
    }
  }, [visible, collapsed, pairs, aspect])
  const layoutKey = `${networkId}:${scope}:${scope === "local" ? center : 0}:${aspect}:${positions.structureKey}`
  // 容器尺寸变了只重新适配；布局（layoutKey）变了才重置拖动过的位置。
  const fitKey = `${layoutKey}:${view?.container.width}x${view?.container.height}`
  const fittedKey = useRef(fitKey)
  useEffect(() => {
    // 首次由 fitView 属性适配；范围、中心、连线结构或容器尺寸变了，同样回到全局视图。
    if (fittedKey.current === fitKey) return
    fittedKey.current = fitKey
    void fitView(topologyFitView)
  }, [fitKey, fitView])
  const seeds = useMemo(() => {
    const nodes: GraphNode[] = []
    const pathSteps = (config: WireGuardConfig) =>
      path?.trace.interfaceIds.flatMap((step, index) =>
        step === config.id ? [index] : []
      )
    for (const [id, children] of positions.groups) {
      const frame = isHostFrame(id, children)
      const box = positions.boxes.find((box) => box.id === id)!
      // 节点框选中的是节点；一行画出的节点或接口选中的是这个接口。
      const selectionId = frame ? id : String(children[0].id)
      const dimmed =
        !!path &&
        !children.some((child) => path.trace.interfaceIds.includes(child.id))
      nodes.push({
        id,
        type: "member",
        zIndex: 2,
        position: positions.placed[id],
        width: 260,
        height: box.height,
        style: { width: 260, height: box.height, opacity: dimmed ? 0.3 : 1 },
        data: {
          config: children[0],
          host: frame,
          single: !frame && isAgentNode(id),
          selectionId,
          selected:
            selected === selectionId ||
            (frame &&
              collapsed.has(id) &&
              children.some((child) => String(child.id) === selected)),
          related: false,
          height: box.height,
          onSelect: select,
          memberCount: frame ? children.length : undefined,
          expanded: !collapsed.has(id),
          onExpand: toggleHost,
          pathSteps: frame ? undefined : pathSteps(children[0]),
        },
      })
      if (frame && !collapsed.has(id))
        children.forEach((config, index) =>
          nodes.push({
            id: String(config.id),
            type: "member",
            zIndex: 3,
            parentId: id,
            extent: "parent",
            position: { x: 8, y: hostHeaderHeight + 8 + index * 46 },
            width: 244,
            height: 38,
            style: {
              width: 244,
              height: 38,
              opacity:
                path && !path.trace.interfaceIds.includes(config.id) ? 0.3 : 1,
            },
            data: {
              config,
              host: false,
              selectionId: String(config.id),
              selected: selected === String(config.id),
              related: false,
              height: 38,
              onSelect: select,
              pathSteps: pathSteps(config),
            },
          })
        )
    }
    return nodes
  }, [positions, selected, path, select, toggleHost, collapsed])
  const graph = useTopologyNodes(seeds, layoutKey)
  const edges = useMemo<GraphEdge[]>(
    () =>
      positions.drawnPairs
        .map((pair) => {
          const ids = pair.directions.map((direction) => direction.localId)
          // 接口画在展开的节点框里时连到接口行；节点框折叠了或节点画成一行时连到节点。
          const endpoint = (id: number) => {
            const root = positions.roots.get(String(id))!
            return isHostFrame(root, positions.groups.get(root)!) &&
              !collapsed.has(root)
              ? String(id)
              : root
          }
          const inPath =
            path?.trace.interfaceIds.some(
              (id, index) =>
                index > 0 &&
                ((id === ids[0] &&
                  path.trace.interfaceIds[index - 1] === ids[1]) ||
                  (id === ids[1] &&
                    path.trace.interfaceIds[index - 1] === ids[0]))
            ) ?? false
          return {
            id: `link:${pair.id}`,
            type: "connection",
            zIndex: 0,
            source: endpoint(ids[0]),
            target: endpoint(ids[1]),
            sourceHandle: "out",
            targetHandle: "in",
            data: {
              pair,
              path: inPath,
              selected: selected === `link:${pair.id}`,
              dimmed: !!path && !inPath,
            },
          }
        })
        .filter((edge) => edge.source !== edge.target),
    [positions, collapsed, path, selected]
  )
  const drag = useForceDrag(
    layoutKey,
    graph.getNodes,
    edges,
    graph.onNodesChange
  )
  const expand = (id: number) => {
    setHistory([...history, new Set(expanded)])
    setExpanded(new Set([...expanded, ...adjacent([id])]))
  }
  const current =
    selectedMember ??
    members.find((member) => topologyNodeId(member) === selected)
  return (
    <div
      className={`wg-topology min-w-0 ${fullscreen ? "fixed inset-0 z-50 overflow-auto bg-background p-0" : ""}`}
    >
      <OverviewSection
        title={t("wg.topology")}
        actions={
          <>
            <DiagnoseDialog
              networkId={networkId}
              members={members}
              initialSourceId={current?.id}
            />
            <Button variant="outline" onClick={() => setCreating(true)}>
              <PlusIcon data-icon="inline-start" />
              {t("wg.createLink")}
            </Button>
            <Button
              variant="outline"
              size="icon"
              title={t(fullscreen ? "wg.exitFullscreen" : "wg.fullscreen")}
              aria-label={t(fullscreen ? "wg.exitFullscreen" : "wg.fullscreen")}
              onClick={() => setFullscreen(!fullscreen)}
            >
              {fullscreen ? <MinimizeIcon /> : <MaximizeIcon />}
            </Button>
          </>
        }
      >
        <div className="flex min-w-0 flex-wrap items-end gap-2">
          <div className="w-48">
            <WGSelect
              label={t("wg.scope")}
              value={scope}
              items={[
                { value: "whole", label: t("wg.whole") },
                { value: "local", label: t("wg.local") },
              ]}
              onChange={(value) => setScope(String(value))}
            />
          </div>
          {scope === "local" && (
            <div className="w-64">
              <InterfacePicker
                label={t("wg.center")}
                value={center}
                members={members}
                onChange={(id) => {
                  setCenter(id)
                  setExpanded(new Set())
                  setHistory([])
                }}
              />
            </div>
          )}
        </div>
        <div className="grid min-w-0 items-start gap-3 xl:grid-cols-[minmax(0,1fr)_20rem]">
          <div
            ref={canvas}
            // svh：手机地址栏收放时画布高度不变，否则每次滚动都会重新布局。
            className="relative h-[60svh] min-h-96 min-w-0 bg-muted/20"
            role="group"
            aria-label={t("wg.topology")}
          >
            <ReactFlow<GraphNode, GraphEdge>
              zIndexMode="manual"
              nodes={graph.nodes}
              edges={edges}
              nodeTypes={nodeTypes}
              edgeTypes={edgeTypes}
              ariaLabelConfig={ariaLabelConfig}
              onNodesChange={graph.onNodesChange}
              onNodeClick={(_event, node) => select(node.data.selectionId)}
              onEdgeClick={(_event, edge) => {
                setLocalPerspective(undefined)
                select(edge.id)
              }}
              onNodeDragStart={drag.start}
              onNodeDrag={drag.drag}
              onNodeDragStop={drag.stop}
              nodesConnectable={false}
              fitView
              fitViewOptions={topologyFitView}
              minZoom={0.15}
              maxZoom={2}
              panOnDrag
              zoomOnScroll
              zoomOnPinch
              preventScrolling
              selectNodesOnDrag={false}
              proOptions={{ hideAttribution: true }}
            >
              <Background />
              <Controls showInteractive={false} />
            </ReactFlow>
            {!members.length && (
              <p className="pointer-events-none absolute inset-0 flex items-center justify-center p-4 text-ui color-muted">
                {t("wg.empty")}
              </p>
            )}
          </div>
          <aside
            className="flex min-w-0 flex-col gap-3 text-table"
            aria-label={t("wg.select")}
          >
            {scope === "local" && history.length > 0 && (
              <div className="flex flex-wrap gap-1">
                <Button
                  variant="outline"
                  onClick={() => {
                    setExpanded(history.at(-1)!)
                    setHistory(history.slice(0, -1))
                  }}
                >
                  {t("wg.undoExpand")}
                </Button>
                <Button
                  variant="outline"
                  onClick={() => {
                    setExpanded(new Set())
                    setHistory([])
                  }}
                >
                  {t("wg.resetScope")}
                </Button>
              </div>
            )}
            {selectedPair ? (
              <OverviewSection title={t("wg.connectionDetails")}>
                <ConnectionDetails
                  key={selected}
                  pair={selectedPair}
                  localInterfaceId={
                    localPerspective &&
                    selectedPair.directions.some(
                      (direction) => direction.localId === localPerspective
                    )
                      ? localPerspective
                      : selectedPair.directions[0].localId
                  }
                  members={members}
                />
              </OverviewSection>
            ) : current ? (
              <OverviewSection title={t("wg.interfaceDetails")}>
                <InterfaceName config={current} />
                <RuntimeGraphField label={t("wg.interfaceName")}>
                  {current.interfaceName || "—"}
                </RuntimeGraphField>
                {scope === "local" && (
                  <Button
                    variant="outline"
                    className="self-start"
                    onClick={() => expand(current.id)}
                  >
                    {t("wg.expandNeighbors")}
                  </Button>
                )}
                <Tabs defaultValue="routes">
                  <TabsList>
                    <TabsTrigger value="routes">{t("wg.routes")}</TabsTrigger>
                    <TabsTrigger value="runtime">{t("wg.runtime")}</TabsTrigger>
                  </TabsList>
                  <TabsContent value="routes">
                    <RoutePanel
                      key={current.id}
                      sourceId={current.id}
                      members={members}
                      planned={planned ?? GetNetworkTopologyResponse.create()}
                      onPath={setPath}
                    />
                  </TabsContent>
                  <TabsContent value="runtime">
                    <InterfaceRuntime config={current} members={members} />
                  </TabsContent>
                </Tabs>
                <section className="flex min-w-0 flex-col gap-1">
                  <h3 className="text-ui color-muted">{t("wg.connections")}</h3>
                  {pairs
                    .filter((pair) =>
                      pair.directions.some(
                        (direction) => direction.localId === current.id
                      )
                    )
                    .map((pair) => {
                      const direction = pair.directions.find(
                        (direction) => direction.localId === current.id
                      )!
                      const peer = members.find(
                        (member) => member.id === direction.peerId
                      )
                      return (
                        <Button
                          key={pair.id}
                          variant="outline"
                          className="h-auto min-h-10 items-start justify-between p-2 text-left"
                          onClick={() => {
                            setLocalPerspective(current.id)
                            select(`link:${pair.id}`)
                          }}
                        >
                          <span className="flex min-w-0 flex-1 flex-col">
                            <span
                              className="truncate"
                              onMouseEnter={updateOverflowTitle}
                              onFocus={updateOverflowTitle}
                            >
                              {memberName(peer)}
                            </span>
                            <span className="flex min-w-0 items-baseline gap-1 text-ui color-muted">
                              <span
                                className="min-w-0 truncate"
                                onMouseEnter={updateOverflowTitle}
                                onFocus={updateOverflowTitle}
                              >
                                {direction.observed?.runtimeEndpoint ?? "—"}
                              </span>
                              <span className="shrink-0">
                                ·{" "}
                                {direction.observed?.activeTransport.toUpperCase() ||
                                  t("wg.unknown")}
                              </span>
                            </span>
                          </span>
                          <span className="shrink-0 text-ui color-muted">
                            {t(pair.used ? "wg.inUse" : "wg.unused")}
                          </span>
                        </Button>
                      )
                    })}
                </section>
              </OverviewSection>
            ) : (
              <p className="border p-3 text-ui color-muted">{t("wg.select")}</p>
            )}
            {path && (
              <OverviewSection
                title={t("wg.pathDetails")}
                actions={
                  <Button
                    variant="ghost"
                    size="icon-sm"
                    aria-label={t("wg.closePath")}
                    title={t("wg.closePath")}
                    onClick={() => setPath(undefined)}
                  >
                    <XIcon />
                  </Button>
                }
              >
                <RoutePath
                  path={path}
                  members={members}
                  onSelect={(id) => select(String(id))}
                />
              </OverviewSection>
            )}
          </aside>
        </div>
      </OverviewSection>
      {creating && (
        <LinkEditor members={members} onClose={() => setCreating(false)} />
      )}
    </div>
  )
}
