export const RUNTIME_ENTITY_WIDTH = 240
export const RUNTIME_ENTITY_HEIGHT = 36
export const RUNTIME_ENDPOINT_HEIGHT = 64
export const RUNTIME_RAIL_GAP = 12
const RUNTIME_HOST_INSET = 12
const RUNTIME_CONNECTOR_INSET = 8

export type RuntimeGraphView = "relations" | "flow"
export type RuntimeLayoutNode = {
  id: string
  kind: "host" | "connector" | "entity" | "endpoint"
  column: number
  parentId?: string
  current?: boolean
  external?: boolean
  contentHeight?: number
}
export type RuntimeLayoutPositionedNode = RuntimeLayoutNode & {
  position: { x: number; y: number }
  absolute: { x: number; y: number }
  width: number
  height: number
  headerHeight: number
}

export function runtimeGraphHostId(
  agentId: string | undefined,
  instanceId: string
) {
  // 未登记节点的实例只有自己的运行位置，不能推断两个外部进程共用主机。
  return agentId ? `agent:${agentId}` : `external:${instanceId}`
}

export function layoutRuntimeGraph(
  resources: RuntimeLayoutNode[],
  width: number,
  view: RuntimeGraphView,
  compact: boolean,
  railCount = 1,
  arrangement: "linear" | "deployment" = "linear"
) {
  const unique = new Map<string, RuntimeLayoutNode>()
  for (const resource of resources) {
    const previous = unique.get(resource.id)
    if (!previous || resource.current || !previous.current)
      unique.set(resource.id, {
        ...resource,
        column: Math.min(resource.column, previous?.column ?? resource.column),
      })
  }
  const children = new Map<string, RuntimeLayoutNode[]>()
  const roots: RuntimeLayoutNode[] = []
  for (const resource of unique.values()) {
    if (!resource.parentId) roots.push(resource)
    else {
      const siblings = children.get(resource.parentId) ?? []
      siblings.push(resource)
      children.set(resource.parentId, siblings)
    }
  }
  roots.sort((a, b) => a.column - b.column)
  for (const siblings of children.values())
    siblings.sort((a, b) => a.column - b.column)
  const railGap = Math.min(
    RUNTIME_RAIL_GAP,
    Math.max(0, width - 92 - 80) / Math.max(1, railCount - 1)
  )
  const railSpace = Math.max(0, railCount - 1) * railGap
  const leafWidth = Math.min(
    RUNTIME_ENTITY_WIDTH,
    Math.max(80, width - 92 - railSpace)
  )
  const hostWidth =
    leafWidth + 2 * (RUNTIME_CONNECTOR_INSET + RUNTIME_HOST_INSET)
  const sizes = new Map<
    string,
    {
      width: number
      height: number
      headerHeight: number
      columns: RuntimeLayoutNode[][]
      gap: number
    }
  >()

  function measure(
    resource: RuntimeLayoutNode,
    stacked: boolean,
    hostGap: number
  ) {
    const descendants = children.get(resource.id) ?? []
    const headerHeight = Math.max(
      resource.kind === "host"
        ? 34
        : resource.kind === "endpoint"
          ? RUNTIME_ENDPOINT_HEIGHT
          : RUNTIME_ENTITY_HEIGHT,
      resource.contentHeight ?? 0
    )
    const columns: RuntimeLayoutNode[][] = []
    for (const child of descendants) {
      const column =
        stacked || resource.kind === "connector"
          ? 0
          : child.column - (descendants[0]?.column ?? 0)
      ;(columns[column] ??= []).push(child)
      measure(child, stacked, hostGap)
    }
    const occupiedColumns = columns.filter(Boolean)
    const columnWidth =
      resource.kind === "host"
        ? leafWidth + 2 * RUNTIME_CONNECTOR_INSET
        : leafWidth
    const rowGap = resource.kind === "host" ? 16 : 4
    const gap = resource.kind === "host" ? hostGap : 0
    const columnHeight = Math.max(
      0,
      ...occupiedColumns.map((column) =>
        column.reduce(
          (height, child, index) =>
            height + sizes.get(child.id)!.height + (index ? rowGap : 0),
          0
        )
      )
    )
    const nodeWidth =
      resource.kind === "host"
        ? occupiedColumns.length > 1
          ? occupiedColumns.length * columnWidth +
            (occupiedColumns.length - 1) * gap +
            2 * RUNTIME_HOST_INSET
          : hostWidth
        : resource.kind === "connector" ||
            (resource.kind === "entity" &&
              unique.get(resource.parentId ?? "")?.kind === "host")
          ? leafWidth + 2 * RUNTIME_CONNECTOR_INSET
          : resource.kind === "endpoint" && stacked
            ? hostWidth
            : leafWidth
    const nodeHeight =
      resource.kind === "host"
        ? headerHeight + columnHeight + 2 * RUNTIME_HOST_INSET
        : resource.kind === "connector"
          ? headerHeight +
            columnHeight +
            (descendants.length ? RUNTIME_CONNECTOR_INSET + 1 : 2)
          : headerHeight + 2
    const size = {
      width: nodeWidth,
      height: nodeHeight,
      headerHeight,
      columns: occupiedColumns,
      gap,
    }
    sizes.set(resource.id, size)
    return size
  }

  let mode: "horizontal" | "staged" | "vertical" | "grid" = compact
    ? "vertical"
    : "horizontal"
  const lastColumn = Math.max(0, ...roots.map((root) => root.column))
  let hostGap = view === "flow" ? 96 : Math.max(60, Math.min(180, width - 574))
  const measureRoots = (stacked: boolean) =>
    roots.forEach((root) => measure(root, stacked, hostGap))
  measureRoots(compact)
  const rootWidthTotal = () =>
    roots.reduce((total, root) => total + sizes.get(root.id)!.width, 0)
  const minGap = view === "flow" ? 24 : 72
  if (!compact && rootWidthTotal() + (roots.length - 1) * minGap + 32 > width) {
    if (view === "flow") {
      hostGap = 72
      measureRoots(false)
      if (rootWidthTotal() + (roots.length - 1) * minGap + 32 > width) {
        const hosts = roots.filter(
          (root) =>
            root.column > 0 &&
            !(root.column === lastColumn && root.kind === "endpoint")
        )
        const stageWidth =
          hosts.reduce((total, root) => total + sizes.get(root.id)!.width, 0) +
          Math.max(0, hosts.length - 1) * 72 +
          32
        mode =
          roots.some((root) => root.kind === "endpoint" && root.column === 0) &&
          stageWidth <= width
            ? "staged"
            : "vertical"
      }
    } else mode = "vertical"
  }
  if (
    arrangement === "deployment" &&
    view === "relations" &&
    !compact &&
    width >= 640
  )
    mode = "grid"
  if (mode === "vertical" || mode === "grid") measureRoots(true)
  const positions = new Map<string, { x: number; y: number }>()
  if (mode === "grid") {
    const definition = roots.find((root) => root.kind !== "host")
    const hosts = roots.filter((root) => root !== definition)
    const definitionWidth = definition ? sizes.get(definition.id)!.width : 0
    const startX = 16 + definitionWidth + (definition ? 64 : 0)
    const gridGap = Math.max(64, 40 + railSpace)
    const available = width - startX - 40 - railSpace
    const columns = Math.max(
      1,
      Math.min(2, Math.floor((available + gridGap) / (hostWidth + gridGap)))
    )
    if (definition) positions.set(definition.id, { x: 16, y: 20 })
    let y = 20
    for (let row = 0; row < hosts.length; row += columns) {
      const members = hosts.slice(row, row + columns)
      members.forEach((host, index) =>
        positions.set(host.id, { x: startX + index * (hostWidth + gridGap), y })
      )
      y += Math.max(...members.map((host) => sizes.get(host.id)!.height)) + 40
    }
  } else if (mode === "horizontal") {
    const gap = Math.min(
      view === "flow" ? 48 : 128,
      roots.length > 1
        ? (width - 32 - rootWidthTotal()) / (roots.length - 1)
        : 0
    )
    let x = Math.max(
      16,
      (width - rootWidthTotal() - Math.max(0, roots.length - 1) * gap) / 2
    )
    for (const root of roots) {
      positions.set(root.id, { x, y: 20 })
      x += sizes.get(root.id)!.width + gap
    }
  } else if (mode === "staged") {
    const access = roots.find(
      (root) => root.column === 0 && root.kind === "endpoint"
    )!
    const target = roots.find(
      (root) => root.column === lastColumn && root.kind === "endpoint"
    )!
    const hosts = roots.filter(
      (root) =>
        root.column > 0 &&
        !(root.column === lastColumn && root.kind === "endpoint")
    )
    const hostTotal = hosts.reduce(
      (total, root) => total + sizes.get(root.id)!.width,
      0
    )
    const gap =
      hosts.length > 1
        ? Math.min(128, (width - 32 - hostTotal) / (hosts.length - 1))
        : 0
    const startX = (width - hostTotal - gap * Math.max(0, hosts.length - 1)) / 2
    const hostY = 20 + sizes.get(access.id)!.height + 32
    let x = startX
    for (const host of hosts) {
      positions.set(host.id, { x, y: hostY })
      x += sizes.get(host.id)!.width + gap
    }
    positions.set(access.id, {
      x: startX + RUNTIME_HOST_INSET + RUNTIME_CONNECTOR_INSET,
      y: 20,
    })
    if (target)
      positions.set(target.id, {
        x:
          x -
          gap -
          sizes.get(target.id)!.width -
          RUNTIME_HOST_INSET -
          RUNTIME_CONNECTOR_INSET,
        y:
          hostY +
          Math.max(...hosts.map((host) => sizes.get(host.id)!.height)) +
          32,
      })
  } else {
    let y = 20
    for (const root of roots) {
      const size = sizes.get(root.id)!
      positions.set(root.id, { x: (width - railSpace - size.width) / 2, y })
      y += size.height + 16
    }
  }

  const nodes: RuntimeLayoutPositionedNode[] = []
  function place(
    resource: RuntimeLayoutNode,
    position: { x: number; y: number },
    parent?: RuntimeLayoutPositionedNode
  ) {
    const size = sizes.get(resource.id)!
    const absolute = {
      x: position.x + (parent?.absolute.x ?? 0),
      y: position.y + (parent?.absolute.y ?? 0),
    }
    const node = { ...resource, ...size, position, absolute }
    nodes.push(node)
    const columnWidth =
      resource.kind === "host"
        ? leafWidth + 2 * RUNTIME_CONNECTOR_INSET
        : leafWidth
    for (const [columnIndex, column] of size.columns.entries()) {
      let y =
        size.headerHeight + (resource.kind === "host" ? RUNTIME_HOST_INSET : 1)
      for (const child of column) {
        const childSize = sizes.get(child.id)!
        const x =
          (resource.kind === "host"
            ? RUNTIME_HOST_INSET
            : RUNTIME_CONNECTOR_INSET) +
          columnIndex * (columnWidth + size.gap) +
          (columnWidth - childSize.width) / 2
        place(child, { x, y }, node)
        y += childSize.height + (resource.kind === "host" ? 16 : 4)
      }
    }
  }
  roots.forEach((root) => place(root, positions.get(root.id)!))
  return {
    nodes,
    mode,
    railGap,
    height: Math.max(
      64,
      ...nodes.map((node) => node.absolute.y + node.height + 20)
    ),
  }
}

