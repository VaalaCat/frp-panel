import assert from "node:assert/strict"
import { test } from "node:test"
import { GeoSource } from "../pb/common"
import {
  buildGeoLayout,
  computeLandDotsPath,
  hasGeoLeaderLine,
  pickVisibleLabelIds,
  type GeoMapNode,
} from "./geo-layout"
import { landMask } from "./land-mask"

function located(id: string, longitude: number, latitude = 0): GeoMapNode {
  return {
    id,
    label: id,
    status: "online",
    location: {
      source: GeoSource.GEOIP,
      country: "",
      city: "",
      latitude,
      longitude,
    },
  }
}

test("nodes at the same coordinates spread deterministically by ID", () => {
  const nodes = [located("c", 0), located("a", 0), located("b", 0)]
  const layout = buildGeoLayout(nodes)
  assert.deepEqual(
    layout.positions,
    buildGeoLayout([...nodes].reverse()).positions
  )
  assert.equal(
    new Set([...layout.positions.values()].map(({ x, y }) => `${x},${y}`)).size,
    3
  )
  assert.deepEqual(layout.anchors.get("a"), layout.anchors.get("b"))
  assert.equal(
    hasGeoLeaderLine(layout.anchors.get("a")!, layout.positions.get("a")!),
    true
  )
})

test("a single located node stays on its anchor, including at zero degrees", () => {
  const layout = buildGeoLayout([located("a", 0)])
  assert.deepEqual(layout.anchors.get("a"), { x: 500, y: 260 })
  assert.deepEqual(layout.positions.get("a"), layout.anchors.get("a"))
  assert.deepEqual(layout.focusBounds, {
    x: 390,
    y: 200,
    width: 220,
    height: 120,
  })
})

test("an eight-unit offset is the maximum without a leader line", () => {
  const anchor = { x: 10, y: 10 }
  assert.equal(hasGeoLeaderLine(anchor, { x: 18, y: 10 }), false)
  assert.equal(hasGeoLeaderLine(anchor, { x: 18, y: 11 }), true)
})

test("empty docks have no bounds", () => {
  assert.deepEqual(buildGeoLayout([located("geo", 0)]).docks, {})
})

test("Master has its own first row in either dock", () => {
  for (const [kind, source] of [
    ["lan", GeoSource.LAN],
    ["unlocated", GeoSource.UNSPECIFIED],
  ] as const) {
    const location = {
      source,
      latitude: 0,
      longitude: 0,
      country: "",
      city: "",
    }
    const { docks, positions } = buildGeoLayout([
      { id: "agent", label: "Agent", status: "online", location },
      {
        id: "master",
        label: "Master",
        kind: "master",
        status: "online",
        location,
      },
    ])
    const dock = docks[kind]!
    assert.ok(dock.width >= 128)
    assert.equal(positions.get("master")!.x, dock.x + 8)
    assert.ok(positions.get("master")!.y > dock.y)
    assert.equal(positions.get("agent")!.x, positions.get("master")!.x)
    assert.ok(positions.get("agent")!.y >= positions.get("master")!.y + 20)
    assert.ok(positions.get("agent")!.y + 5 < dock.y + dock.height)
  }
})

test("LAN and unlocated docks contain only their own dots and have no anchors", () => {
  const lan = located("lan", 0)
  lan.location!.source = GeoSource.LAN
  const unspecified = located("unspecified", 0)
  unspecified.location!.source = GeoSource.UNSPECIFIED
  const missing: GeoMapNode = {
    id: "missing",
    label: "Missing",
    status: "unknown",
  }
  const layout = buildGeoLayout([lan, unspecified, missing])
  assert.equal(layout.anchors.size, 0)
  assert.ok(layout.docks.lan)
  assert.ok(layout.docks.unlocated)
  assert.equal(buildGeoLayout([lan]).docks.unlocated, undefined)
  assert.equal(buildGeoLayout([missing]).docks.lan, undefined)
  assert.equal(layout.focusBounds, undefined)
})

