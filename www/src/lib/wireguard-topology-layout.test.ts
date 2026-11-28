import test from "node:test"
import assert from "node:assert/strict"
import {
  forceLayout,
  nextTopologyView,
  topologyGroups,
  type TopologyBox,
  type TopologyLink,
} from "./wireguard-topology-layout"

type Rect = { x: number; y: number; width: number; height: number }
type Layout = Record<string, { x: number; y: number }>

const box = (id: string): TopologyBox => ({ id, width: 260, height: 38 })

function rects(boxes: readonly TopologyBox[], layout: Layout) {
  const rect = (id: string): Rect => {
    const { width, height } = boxes.find((box) => box.id === id)!
    return { ...layout[id], width, height }
  }
  return boxes.map((box) => rect(box.id))
}

// 两个框在 x、y 两个方向的间距都小于 gap。
function overlap(a: Rect, b: Rect, gap: number) {
  const x = Math.max(b.x - (a.x + a.width), a.x - (b.x + b.width))
  const y = Math.max(b.y - (a.y + a.height), a.y - (b.y + b.height))
  return x < gap && y < gap
}

function bounds(all: readonly Rect[]) {
  const left = Math.min(...all.map((rect) => rect.x))
  const top = Math.min(...all.map((rect) => rect.y))
  const right = Math.max(...all.map((rect) => rect.x + rect.width))
  const bottom = Math.max(...all.map((rect) => rect.y + rect.height))
  return { width: right - left, height: bottom - top }
}

// React Flow fitView 的 padding: 0.2：每边留 floor((size - size / 1.2) / 2)。
function fitZoom(width: number, height: number, cw: number, ch: number) {
  const usable = (size: number) =>
    size - 2 * Math.floor((size - size / 1.2) / 2)
  return Math.min(usable(cw) / width, usable(ch) / height)
}

const singles = Array.from({ length: 12 }, (_, index) =>
  box(`s${String(index + 1).padStart(2, "0")}`)
)
const pairs = ["p1a", "p1b", "p2a", "p2b"].map(box)
const packedBoxes = [...singles, ...pairs]
const packedLinks: TopologyLink[] = [
  { source: "p1a", target: "p1b" },
  { source: "p2a", target: "p2b" },
]

const liveBoxes = Array.from({ length: 17 }, (_, index) =>
  box(`agent:n${String(index + 1).padStart(2, "0")}`)
)
const liveLinks: TopologyLink[] = ["agent:n02", "agent:n03", "agent:n04"].map(
  (target) => ({ source: "agent:n01", target })
)

test("disconnected groups never overlap and are packed into rows near the container aspect", () => {
  const groups = topologyGroups(
    packedBoxes.map((box) => box.id),
    packedLinks
  )
  assert.equal(groups.length, 14)
  assert.deepEqual(groups[0], ["s01"])
  assert.deepEqual(groups.slice(-2), [
    ["p1a", "p1b"],
    ["p2a", "p2b"],
  ])
  const groupOf = new Map(
    groups.flatMap((group, index) => group.map((id) => [id, index] as const))
  )

  const layout = forceLayout(packedBoxes, packedLinks, 1.5)
  const all = rects(packedBoxes, layout)
  for (const [index, a] of all.entries())
    for (const [otherIndex, b] of all.entries()) {
      if (otherIndex <= index) continue
      const ids = [packedBoxes[index].id, packedBoxes[otherIndex].id]
      assert.equal(overlap(a, b, 0), false, `${ids} overlap`)
      if (groupOf.get(ids[0]) !== groupOf.get(ids[1]))
        assert.equal(overlap(a, b, 24), false, `${ids} closer than 24px`)
    }
  const { width, height } = bounds(all)
  assert.ok(
    width / height >= 0.75 && width / height <= 3,
    `aspect ${width / height}`
  )

  const ratio = (aspect: number) => {
    const { width, height } = bounds(
      rects(packedBoxes, forceLayout(packedBoxes, packedLinks, aspect))
    )
    return width / height
  }
  assert.ok(ratio(4) > ratio(0.75), `${ratio(4)} <= ${ratio(0.75)}`)

  assert.deepEqual(forceLayout([], [], 1.5), {})
})

