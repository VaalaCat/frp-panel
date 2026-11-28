import {
  useCallback,
  useId,
  useLayoutEffect,
  useRef,
  useState,
  type ReactNode,
} from "react"
import {
  ReactFlow,
  BaseEdge,
  useUpdateNodeInternals,
  type Node,
  type NodeProps,
  type Edge,
  type EdgeProps,
} from "@xyflow/react"
import "@xyflow/react/dist/style.css"
import { useFlowAriaLabels } from "@/hooks/use-flow-aria-labels"
import { BaseNode } from "./base-node"
import {
  layoutRuntimeGraph,
  runtimeGraphRailPath,
  runtimeGraphDeploymentBranchPath,
  type RuntimeLayoutNode,
  type RuntimeGraphView,
  runtimeGraphHorizontalBypass,
  runtimeGraphHorizontalPorts,
  runtimeGraphBypassPath,
  runtimeGraphRailKey,
  runtimeGraphRailLanes,
  runtimeGraphSelection,
  RUNTIME_RAIL_GAP,
} from "@/lib/runtime-graph-layout"

export type RuntimeFlowNode = RuntimeLayoutNode & {
  content: ReactNode
  label?: string
  details?: ReactNode
}
export type RuntimeFlowEdge = {
  source: string
  target: string
  label: string
  kind: "configured" | "request"
}
type FlowNode = Node<
  {
    resource: RuntimeFlowNode
    height: number
    inputs: { id: string; side: "left" | "right"; y: number }[]
    outputs: { id: string; side: "left" | "right"; y: number }[]
    selected: boolean
    related: boolean
    onContentHeightChange(id: string, height: number): void
    onSelect(id: string): void
  },
  "resource"
>
type FlowEdge = Edge<{
  kind: RuntimeFlowEdge["kind"]
  railX?: number
  branch?: { trunk: number; y: number }
  bypassY?: number
  bypassLane?: number
  emphasis: "related" | "dimmed" | undefined
}>

function ResourceNode({ id, data }: NodeProps<FlowNode>) {
  const updateNodeInternals = useUpdateNodeInternals()
  const reportContentHeight = data.onContentHeightChange
  const inputSignature = data.inputs
    .map((input) => `${input.id}:${input.side}:${input.y}`)
    .join("|")
  const outputSignature = data.outputs
    .map((output) => `${output.id}:${output.side}:${output.y}`)
    .join("|")
  const onContentHeightChange = useCallback(
    (height: number) => reportContentHeight(id, height),
    [id, reportContentHeight]
  )
  useLayoutEffect(() => {
    updateNodeInternals(id)
  }, [id, inputSignature, outputSignature, updateNodeInternals])
  return (
    <BaseNode
      kind={data.resource.kind}
      height={data.height}
      inputs={data.inputs}
      outputs={data.outputs}
      selected={data.selected}
      related={data.related}
      external={data.resource.external}
      label={data.resource.label}
      onContentHeightChange={onContentHeightChange}
      onSelect={() => data.onSelect(id)}
    >
      {data.resource.content}
    </BaseNode>
  )
}

