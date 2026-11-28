import {
  useCallback,
  useEffect,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
} from "react"
import { applyNodeChanges, type NodeChange } from "@xyflow/react"
import {
  createGroupSimulation,
  topologyGroups,
  type GroupNode,
} from "@/lib/wireguard-topology-layout"
import type { GraphEdge, GraphNode } from "./member-node"

export function useTopologyNodes(seeds: GraphNode[], layoutKey: string) {
  const [layout, setLayout] = useState({ key: layoutKey, nodes: seeds })
  const nodes = useMemo(() => {
    const previous = new Map(
      (layout.key === layoutKey ? layout.nodes : []).map((node) => [
        node.id,
        node,
      ])
    )
    return seeds.map((seed) => {
      const saved = previous.get(seed.id)
      if (!saved) return seed
      if (saved.data === seed.data && saved.style === seed.style) return saved
      const data =
        Object.keys(saved.data).length === Object.keys(seed.data).length &&
        Object.entries(seed.data).every(
          ([key, value]) => saved.data[key as keyof typeof seed.data] === value
        )
          ? saved.data
          : seed.data
      return {
        ...saved,
        ...seed,
        data,
        position: saved.position,
        measured: saved.measured,
      }
    })
  }, [layout, layoutKey, seeds])
  const latest = useRef(nodes)
  useLayoutEffect(() => {
    latest.current = nodes
  }, [nodes])
  const getNodes = useCallback(() => latest.current, [])
  const onNodesChange = useCallback(
    (changes: NodeChange<GraphNode>[]) => {
      const graph = latest.current
      const byId = new Map(graph.map((node) => [node.id, node]))
      const grouped = changes.map((change) => {
        if (change.type !== "position" || !change.position) return change
        const child = byId.get(change.id)
        const parent = child?.parentId ? byId.get(child.parentId) : undefined
        if (!child || !parent) return change
        return {
          ...change,
          id: parent.id,
          position: {
            x: parent.position.x + change.position.x - child.position.x,
            y: parent.position.y + change.position.y - child.position.y,
          },
        }
      })
      // 保留 React Flow 实测尺寸，拖动更新位置时不能重置连接点。
      const updated = applyNodeChanges(grouped, graph)
      latest.current = updated
      setLayout({ key: layoutKey, nodes: updated })
    },
    [layoutKey]
  )
  return { nodes, getNodes, onNodesChange }
}

export function useForceDrag(
  layoutKey: string,
  getNodes: () => GraphNode[],
  edges: GraphEdge[],
  onNodesChange: (changes: NodeChange<GraphNode>[]) => void
) {
  const latestEdges = useRef(edges)
  useLayoutEffect(() => {
    latestEdges.current = edges
  }, [edges])

  type SimulationEntry = {
    simulation: ReturnType<typeof createGroupSimulation>
    nodes: Map<string, GroupNode>
  }
  const simulationsRef = useRef<{
    entries: SimulationEntry[]
    byNodeId: Map<string, SimulationEntry>
  }>({ entries: [], byNodeId: new Map() })
  const draggingId = useRef<string | null>(null)
  const activeEntry = useRef<SimulationEntry | null>(null)

  // 仅在布局结构（layoutKey）变化后重建各连通组的物理模拟，不随选中、轮询或拖动位置重建。
  useEffect(() => {
    const graphNodes = getNodes()
    const rootNodes = graphNodes.filter((node) => !node.parentId)
    const byId = new Map(rootNodes.map((node) => [node.id, node]))
    const roots = new Map(
      graphNodes.map((node) => [node.id, node.parentId ?? node.id])
    )
    const linkMap = new Map<string, { source: string; target: string }>()
    for (const edge of latestEdges.current) {
      const source = roots.get(edge.source)
      const target = roots.get(edge.target)
      if (source && target && source !== target)
        linkMap.set(
          source < target ? `${source}<->${target}` : `${target}<->${source}`,
          { source, target }
        )
    }
    const links = [...linkMap.values()]
    const groups = topologyGroups(
      rootNodes.map((node) => node.id),
      links
    )
    const byNodeId = new Map<string, SimulationEntry>()
    for (const groupIds of groups) {
      if (groupIds.length < 2) continue
      const groupSet = new Set(groupIds)
      const boxes = groupIds.map((id) => {
        const node = byId.get(id)!
        const width = node.width ?? 260
        const height = node.height ?? 38
        return {
          id,
          width,
          height,
          x: node.position.x + width / 2,
          y: node.position.y + height / 2,
        }
      })
      const center = {
        x: boxes.reduce((sum, box) => sum + box.x, 0) / boxes.length,
        y: boxes.reduce((sum, box) => sum + box.y, 0) / boxes.length,
      }
      const groupLinks = links.filter(
        (link) => groupSet.has(link.source) && groupSet.has(link.target)
      )
      // 松手后比默认稍快收敛，避免节点长时间微幅晃动。
      const simulation = createGroupSimulation(boxes, groupLinks, center)
        .alphaDecay(0.04)
        .alphaMin(0.005)
      const nodeMap = new Map(simulation.nodes().map((node) => [node.id, node]))
      const entry: SimulationEntry = { simulation, nodes: nodeMap }
      for (const id of groupIds) byNodeId.set(id, entry)
    }
    const entries = [...new Set(byNodeId.values())]
    simulationsRef.current = { entries, byNodeId }

    for (const entry of entries) {
      entry.simulation.on("tick", () => {
        onNodesChange(
          entry.simulation
            .nodes()
            .filter((node) => node.id !== draggingId.current)
            .map((node) => ({
              id: node.id,
              type: "position",
              position: {
                x: node.x! - node.width / 2,
                y: node.y! - node.height / 2,
              },
            }))
        )
      })
    }
    return () => {
      for (const entry of entries) {
        entry.simulation.stop()
        entry.simulation.on("tick", null)
      }
      draggingId.current = null
      activeEntry.current = null
    }
  }, [layoutKey, getNodes, onNodesChange])

  const pin = useCallback(
    (node: GraphNode) => {
      const id = node.parentId ?? node.id
      const entry = simulationsRef.current.byNodeId.get(id)
      const pinned = entry?.nodes.get(id)
      if (!entry || !pinned) return
      const current = getNodes()
      for (const graphNode of current) {
        if (graphNode.parentId) continue
        const simNode = entry.nodes.get(graphNode.id)
        if (!simNode) continue
        simNode.width = graphNode.width ?? simNode.width
        simNode.height = graphNode.height ?? simNode.height
      }
      const root = node.parentId
        ? current.find((candidate) => candidate.id === id)
        : node
      if (!root) return
      const width = root.width ?? pinned.width
      const height = root.height ?? pinned.height
      pinned.fx = root.position.x + width / 2
      pinned.fy = root.position.y + height / 2
    },
    [getNodes]
  )

  const start = useCallback(
    (_event: unknown, node: GraphNode) => {
      const id = node.parentId ?? node.id
      const entry = simulationsRef.current.byNodeId.get(id)
      if (!entry) return
      draggingId.current = id
      activeEntry.current = entry
      pin(node)
      entry.simulation.alpha(0.3).alphaTarget(0.3).restart()
    },
    [pin]
  )

  const drag = useCallback(
    (_event: unknown, node: GraphNode) => {
      pin(node)
    },
    [pin]
  )

  const stop = useCallback(() => {
    const entry = activeEntry.current
    if (entry) {
      for (const node of entry.simulation.nodes()) {
        node.fx = null
        node.fy = null
      }
      entry.simulation.alphaTarget(0)
    }
    draggingId.current = null
    activeEntry.current = null
  }, [])

  return { start, drag, stop }
}