type RuntimeRelationship = {
  source: string
  target: string
  kind?: "configured" | "request"
}

function railCenter(node: RuntimeLayoutPositionedNode, axis: "x" | "y") {
  return (
    node.absolute[axis] + (axis === "y" ? node.headerHeight : node.width) / 2
  )
}

// 轨道按「来源 + 方向」分组：目标中心在来源中心之前（axis "y" 为上方，"x" 为左侧）是 before，否则 after。
export function runtimeGraphRailKey(
  edge: { source: string; target: string },
  nodes: ReadonlyMap<string, RuntimeLayoutPositionedNode>,
  axis: "x" | "y" = "y"
) {
  const source = nodes.get(edge.source),
    target = nodes.get(edge.target)
  const before =
    source && target && railCenter(target, axis) < railCenter(source, axis)
  return `${edge.source}:${before ? "before" : "after"}`
}

export function runtimeGraphRailLanes(
  relationships: RuntimeRelationship[],
  nodes: RuntimeLayoutPositionedNode[],
  axis: "x" | "y" = "y"
) {
  const byId = new Map(nodes.map((node) => [node.id, node]))
  const intervals = new Map<string, { start: number; end: number }>()
  const requests = relationships.filter((edge) => edge.kind === "request")
  const requestSources = new Set(requests.map((edge) => edge.source))
  const requestTargets = new Set(requests.map((edge) => edge.target))
  for (const edge of relationships) {
    const source = byId.get(edge.source),
      target = byId.get(edge.target)
    if (!source || !target) continue
    const requestOffset = axis === "y" && edge.kind === "request" ? 6 : 0
    const start =
      railCenter(source, axis) +
      (source.kind !== "endpoint" || requestTargets.has(source.id)
        ? requestOffset
        : 0)
    const end =
      railCenter(target, axis) -
      (target.kind !== "endpoint" || requestSources.has(target.id)
        ? requestOffset
        : 0)
    const rail = runtimeGraphRailKey(edge, byId, axis)
    const previous = intervals.get(rail)
    intervals.set(rail, {
      start: Math.min(start, end, previous?.start ?? Infinity),
      end: Math.max(start, end, previous?.end ?? -Infinity),
    })
  }
  const ends: number[] = []
  const lanes = new Map<string, number>()
  // 同一来源在前、在后（竖轨为上、下，横轨为左、右）各占一条轨道，同方向保留分叉；只有互不重叠的轨道才复用。
  for (const [id, interval] of [...intervals].sort(
    ([idA, a], [idB, b]) => a.start - b.start || idA.localeCompare(idB)
  )) {
    let lane = ends.findIndex((end) => end + 6 < interval.start)
    if (lane < 0) lane = ends.length
    ends[lane] = interval.end
    lanes.set(id, lane)
  }
  return { count: ends.length, lanes }
}

