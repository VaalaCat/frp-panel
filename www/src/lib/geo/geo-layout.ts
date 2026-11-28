import { forceCollide, forceSimulation, forceX, forceY } from "d3-force"
import { geoDistance, geoNaturalEarth1, type GeoProjection } from "d3-geo"
import { GeoSource, type GeoLocation } from "../pb/common"
import { landGrid, landMask } from "./land-mask"

export type GeoPoint = { x: number; y: number }

export type GeoMapNode = {
  id: string
  label: string
  kind?: "agent" | "master"
  version?: string
  status: "online" | "offline" | "unknown"
  location?: GeoLocation
  locationLabel?: string
  interfaceName?: string
  ip?: string
}

export type GeoMapEdge = {
  id: string
  source: string
  target: string
  direct?: boolean
  dashed?: boolean
  color?: "primary" | "success" | "muted-foreground"
  opacity?: number
  candidate?: boolean
  latencyMs?: number
  unreachable?: boolean
}

type GeoBounds = GeoPoint & { width: number; height: number }
type GeoDock = "lan" | "unlocated"

export type GeoLayout = {
  projection: GeoProjection
  worldBounds: GeoBounds
  focusBounds?: GeoBounds
  anchors: Map<string, GeoPoint>
  positions: Map<string, GeoPoint>
  docks: Partial<Record<GeoDock, GeoBounds>>
  countryOnly: boolean
}

type LocatedNode = { id: string; coordinates: [number, number]; city: string }
type Particle = GeoPoint & { id: string; anchor: GeoPoint }

const MAP_WIDTH = 1000
const MAP_HEIGHT = 520
const dockSpacing = 16
const dockColumns = 10

export function buildGeoLayout(nodes: readonly GeoMapNode[]): GeoLayout {
  const sorted = [...nodes].sort((a, b) =>
    a.id === b.id ? 0 : a.id < b.id ? -1 : 1
  )
  const located: LocatedNode[] = []
  const dockNodes: Record<GeoDock, GeoMapNode[]> = { lan: [], unlocated: [] }
  let meanX = 0
  let meanY = 0
  for (const node of sorted) {
    const { id, location } = node
    if (
      location?.source !== GeoSource.GEOIP ||
      !(
        Math.abs(location.longitude) <= 180 && Math.abs(location.latitude) <= 90
      )
    ) {
      dockNodes[location?.source === GeoSource.LAN ? "lan" : "unlocated"].push(
        node
      )
      continue
    }
    const { longitude, latitude, city } = location
    const coordinates: [number, number] = [longitude, latitude]
    located.push({ id, coordinates, city })
    const lon = (longitude * Math.PI) / 180
    const cosLat = Math.cos((latitude * Math.PI) / 180)
    meanX += cosLat * Math.cos(lon)
    meanY += cosLat * Math.sin(lon)
  }
  // Only the horizontal components of the mean unit vector affect the meridian.
  const meridian =
    Math.hypot(meanX, meanY) > located.length * 1e-10
      ? (Math.atan2(meanY, meanX) * 180) / Math.PI
      : 0
  const projection = geoNaturalEarth1()
    .rotate([-meridian, 0])
    .fitExtent(
      [
        [24, 24],
        [976, 496],
      ],
      { type: "Sphere" }
    )

  const anchors = new Map<string, GeoPoint>()
  const groups = new Map<string, Particle[]>()
  const particles = located.map(({ id, coordinates }): Particle => {
    const [x, y] = projection(coordinates)!
    const anchor = { x, y }
    anchors.set(id, anchor)
    const particle = { id, anchor, ...anchor }
    const key = `${anchor.x},${anchor.y}`
    const group = groups.get(key)
    if (group) group.push(particle)
    else groups.set(key, [particle])
    return particle
  })

  for (const group of groups.values()) {
    if (group.length < 2) continue
    for (const [index, particle] of group.entries()) {
      const angle = Math.PI / 2 + (2 * Math.PI * index) / group.length
      particle.x += 12 * Math.cos(angle)
      particle.y += 12 * Math.sin(angle)
    }
  }
  forceSimulation(particles)
    .stop()
    .force("x", forceX<Particle>((node) => node.anchor.x).strength(0.85))
    .force("y", forceY<Particle>((node) => node.anchor.y).strength(0.85))
    .force("collide", forceCollide<Particle>(15).strength(1).iterations(4))
    .tick(100)
  const positions = new Map(particles.map(({ id, x, y }) => [id, { x, y }]))
  const padding = 40
  let worldLeft = 0
  let worldTop = 0
  let worldRight = MAP_WIDTH
  let worldBottom = MAP_HEIGHT
  for (const { x, y } of positions.values()) {
    worldLeft = Math.min(worldLeft, x - padding)
    worldTop = Math.min(worldTop, y - padding)
    worldRight = Math.max(worldRight, x + padding)
    worldBottom = Math.max(worldBottom, y + padding)
  }

  const docks: GeoLayout["docks"] = {}
  let dockX = 24
  for (const kind of ["lan", "unlocated"] as const) {
    const group = dockNodes[kind]
    if (group.length === 0) continue
    group.sort(
      (a, b) =>
        Number(b.kind === "master") - Number(a.kind === "master") ||
        Number(b.status === "online") - Number(a.status === "online")
    )
    const master = group[0].kind === "master" ? group[0] : undefined
    const agents = master ? group.slice(1) : group
    // Labels keep their screen size as the map zooms out.
    const masterRowHeight = master ? 72 : 0
    const columns = Math.max(1, Math.min(dockColumns, agents.length))
    const width = Math.max(columns * dockSpacing, master ? 192 : 0)
    const height =
      masterRowHeight + Math.ceil(agents.length / columns) * dockSpacing
    const y = Math.max(32, MAP_HEIGHT - dockSpacing - height)
    docks[kind] = { x: dockX, y, width, height }
    if (master) {
      positions.set(master.id, {
        x: dockX + dockSpacing / 2,
        y: y + masterRowHeight / 2,
      })
    }
    for (const [index, { id }] of agents.entries()) {
      positions.set(id, {
        x: dockX + ((index % columns) + 0.5) * dockSpacing,
        y:
          y +
          masterRowHeight +
          (Math.floor(index / columns) + 0.5) * dockSpacing,
      })
    }
    dockX += width + 24
    worldBottom = Math.max(worldBottom, y + height + dockSpacing)
  }

  let cluster: LocatedNode[] = []
  const focusRadius = 3000 / 6371
  for (const center of located) {
    const nearby = located.filter(
      (node) => geoDistance(center.coordinates, node.coordinates) <= focusRadius
    )
    if (nearby.length > cluster.length) cluster = nearby
  }

  let focusBounds: GeoBounds | undefined
  if (cluster.length > 0 && cluster.length >= located.length * 0.6) {
    let left = Infinity
    let top = Infinity
    let right = -Infinity
    let bottom = -Infinity
    for (const { id } of cluster) {
      const anchor = anchors.get(id)!
      const pos = positions.get(id)!
      left = Math.min(left, anchor.x, pos.x)
      top = Math.min(top, anchor.y, pos.y)
      right = Math.max(right, anchor.x, pos.x)
      bottom = Math.max(bottom, anchor.y, pos.y)
    }
    const width = Math.max(220, right - left)
    const height = Math.max(120, bottom - top)
    focusBounds = {
      x: (left + right - width) / 2,
      y: (top + bottom - height) / 2,
      width,
      height,
    }
  }

  return {
    projection,
    worldBounds: {
      x: worldLeft,
      y: worldTop,
      width: worldRight - worldLeft,
      height: worldBottom - worldTop,
    },
    focusBounds,
    anchors,
    positions,
    docks,
    countryOnly: located.length > 0 && located.every(({ city }) => city === ""),
  }
}

