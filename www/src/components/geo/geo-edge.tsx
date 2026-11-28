import {
  BaseEdge,
  useInternalNode,
  type Edge,
  type EdgeProps,
} from "@xyflow/react"
import type { GeoMapEdge } from "@/lib/geo/geo-layout"
import { connectionLatencyTone } from "@/lib/wireguard-connections"

export type GeoFlowEdge = Edge<
  {
    edge: GeoMapEdge
    parallelIndex: number
    highlighted: boolean
    related: boolean
    dimmed: boolean
    selectable?: boolean
    selected?: boolean
  },
  "geo"
>

export function GeoEdge({ id, source, target, data }: EdgeProps<GeoFlowEdge>) {
  const sourceNode = useInternalNode(source)
  const targetNode = useInternalNode(target)
  if (!sourceNode || !targetNode || !data) return null

  const sourceBox = sourceNode.internals.positionAbsolute
  const targetBox = targetNode.internals.positionAbsolute
  const x1 = sourceBox.x + (sourceNode.width ?? 0) / 2
  const y1 = sourceBox.y + (sourceNode.height ?? 0) / 2
  const x2 = targetBox.x + (targetNode.width ?? 0) / 2
  const y2 = targetBox.y + (targetNode.height ?? 0) / 2
  const dx = x2 - x1
  const dy = y2 - y1
  const length = Math.hypot(dx, dy)

  const {
    edge,
    parallelIndex,
    highlighted,
    related,
    dimmed,
    selectable,
    selected,
  } = data
  const side = (source < target ? 1 : -1) * (parallelIndex % 2 ? -1 : 1)
  // Fade the extra parallel spacing near coincident endpoints so the normal can turn continuously.
  const bend =
    side *
    (0.18 + Math.min(0.3, (Math.floor(parallelIndex / 2) * 12) / (length || 1)))
  const controlX = (x1 + x2) / 2 - dy * bend
  const controlY = (y1 + y2) / 2 + dx * bend
  const latency =
    edge.latencyMs && edge.latencyMs > 0 ? edge.latencyMs : undefined

  return (
    <BaseEdge
      id={id}
      path={`M ${x1} ${y1} Q ${controlX} ${controlY} ${x2} ${y2}`}
      interactionWidth={selectable ? 14 : 0}
      style={{
        stroke: `var(--${edge.color ?? connectionLatencyTone(latency, edge.unreachable)})`,
        strokeWidth: selected || highlighted ? 2.6 : related ? 1.8 : 1.2,
        strokeDasharray: edge.candidate
          ? "2 4"
          : (edge.dashed ?? edge.direct === false)
            ? "5 4"
            : undefined,
        opacity:
          selected || highlighted || related
            ? 1
            : dimmed
              ? 0.18
              : edge.candidate
                ? 0.5
                : (edge.opacity ?? 0.75),
        pointerEvents: selectable ? undefined : "none",
        vectorEffect: "non-scaling-stroke",
      }}
    />
  )
}