export function runtimeGraphSelection(
  selectedId: string | undefined,
  resources: RuntimeLayoutNode[],
  relationships: RuntimeRelationship[]
) {
  const byId = new Map(resources.map((node) => [node.id, node]))
  const members = new Set<string>()
  const addDescendants = (id: string) => {
    if (members.has(id)) return
    members.add(id)
    for (const node of resources)
      if (node.parentId === id) addDescendants(node.id)
  }
  if (selectedId && byId.has(selectedId)) {
    addDescendants(selectedId)
    let parent = byId.get(selectedId)?.parentId
    // 服务通过所属连接器查找隧道，不把同节点其他实例视为关联。
    while (parent && byId.get(parent)?.kind !== "host") {
      members.add(parent)
      parent = byId.get(parent)?.parentId
    }
  }
  const edges = new Set<number>()
  const neighbors = new Set<string>()
  relationships.forEach((edge, index) => {
    if (!members.has(edge.source) && !members.has(edge.target)) return
    edges.add(index)
    neighbors.add(edge.source)
    neighbors.add(edge.target)
  })
  for (const id of neighbors) addDescendants(id)
  for (const id of [...members]) {
    let parent = byId.get(id)?.parentId
    while (parent) {
      members.add(parent)
      parent = byId.get(parent)?.parentId
    }
  }
  return { nodes: members, edges }
}

