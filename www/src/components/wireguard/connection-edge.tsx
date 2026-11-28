import {
  BaseEdge,
  getStraightPath,
  useInternalNode,
  type EdgeProps,
} from "@xyflow/react"
import { connectionLatencyTone } from "@/lib/wireguard-connections"
import type { GraphEdge } from "./member-node"
export function ConnectionEdge(props: EdgeProps<GraphEdge>) {
  const source = useInternalNode(props.source),
    target = useInternalNode(props.target)
  if (!source || !target) return null
  const box = (node: typeof source) => ({
    ...node.internals.positionAbsolute,
    width: node.measured.width ?? node.width ?? 244,
    height: node.measured.height ?? node.height ?? 64,
  })
  const a = box(source),
    b = box(target),
    dx = b.x + b.width / 2 - a.x - a.width / 2,
    dy = b.y + b.height / 2 - a.y - a.height / 2
  const intersection = (rect: typeof a, x: number, y: number) => {
    const factor =
      1 /
      Math.max(
        Math.abs(x) / (rect.width / 2),
        Math.abs(y) / (rect.height / 2),
        1e-6
      )
    return {
      x: rect.x + rect.width / 2 + x * factor,
      y: rect.y + rect.height / 2 + y * factor,
    }
  }
  const start = intersection(a, dx, dy),
    end = intersection(b, -dx, -dy)
  const [path] = getStraightPath({
    sourceX: start.x,
    sourceY: start.y,
    targetX: end.x,
    targetY: end.y,
  })
  const latencies =
    props.data?.pair.directions.flatMap((direction) =>
      direction.observed ? [direction.observed.latencyMs] : []
    ) ?? []
  const latency = latencies.length ? Math.max(...latencies) : undefined
  return (
    <BaseEdge
      id={props.id}
      path={path}
      interactionWidth={20}
      style={{
        stroke: `var(--${connectionLatencyTone(latency)})`,
        strokeWidth: props.data?.path
          ? 3
          : props.data?.selected
            ? 3
            : props.data?.pair.used
              ? 2
              : 1.5,
        strokeDasharray: props.data?.pair.used ? undefined : "5 4",
        opacity: props.data?.dimmed ? 0.3 : 1,
        vectorEffect: "non-scaling-stroke",
        filter: props.data?.selected
          ? "drop-shadow(0 0 2px var(--ring))"
          : undefined,
      }}
    />
  )
}