export function RuntimeRelationshipEdge(
  props: EdgeProps<FlowEdge> & {
    path?: string
    sourcePort?: boolean
    targetPort?: boolean
  }
) {
  const request = props.data?.kind === "request"
  const source = { x: props.sourceX, y: props.sourceY }
  const target = { x: props.targetX, y: props.targetY }
  const end = {
    x: target.x + (props.targetPosition === "right" ? 6 : -6) * Number(request),
    y: target.y,
  }
  const distance = end.x - source.x
  const bypassY = props.data?.bypassY
  const path =
    props.path ??
    (props.data?.branch
      ? runtimeGraphDeploymentBranchPath(
          source,
          end,
          props.data.branch.trunk,
          props.data.railX!,
          props.data.branch.y
        )
      : bypassY !== undefined
      ? runtimeGraphBypassPath(
          source,
          end,
          bypassY,
          props.data?.bypassLane ?? 0
        )
      : props.data?.railX === undefined
        ? `M${source.x},${source.y} C${source.x + distance * 0.45},${source.y} ${end.x - distance * 0.45},${end.y} ${end.x},${end.y}`
        : runtimeGraphRailPath(source, end, props.data.railX))
  return (
    <g className="runtime-flow-edge" data-emphasis={props.data?.emphasis}>
      <BaseEdge
        path={path}
        markerEnd={request ? props.markerEnd : undefined}
        style={{ strokeDasharray: request ? undefined : "5 4" }}
      />
      {props.sourcePort !== false && (
        <circle
          className="runtime-flow-port"
          cx={source.x}
          cy={source.y}
          r={2.5}
        />
      )}
      {props.targetPort !== false && (
        <circle
          className="runtime-flow-port"
          cx={target.x}
          cy={target.y}
          r={2.5}
        />
      )}
    </g>
  )
}
const nodeTypes = { resource: ResourceNode }
const edgeTypes = { relationship: RuntimeRelationshipEdge }