export function runtimeGraphHorizontalPorts(
  source: RuntimeLayoutPositionedNode,
  target: RuntimeLayoutPositionedNode
) {
  const forward =
    target.absolute.x + target.width / 2 >= source.absolute.x + source.width / 2
  return {
    sourceSide: forward ? ("right" as const) : ("left" as const),
    targetSide: forward ? ("left" as const) : ("right" as const),
    sourceX: source.absolute.x + (forward ? source.width : 0),
    targetX: target.absolute.x + (forward ? 0 : target.width),
  }
}

export function runtimeGraphHorizontalBypass(
  sourceId: string,
  targetId: string,
  nodes: RuntimeLayoutPositionedNode[]
) {
  const byId = new Map(nodes.map((node) => [node.id, node]))
  const source = byId.get(sourceId)!,
    target = byId.get(targetId)!
  const enclosing = new Set<string>()
  for (const endpoint of [source, target]) {
    let node: RuntimeLayoutPositionedNode | undefined = endpoint
    while (node) {
      enclosing.add(node.id)
      node = node.parentId ? byId.get(node.parentId) : undefined
    }
  }
  const ports = runtimeGraphHorizontalPorts(source, target)
  const startX = Math.min(ports.sourceX, ports.targetX)
  const endX = Math.max(ports.sourceX, ports.targetX)
  const startY = source.absolute.y + source.headerHeight / 2
  const endY = target.absolute.y + target.headerHeight / 2
  // 只有实体挡住连线时才绕行；容器边界本身不代表障碍。
  const obstructed =
    (ports.targetX - ports.sourceX) * (ports.sourceSide === "right" ? 1 : -1) <=
      0 ||
    nodes.some(
      (node) =>
        node.kind !== "host" &&
        !enclosing.has(node.id) &&
        node.absolute.x < endX &&
        node.absolute.x + node.width > startX &&
        node.absolute.y < Math.max(startY, endY) + 3 &&
        node.absolute.y + node.height > Math.min(startY, endY) - 3
    )
  return obstructed
    ? Math.max(...nodes.map((node) => node.absolute.y + node.height)) + 12
    : undefined
}