test("groups merge through shared ends and ignore links to unknown ids", () => {
  const ids = ["c", "d", "a", "b"]
  const links: TopologyLink[] = [
    { source: "a", target: "b" },
    { source: "c", target: "b" },
    { source: "d", target: "missing" },
  ]
  assert.deepEqual(topologyGroups(ids, links), [["c", "a", "b"], ["d"]])
  assert.deepEqual(Object.keys(forceLayout(ids.map(box), links, 1.5)).sort(), [
    "a",
    "b",
    "c",
    "d",
  ])
})

test("a network shaped like the live data opens at a readable zoom", () => {
  const { width, height } = bounds(
    rects(liveBoxes, forceLayout(liveBoxes, liveLinks, 820 / 540))
  )
  const zoom = fitZoom(width, height, 820, 540)
  // 节点名是 text-ui（12px），实际字号要 ≥ 8px。
  assert.ok(12 * zoom >= 8, `zoom ${zoom} for ${width}×${height}`)
})

test("a densely connected network opens at a readable zoom without overlapping boxes", () => {
  // 14 个节点连成环，再加 8 条跨接线（多跳组网）。
  const meshBoxes = Array.from({ length: 14 }, (_, index) =>
    box(`agent:m${String(index + 1).padStart(2, "0")}`)
  )
  const id = (n: number) => meshBoxes[n - 1].id
  const meshLinks: TopologyLink[] = [
    ...meshBoxes.map((_, index) => ({
      source: id(index + 1),
      target: id(((index + 1) % 14) + 1),
    })),
    ...[
      [1, 5],
      [2, 8],
      [3, 11],
      [4, 13],
      [6, 10],
      [7, 14],
      [9, 12],
      [1, 8],
    ].map(([a, b]) => ({ source: id(a), target: id(b) })),
  ]
  const all = rects(meshBoxes, forceLayout(meshBoxes, meshLinks, 820 / 540))
  for (const [index, a] of all.entries())
    for (const b of all.slice(index + 1))
      assert.equal(overlap(a, b, 0), false, `${JSON.stringify([a, b])}`)
  const { width, height } = bounds(all)
  const zoom = fitZoom(width, height, 820, 540)
  assert.ok(12 * zoom >= 8, `zoom ${zoom} for ${width}×${height}`)
})

test("the same input always produces the same layout", () => {
  assert.deepEqual(
    forceLayout(liveBoxes, liveLinks, 820 / 540),
    forceLayout(liveBoxes, liveLinks, 820 / 540)
  )
})

test("a container size change refits the view, and only a shape change of more than 15% lays out again", () => {
  const first = nextTopologyView(undefined, { width: 820, height: 540 })
  // 第一次量到就采用。
  assert.equal(first.aspect, 820 / 540)
  // 尺寸没变：同一个视图，不触发任何事。
  assert.equal(nextTopologyView(first, { width: 820, height: 540 }), first)

  // 页面滚动条出现（宽度少 15px）和窗口 1440×900 → 1024×768（容器 820×540 → 721×461，宽高比 1.52 → 1.56）：
  // 容器变了，要重新适配；宽高比相差不到 15%，沿用布局的，不重新布局。
  for (const container of [
    { width: 805, height: 540 },
    { width: 721, height: 461 },
  ]) {
    const next = nextTopologyView(first, container)
    assert.deepEqual(next.container, container)
    assert.equal(next.aspect, first.aspect)
  }

  // 手机地址栏收放：画布高度 450 ↔ 506，宽高比 0.68 ↔ 0.61，容器变了但沿用布局的宽高比。
  const phone = nextTopologyView(undefined, { width: 308, height: 450 })
  const toolbar = nextTopologyView(phone, { width: 308, height: 506 })
  assert.notDeepEqual(toolbar.container, phone.container)
  assert.equal(toolbar.aspect, phone.aspect)

  // 与布局所用的比，而不是与上一次量到的比：小步累积超过 15% 后换成最新量到的。
  let view = nextTopologyView(undefined, { width: 150, height: 100 })
  view = nextTopologyView(view, { width: 140, height: 100 })
  view = nextTopologyView(view, { width: 130, height: 100 })
  assert.equal(view.aspect, 1.5)
  view = nextTopologyView(view, { width: 127, height: 100 })
  assert.equal(view.aspect, 1.27)

  // 窗口改变形状和全屏（宽高比超过 15%）：重新布局并重新适配。
  const fullscreen = nextTopologyView(first, { width: 992, height: 461 })
  assert.equal(fullscreen.aspect, 992 / 461)
  assert.deepEqual(fullscreen.container, { width: 992, height: 461 })
})
