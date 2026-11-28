import {
  forceLink,
  forceManyBody,
  forceSimulation,
  forceX,
  forceY,
  type SimulationLinkDatum,
  type SimulationNodeDatum,
} from "d3-force"

export type TopologyBox = { id: string; width: number; height: number }
export type TopologyPositionedBox = TopologyBox & { x?: number; y?: number }
export type TopologyLink = { source: string; target: string }
export const topologyGroupGap = 24
// 容器宽高比的变化不超过这个比例时，沿用当前布局所用的宽高比。
const topologyAspectTolerance = 0.15

type Point = { x: number; y: number }
export type GroupNode = SimulationNodeDatum & TopologyBox
type GroupLayout = {
  width: number
  height: number
  positions: Record<string, Point>
}

// 按连线求连通的组；组内按 ids 的顺序，组之间按各组第一个 id 在 ids 里的顺序。
export function topologyGroups(
  ids: readonly string[],
  links: readonly TopologyLink[]
): string[][] {
  const parent = new Map(ids.map((id) => [id, id]))
  const root = (id: string) => {
    while (parent.get(id) !== id) id = parent.get(id)!
    return id
  }
  for (const { source, target } of links)
    if (parent.has(source) && parent.has(target))
      parent.set(root(target), root(source))
  const groups = new Map<string, string[]>()
  for (const id of ids) {
    const group = groups.get(root(id))
    if (group) group.push(id)
    else groups.set(root(id), [id])
  }
  return [...groups.values()]
}

// 组内框与框之间至少留的间隙。
const boxGap = 24

// 按框的实际矩形避让：两个框（加上间隙）重叠时，沿重叠更浅的方向各推开一半；返回这一遍是否推过。
// 节点框是扁的（260×38），按外接圆避让会在上下留出大片空白，节点多时整张图缩得看不清。
function separateBoxes(nodes: GroupNode[]) {
  let moved = false
  for (const [index, a] of nodes.entries())
    for (const b of nodes.slice(index + 1)) {
      const dx = b.x! - a.x!
      const dy = b.y! - a.y!
      const overlapX = (a.width + b.width) / 2 + boxGap - Math.abs(dx)
      const overlapY = (a.height + b.height) / 2 + boxGap - Math.abs(dy)
      if (overlapX <= 0 || overlapY <= 0) continue
      moved = true
      // 被鼠标钉住的框保持在指针位置，由未固定的一方让开全部重叠量。
      const aFixed = a.fx != null || a.fy != null
      const bFixed = b.fx != null || b.fy != null
      if (aFixed && bFixed) continue
      const aShare = aFixed ? 0 : bFixed ? 1 : 0.5
      const bShare = 1 - aShare
      if (overlapX < overlapY) {
        const push = (dx < 0 ? -1 : 1) * overlapX
        a.x! -= push * aShare
        b.x! += push * bShare
      } else {
        const push = (dy < 0 ? -1 : 1) * overlapY
        a.y! -= push * aShare
        b.y! += push * bShare
      }
    }
  return moved
}

// 创建已停止的组内力导向模拟，供初始布局和拖动时实时联动共用。
export function createGroupSimulation(
  boxes: readonly TopologyPositionedBox[],
  links: readonly TopologyLink[],
  center: Point = { x: 0, y: 0 }
) {
  const nodes: GroupNode[] = boxes.map((box) => ({ ...box }))
  // d3-force 3 的 jiggle 用固定种子的随机源，同样的输入得到同样的布局。
  return (
    forceSimulation(nodes)
      .force("charge", forceManyBody().strength(-450))
      // 围绕组中心排布；纵向略紧以贴合宽容器，同时留出足够纵深避免节点扎堆压线。
      .force("x", forceX(center.x).strength(0.02))
      .force("y", forceY(center.y).strength(0.06))
      .force("collide", () => separateBoxes(nodes))
      .force(
        "link",
        forceLink<GroupNode, SimulationLinkDatum<GroupNode>>(
          links.map((link) => ({ ...link }))
        )
          .id((node) => node.id)
          .distance(
            (link) =>
              ((link.source as GroupNode).width +
                (link.target as GroupNode).width) /
                2 +
              48
          )
          .strength(0.2)
      )
      .stop()
  )
}