test("59 unlocated nodes fit in a compact online-first grid beside LAN", () => {
  const nodes = Array.from({ length: 59 }, (_, index): GeoMapNode => ({
    id: String(index),
    label: String(index),
    status: index === 58 ? "online" : "unknown",
  }))
  const lan = located("lan", 0)
  lan.location!.source = GeoSource.LAN
  const { positions, worldBounds, docks } = buildGeoLayout([lan, ...nodes])
  const dock = docks.unlocated!
  assert.equal(dock.width, 160)
  assert.equal(dock.height, 96)
  assert.ok(dock.x > docks.lan!.x + docks.lan!.width)
  assert.equal(dock.y + dock.height, docks.lan!.y + docks.lan!.height)
  assert.ok(worldBounds.y + worldBounds.height < 600)
  assert.deepEqual(positions.get("58"), { x: dock.x + 8, y: dock.y + 8 })
  const dots = nodes.map(({ id }) => positions.get(id)!)
  for (const [index, { x, y }] of dots.entries()) {
    assert.ok(x - 5 >= dock.x && x + 5 <= dock.x + dock.width)
    assert.ok(y - 5 >= dock.y && y + 5 <= dock.y + dock.height)
    assert.ok(
      dots.slice(index + 1).every((p) => Math.hypot(x - p.x, y - p.y) >= 16)
    )
  }
})

test("labels hide throughout a tight grid and appear when zoom leaves space", () => {
  const nodes = [
    { id: "a", position: { x: 0, y: 0 } },
    { id: "b", position: { x: 16, y: 0 } },
    { id: "c", position: { x: 0, y: 16 } },
    { id: "d", position: { x: 16, y: 16 } },
  ]
  assert.deepEqual(pickVisibleLabelIds(nodes, 1), new Set())
  assert.deepEqual(pickVisibleLabelIds(nodes, 2), new Set(["b", "d"]))
})

test("labels avoid other labels and dots even when neighbors are far enough apart", () => {
  const nodes = [
    { id: "a", position: { x: 0, y: 0 } },
    { id: "b", position: { x: 60, y: 15 } },
    { id: "c", position: { x: 0, y: 40 } },
  ]
  assert.deepEqual(pickVisibleLabelIds(nodes, 1), new Set(["a", "c"]))
  nodes[1].position.y = 0
  assert.deepEqual(pickVisibleLabelIds(nodes, 1), new Set(["b", "c"]))
})

test("focus requires at least 60% of located nodes within 3,000 km of a node", () => {
  const otherNodes = [
    located("a", 0),
    located("c", 0, 5),
    located("d", -120),
    located("e", 140),
  ]
  assert.ok(buildGeoLayout([...otherNodes, located("b", 26.9)]).focusBounds)
  assert.equal(
    buildGeoLayout([...otherNodes, located("b", 27)]).focusBounds,
    undefined
  )
})

test("equally large focus groups favor the center with the first stable ID", () => {
  const layout = buildGeoLayout([
    located("a", 60),
    located("b", 20),
    located("c", 40),
    located("d", 0),
    located("e", 80),
  ])
  assert.ok(layout.focusBounds)
  assert.ok(layout.focusBounds.x + layout.focusBounds.width / 2 > 500)
})

test("the central meridian follows nodes across the antimeridian", () => {
  const layout = buildGeoLayout([located("a", 179), located("b", -179)])
  assert.ok(Math.abs(layout.projection.rotate()[0]) > 179)
  assert.ok(
    Math.abs(layout.anchors.get("a")!.x - layout.anchors.get("b")!.x) < 10
  )
  const opposed = buildGeoLayout([located("a", 0), located("b", 180)])
  assert.equal(Math.abs(opposed.projection.rotate()[0]), 0)
})

test("an all-land mask still omits points outside the projected globe", () => {
  const allLand = new Uint8Array(landMask.length).fill(255)
  const { projection } = buildGeoLayout([])
  const dots = computeLandDotsPath(projection, allLand)
  assert.match(dots, /M500\.5 255\.5h0/)
  assert.match(dots, /M129\.5 255\.5h0/)
  assert.doesNotMatch(dots, /M31\.5 31\.5h0/)
  assert.doesNotMatch(dots, /M969\.5 486\.5h0/)
})