export function runtimeGraphBypassPath(
  source: { x: number; y: number },
  target: { x: number; y: number },
  bypassY: number,
  lane: number
) {
  const direction = Math.sign(target.x - source.x) || 1
  const offset = 12 + lane * RUNTIME_RAIL_GAP
  const radius = 6
  const sourceRail = source.x + direction * offset
  const targetRail = target.x - direction * offset
  const turn = direction * radius
  return `M${source.x},${source.y} H${sourceRail - turn} Q${sourceRail},${source.y} ${sourceRail},${source.y + radius} V${bypassY - radius} Q${sourceRail},${bypassY} ${sourceRail + turn},${bypassY} H${targetRail - turn} Q${targetRail},${bypassY} ${targetRail},${bypassY - radius} V${target.y + radius} Q${targetRail},${target.y} ${targetRail + turn},${target.y} H${target.x}`
}

export function runtimeGraphRailPath(
  source: { x: number; y: number },
  target: { x: number; y: number },
  rail: number
) {
  const radius = Math.min(6, Math.abs(target.y - source.y) / 2)
  const direction = Math.sign(target.y - source.y)
  const turn = rail - Math.sign(rail - source.x) * radius
  const targetTurn = rail + Math.sign(target.x - rail) * radius
  return `M${source.x},${source.y} H${turn} Q${rail},${source.y} ${rail},${source.y + direction * radius} V${target.y - direction * radius} Q${rail},${target.y} ${targetTurn},${target.y} H${target.x}`
}

export function runtimeGraphDeploymentBranchPath(
  source: { x: number; y: number },
  target: { x: number; y: number },
  trunk: number,
  rail: number,
  branchY: number
) {
  const radius = Math.min(6, Math.abs(branchY - source.y) / 2)
  const direction = Math.sign(branchY - source.y)
  return `M${source.x},${source.y} H${trunk - radius} Q${trunk},${source.y} ${trunk},${source.y + direction * radius} V${branchY - direction * radius} Q${trunk},${branchY} ${trunk + radius},${branchY} H${rail - 6} Q${rail},${branchY} ${rail},${branchY + 6} V${target.y - 6} Q${rail},${target.y} ${rail + 6},${target.y} H${target.x}`
}
