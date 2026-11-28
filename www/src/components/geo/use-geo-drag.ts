import { useLayoutEffect, useRef } from "react"
import { useStoreApi, type OnNodeDrag } from "@xyflow/react"
import {
  forceCollide,
  forceSimulation,
  forceX,
  forceY,
  type Simulation,
  type SimulationNodeDatum,
} from "d3-force"
import type { GeoLayout, GeoPoint } from "@/lib/geo/geo-layout"
import type { GeoFlowEdge } from "./geo-edge"
import type { GeoFlowNode } from "./geo-node"

type Particle = SimulationNodeDatum & GeoPoint & {
  id: string
  home: GeoPoint
}

export function useGeoDrag(layout: GeoLayout, interactive: boolean) {
  const store = useStoreApi<GeoFlowNode, GeoFlowEdge>()
  const simulation = useRef<Simulation<Particle, undefined> | null>(null)
  const dragged = useRef<Particle | null>(null)

  function stop() {
    simulation.current?.stop()
    simulation.current = null
    dragged.current = null
  }

  useLayoutEffect(() => stop, [layout, interactive])

  function resetPositions() {
    stop()
    const { nodes, setNodes } = store.getState()
    setNodes(nodes.map((node) => ({
      ...node,
      position: layout.positions.get(node.id) ?? node.position,
    })))
  }

  const onNodeDragStart: OnNodeDrag<GeoFlowNode> = (_, node) => {
    stop()
    const particles = store.getState().nodes.map(({ id, position }): Particle => ({
      id,
      ...position,
      home: layout.anchors.get(id) ?? layout.positions.get(id) ?? position,
    }))
    const particle = particles.find(({ id }) => id === node.id)
    if (!particle) return
    dragged.current = particle
    particle.fx = node.position.x
    particle.fy = node.position.y

    const collide = forceCollide<Particle>(13).strength(0.85).iterations(2)
    const next = forceSimulation(particles)
      .alpha(0.25)
      .alphaTarget(0)
      .alphaMin(0.05)
      .alphaDecay(0.025)
      .force("x", forceX<Particle>((particle) => particle.home.x).strength(0.18))
      .force("y", forceY<Particle>((particle) => particle.home.y).strength(0.18))
    collide.initialize?.(
      particles.filter(({ id }) => layout.anchors.has(id)),
      next.randomSource()
    )
    next.force("collide", (alpha) => collide(alpha))
    const byId = new Map(particles.map((particle) => [particle.id, particle]))
    next.on("tick", () => {
      const { nodes, setNodes } = store.getState()
      setNodes(nodes.map((node) => {
        const particle = byId.get(node.id)
        if (!particle || node.dragging) return node
        const { x, y } = particle
        if (x === node.position.x && y === node.position.y) return node
        return { ...node, position: { x, y } }
      }))
    }).on("end", () => {
      if (!dragged.current) stop()
    })
    simulation.current = next
  }

  const onNodeDrag: OnNodeDrag<GeoFlowNode> = (_, node) => {
    const particle = dragged.current
    if (particle?.id !== node.id) return
    particle.x = particle.fx = node.position.x
    particle.y = particle.fy = node.position.y
    simulation.current?.alpha(0.3).restart()
  }

  const onNodeDragStop: OnNodeDrag<GeoFlowNode> = (_, node) => {
    const particle = dragged.current
    if (particle?.id !== node.id) return
    particle.x = node.position.x
    particle.y = node.position.y
    particle.fx = null
    particle.fy = null
    dragged.current = null
    simulation.current?.alpha(0.5).restart()
  }

  return {
    resetPositions,
    onNodeDragStart: interactive ? onNodeDragStart : undefined,
    onNodeDrag: interactive ? onNodeDrag : undefined,
    onNodeDragStop: interactive ? onNodeDragStop : undefined,
  }
}