// 按输入顺序挑出屏幕上有空位的常驻名称。
export function pickVisibleLabelIds(
  nodes: readonly { id: string; position: GeoPoint }[],
  zoom: number
): Set<string> {
  const points = nodes.map(({ id, position }) => ({
    id,
    x: position.x * zoom,
    y: position.y * zoom,
  }))
  const visible = new Set<string>()
  const labels: GeoBounds[] = []
  for (const point of points) {
    const { id, x, y } = point
    const label = { x: x + 8, y: y - 8, width: 88, height: 16 }
    const blocked = points.some((other) => {
      if (other === point) return false
      const dx = other.x - x
      const dy = other.y - y
      return (
        dx * dx + dy * dy < 24 * 24 ||
        (dx > 8 - 7 && dx < 96 + 7 && Math.abs(dy) < 8 + 7)
      )
    })
    if (
      blocked ||
      labels.some(
        (other) =>
          Math.abs(other.x - label.x) < label.width &&
          Math.abs(other.y - label.y) < label.height
      )
    )
      continue
    visible.add(id)
    labels.push(label)
  }
  return visible
}

export function hasGeoLeaderLine(anchor: GeoPoint, pos: GeoPoint): boolean {
  return Math.hypot(anchor.x - pos.x, anchor.y - pos.y) > 8
}

export function computeLandDotsPath(
  projection: GeoProjection,
  mask = landMask
): string {
  const dots: string[] = []
  const { step, columns, rows } = landGrid
  for (let y = 3.5; y < MAP_HEIGHT; y += 7) {
    for (let x = 3.5; x < MAP_WIDTH; x += 7) {
      const coordinates = projection.invert?.([x, y])
      if (!coordinates || !coordinates.every(Number.isFinite)) continue
      const projected = projection(coordinates)
      // A point outside the globe can have an inverse on the opposite side.
      if (!projected || Math.hypot(projected[0] - x, projected[1] - y) >= 1)
        continue

      const [longitude, latitude] = coordinates
      const column = Math.min(columns - 1, Math.floor((longitude + 180) / step))
      const row = Math.min(rows - 1, Math.floor((latitude + 90) / step))
      if (column < 0 || row < 0) continue
      const index = row * columns + column
      if (mask[index >> 3] & (1 << (index & 7))) dots.push(`M${x} ${y}h0`)
    }
  }
  return dots.join("")
}