// 组内力导向，返回外框从 (0, 0) 开始的位置。
function layoutGroup(
  boxes: readonly TopologyBox[],
  links: readonly TopologyLink[]
): GroupLayout {
  if (boxes.length === 1) {
    const [{ id, width, height }] = boxes
    return { width, height, positions: { [id]: { x: 0, y: 0 } } }
  }
  const simulation = createGroupSimulation(boxes, links)
  const nodes = simulation.nodes()
  simulation.tick(360)
  // 模拟结束时框之间可能还有轻微重叠，单独推开到完全分开。
  for (let pass = 0; pass < 100 && separateBoxes(nodes); pass++);
  const left = Math.min(...nodes.map((node) => node.x! - node.width / 2))
  const top = Math.min(...nodes.map((node) => node.y! - node.height / 2))
  return {
    width: Math.max(...nodes.map((node) => node.x! + node.width / 2)) - left,
    height: Math.max(...nodes.map((node) => node.y! + node.height / 2)) - top,
    positions: Object.fromEntries(
      nodes.map((node) => [
        node.id,
        {
          x: node.x! - node.width / 2 - left,
          y: node.y! - node.height / 2 - top,
        },
      ])
    ),
  }
}

// 从左到右排，放不下 rowWidth 就换行；组间、行间都隔 topologyGroupGap。
function packRows(groups: readonly GroupLayout[], rowWidth: number) {
  const origins: Point[] = []
  let x = 0,
    y = 0,
    rowHeight = 0,
    width = 0
  for (const group of groups) {
    if (x > 0 && x + group.width > rowWidth) {
      x = 0
      y += rowHeight + topologyGroupGap
      rowHeight = 0
    }
    origins.push({ x, y })
    const right = x + group.width
    width = Math.max(width, right)
    rowHeight = Math.max(rowHeight, group.height)
    x = right + topologyGroupGap
  }
  return { origins, width, height: y + rowHeight }
}

// 返回每个框左上角的坐标。aspect 是容器的宽 ÷ 高。
export function forceLayout(
  boxes: readonly TopologyBox[],
  links: readonly TopologyLink[],
  aspect: number
): Record<string, Point> {
  const byId = new Map(boxes.map((box) => [box.id, box]))
  const groups = topologyGroups([...byId.keys()], links)
  if (!groups.length) return {}
  const groupOf = new Map(
    groups.flatMap((ids, index) => ids.map((id) => [id, index] as const))
  )
  const layouts = groups
    .map((ids, index) =>
      layoutGroup(
        ids.map((id) => byId.get(id)!),
        links.filter(
          (link) =>
            link.source !== link.target &&
            groupOf.get(link.source) === index &&
            groupOf.get(link.target) === index
        )
      )
    )
    // 外框面积从大到小；sort 稳定，同面积保持组的第一个 id 在 boxes 里的顺序。
    .sort((a, b) => b.width * b.height - a.width * a.height)
  // 行宽候选：前 k 个组排成一行的宽度（与 packRows 同样累加，浮点结果一致）和最宽的组。
  const rowWidths: number[] = []
  let x = 0
  for (const layout of layouts) {
    const right = x + layout.width
    rowWidths.push(right)
    x = right + topologyGroupGap
  }
  rowWidths.push(Math.max(...layouts.map((layout) => layout.width)))
  rowWidths.sort((a, b) => a - b)
  // 外框放进宽高比为 aspect 的容器后所需的宽度最小，即 fitView 后缩放最大；相同时取较窄的。
  let best = packRows(layouts, rowWidths[0])
  for (const rowWidth of rowWidths.slice(1)) {
    const packed = packRows(layouts, rowWidth)
    if (
      Math.max(packed.width, packed.height * aspect) <
      Math.max(best.width, best.height * aspect)
    )
      best = packed
  }
  return Object.fromEntries(
    layouts.flatMap((layout, index) =>
      Object.entries(layout.positions).map(([id, position]) => [
        id,
        {
          x: best.origins[index].x + position.x,
          y: best.origins[index].y + position.y,
        },
      ])
    )
  )
}

export type TopologyContainer = { width: number; height: number }
// container 是量到的容器尺寸，aspect 是当前布局所用的宽高比（宽 ÷ 高）。
export type TopologyView = { container: TopologyContainer; aspect: number }

// 容器尺寸变了，视图要重新适配（fitView）；量到的宽高比与布局所用的相差超过
// topologyAspectTolerance，才改用量到的宽高比（重新布局，拖动过的位置重置），之后再与它比较。
// 小的尺寸变化（页面滚动条出现、窗口微调）只重新适配，不丢拖动过的位置。
export function nextTopologyView(
  current: TopologyView | undefined,
  container: TopologyContainer
): TopologyView {
  if (
    current &&
    current.container.width === container.width &&
    current.container.height === container.height
  )
    return current
  const measured = container.width / container.height
  const relayout =
    !current ||
    Math.abs(measured / current.aspect - 1) > topologyAspectTolerance
  return { container, aspect: relayout ? measured : current.aspect }
}