export default function RuntimeFlow({
  nodes: resources,
  edges: relationships,
  view,
  selectedId,
  railCount = 1,
  arrangement = "linear",
  onSelect,
}: {
  nodes: RuntimeFlowNode[]
  edges: RuntimeFlowEdge[]
  view: RuntimeGraphView
  selectedId?: string
  railCount?: number
  arrangement?: "linear" | "deployment"
  onSelect(id: string): void
}) {
  const container = useRef<HTMLDivElement>(null)
  const [bounds, setBounds] = useState({ width: 0, compact: false })
  const [contentHeights, setContentHeights] = useState<Record<string, number>>(
    {}
  )
  const arrowId = `runtime-arrow-${useId().replace(/:/g, "")}`
  const ariaLabelConfig = useFlowAriaLabels()
  useLayoutEffect(() => {
    const element = container.current!
    const media = matchMedia("(max-width: 800px)")
    const observer = new ResizeObserver(([entry]) => {
      setBounds((previous) =>
        previous.width === entry.contentRect.width &&
        previous.compact === media.matches
          ? previous
          : { width: entry.contentRect.width, compact: media.matches }
      )
    })
    const onMediaChange = () =>
      setBounds((previous) => ({ ...previous, compact: media.matches }))
    observer.observe(element)
    media.addEventListener("change", onMediaChange)
    return () => {
      observer.disconnect()
      media.removeEventListener("change", onMediaChange)
    }
  }, [])
  const onContentHeightChange = useCallback((id: string, height: number) => {
    setContentHeights((previous) =>
      previous[id] === height ? previous : { ...previous, [id]: height }
    )
  }, [])
  const measuredResources = resources.map((node) => ({
    ...node,
    contentHeight: contentHeights[node.id],
  }))
  let layout = layoutRuntimeGraph(
    measuredResources,
    bounds.width,
    view,
    bounds.compact,
    railCount,
    arrangement
  )
  const verticalLanes = runtimeGraphRailLanes(relationships, layout.nodes)
  if (
    (layout.mode === "vertical" || layout.mode === "grid") &&
    verticalLanes.count > railCount
  )
    layout = layoutRuntimeGraph(
      measuredResources,
      bounds.width,
      view,
      bounds.compact,
      verticalLanes.count,
      arrangement
    )
  const selection = runtimeGraphSelection(selectedId, resources, relationships)
  const byId = new Map(layout.nodes.map((node) => [node.id, node]))
  const contents = new Map(resources.map((node) => [node.id, node]))
  const lastColumn = Math.max(0, ...layout.nodes.map((node) => node.column))
  const outputSide = (edge: RuntimeFlowEdge): "left" | "right" => {
    const source = byId.get(edge.source)!,
      target = byId.get(edge.target)!
    if (
      layout.mode === "vertical" ||
      (layout.mode === "grid" && source.parentId)
    )
      return "right"
    if (layout.mode === "staged") {
      if (source.kind === "endpoint" && source.column === 0) return "left"
      if (target.kind === "endpoint" && target.column === lastColumn)
        return "right"
    }
    return runtimeGraphHorizontalPorts(source, target).sourceSide
  }
  const nodes: FlowNode[] = layout.nodes.map((node) => {
    const incoming = relationships.filter((edge) => edge.target === node.id)
    const incomingSources = [...new Set(incoming.map((edge) => edge.source))]
    const outgoing = relationships.filter(
      (edge) => edge.source === node.id && byId.has(edge.target)
    )
    const outputSides = [...new Set(outgoing.map(outputSide))]
    const vertical = layout.mode === "vertical" || layout.mode === "grid"
    const staged = layout.mode === "staged"
    const endpoint = node.kind === "endpoint"
    const center = node.headerHeight / 2
    return {
      id: node.id,
      type: "resource",
      parentId: node.parentId,
      position: node.position,
      width: node.width,
      height: node.height,
      measured: { width: node.width, height: node.height },
      zIndex: node.kind === "host" ? 0 : node.kind === "connector" ? 10 : 20,
      data: {
        resource: contents.get(node.id)!,
        height: node.height,
        inputs: incomingSources.map((source, index) => ({
          id: `in:${source}`,
          side:
            layout.mode === "vertical" ||
            (layout.mode === "grid" && byId.get(source)?.parentId) ||
            (staged && endpoint && node.column === lastColumn)
              ? "right"
              : staged &&
                  byId.get(source)!.kind === "endpoint" &&
                  byId.get(source)!.column === 0
                ? "left"
                : runtimeGraphHorizontalPorts(byId.get(source)!, node)
                    .targetSide,
          y:
            center -
            (vertical &&
            incoming[0]?.kind === "request" &&
            (!endpoint || outgoing.length)
              ? 6
              : 0) +
            (index - (incomingSources.length - 1) / 2) *
              Math.min(
                8,
                (node.headerHeight - 12) /
                  Math.max(1, incomingSources.length - 1)
              ),
        })),
        outputs: outputSides.map((side) => ({
          id: `out:${side}`,
          side,
          y:
            center +
            (vertical &&
            outgoing[0]?.kind === "request" &&
            (!endpoint || incoming.length)
              ? 6
              : 0),
        })),
        selected: node.id === selectedId,
        related: selection.nodes.has(node.id),
        onContentHeightChange,
        onSelect,
      },
      style: { width: node.width, height: node.height, pointerEvents: "all" },
    }
  })
  const rootOf = (id: string) => {
    let node = byId.get(id)!
    while (node.parentId) node = byId.get(node.parentId)!
    return node
  }
  const mobileRail =
    Math.max(
      0,
      ...layout.nodes
        .filter((node) => !node.parentId)
        .map((node) => node.absolute.x + node.width)
    ) + 16
  const horizontalBypass = (edge: RuntimeFlowEdge) => {
    if (layout.mode === "vertical" || layout.mode === "grid") return undefined
    if (
      layout.mode === "staged" &&
      (byId.get(edge.source)!.kind === "endpoint" ||
        byId.get(edge.target)!.kind === "endpoint")
    )
      return undefined
    return runtimeGraphHorizontalBypass(edge.source, edge.target, layout.nodes)
  }
  const bypassLanes = runtimeGraphRailLanes(
    relationships.filter(
      (edge) =>
        byId.has(edge.source) &&
        byId.has(edge.target) &&
        horizontalBypass(edge) !== undefined
    ),
    layout.nodes,
    "x"
  )
  const edges: FlowEdge[] = relationships.flatMap((edge, index) => {
    if (!byId.has(edge.source) || !byId.has(edge.target)) return []
    const verticalLane =
      verticalLanes.lanes.get(runtimeGraphRailKey(edge, byId)) ?? 0
    const bypassLane = bypassLanes.lanes.get(
      runtimeGraphRailKey(edge, byId, "x")
    )
    let railX: number | undefined
    let branch: { trunk: number; y: number } | undefined
    if (layout.mode === "vertical")
      railX = mobileRail + verticalLane * layout.railGap
    else if (layout.mode === "grid") {
      const source = byId.get(edge.source)!
      const sourceRoot = rootOf(edge.source)
      const targetRoot = rootOf(edge.target)
      railX = source.parentId
        ? sourceRoot.absolute.x +
          sourceRoot.width +
          16 +
          verticalLane * layout.railGap
        : targetRoot.absolute.x - 24
      if (!source.parentId) {
        const firstColumn = Math.min(
          ...layout.nodes
            .filter((node) => node.kind === "host" && !node.parentId)
            .map((node) => node.absolute.x)
        )
        if (targetRoot.absolute.x > firstColumn)
          branch = { trunk: firstColumn - 24, y: targetRoot.absolute.y - 12 }
      }
    } else if (layout.mode === "staged" && edge.kind === "request") {
      const source = rootOf(edge.source),
        target = rootOf(edge.target)
      if (source.kind === "endpoint" && source.column === 0)
        railX = Math.max(6, Math.min(source.absolute.x, target.absolute.x) - 16)
      else if (target.kind === "endpoint" && target.column === lastColumn)
        railX = Math.min(
          bounds.width - 6,
          Math.max(
            source.absolute.x + source.width,
            target.absolute.x + target.width
          ) + 16
        )
    }
    const bypass = horizontalBypass(edge)
    return [
      {
        id: `${edge.source}:${edge.target}:${index}`,
        source: edge.source,
        target: edge.target,
        sourceHandle: `out:${outputSide(edge)}`,
        targetHandle: `in:${edge.source}`,
        type: "relationship",
        zIndex: 100,
        ariaLabel: edge.label,
        markerEnd:
          edge.kind === "request"
            ? selection.edges.has(index)
              ? `${arrowId}-related`
              : arrowId
            : undefined,
        data: {
          kind: edge.kind,
          railX,
          branch,
          bypassLane,
          emphasis: selectedId
            ? selection.edges.has(index)
              ? "related"
              : "dimmed"
            : undefined,
          bypassY:
            bypass === undefined
              ? undefined
              : bypass + (bypassLane ?? 0) * RUNTIME_RAIL_GAP,
        },
      },
    ]
  })
  return (
    <div
      ref={container}
      className="runtime-flow w-full min-w-0"
      data-layout={layout.mode}
      style={{
        height: Math.max(
          layout.height,
          ...edges.map((edge) => (edge.data?.bypassY ?? 0) + 20)
        ),
      }}
    >
      <svg width="0" height="0" aria-hidden="true" className="absolute">
        <defs>
          {[false, true].map((related) => (
            <marker
              key={String(related)}
              id={related ? `${arrowId}-related` : arrowId}
              markerUnits="userSpaceOnUse"
              markerWidth="5"
              markerHeight="5"
              viewBox="0 0 5 5"
              refX="5"
              refY="2.5"
              orient="auto"
            >
              <path
                d="M0 0 L5 2.5 L0 5Z"
                fill={related ? "var(--foreground)" : "var(--muted-foreground)"}
              />
            </marker>
          ))}
        </defs>
      </svg>
      {bounds.width > 0 && (
        <ReactFlow
          nodes={nodes}
          edges={edges}
          nodeTypes={nodeTypes}
          edgeTypes={edgeTypes}
          ariaLabelConfig={ariaLabelConfig}
          onNodeClick={(event, node) => {
            if (
              !(event.target as HTMLElement).closest("a,button,[role=button]")
            )
              onSelect(node.id)
          }}
          nodesDraggable={false}
          nodesConnectable={false}
          nodesFocusable={false}
          edgesFocusable={false}
          elementsSelectable={false}
          panOnDrag={false}
          zoomOnScroll={false}
          zoomOnPinch={false}
          zoomOnDoubleClick={false}
          preventScrolling={false}
          proOptions={{ hideAttribution: true }}
          minZoom={1}
          maxZoom={1}
        />
      )}
    </div>
  )
}
