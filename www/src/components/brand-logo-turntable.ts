const center = 512
const halfSide = 183.7
const pitch = Math.atan(1 / Math.SQRT2)
const cosPitch = Math.cos(pitch)
const sinPitch = Math.sin(pitch)
const period = 1.3

const vertices = [
  [-1, -1, -1],
  [-1, -1, 1],
  [-1, 1, -1],
  [-1, 1, 1],
  [1, -1, -1],
  [1, -1, 1],
  [1, 1, -1],
  [1, 1, 1],
] as const
const edges = [
  [0, 1],
  [0, 2],
  [0, 4],
  [1, 3],
  [1, 5],
  [2, 3],
  [2, 6],
  [3, 7],
  [4, 5],
  [4, 6],
  [5, 7],
  [6, 7],
] as const

function smoothstep(min: number, max: number, value: number) {
  const t = Math.min(1, Math.max(0, (value - min) / (max - min)))
  return t * t * (3 - 2 * t)
}

export function animateLogoTurntable(mark: SVGGElement, cube: SVGGElement) {
  const paths = Array.from({ length: edges.length * 2 }, () =>
    document.createElementNS("http://www.w3.org/2000/svg", "path")
  )
  cube.replaceChildren(...paths)

  let start: number
  function frame(now: number) {
    const elapsed = (now - start) / 1000
    const phase = (elapsed % period) / period
    const eased = phase - (Math.sin(2 * Math.PI * phase) / (2 * Math.PI)) * 0.6
    const yaw = Math.PI / 4 + (eased * Math.PI) / 2
    const cosYaw = Math.cos(yaw)
    const sinYaw = Math.sin(yaw)
    const projected = vertices.map(([x, y, z]) => {
      const yawX = cosYaw * x + sinYaw * z
      const yawZ = -sinYaw * x + cosYaw * z
      return {
        x: center + yawX * halfSide,
        y: center - (cosPitch * y - sinPitch * yawZ) * halfSide,
        z: sinPitch * y + cosPitch * yawZ,
      }
    })
    const sortedEdges = edges
      .map(([from, to]) => {
        const a = projected[from]
        const b = projected[to]
        return { a, b, depth: (a.z + b.z) / 2 }
      })
      .sort((a, b) => a.depth - b.depth)

    let used = 0
    for (const { a, b, depth } of sortedEdges) {
      const near = smoothstep(-0.3, 0.3, a.z - b.z)
      const base = smoothstep(-1.15, -0.1, depth)
      const front = smoothstep(0.25, 1.1, depth)

      // Blend which end the segment starts from as the edge turns.
      function draw(length: number, width: number, className: string) {
        if (length <= 0.01) return
        const from = (1 - near) * (1 - length)
        const to = from + length
        const dx = b.x - a.x
        const dy = b.y - a.y
        const path = paths[used++]
        path.setAttribute("class", className)
        path.setAttribute(
          "d",
          `M${a.x + dx * from} ${a.y + dy * from}L${a.x + dx * to} ${a.y + dy * to}`
        )
        path.setAttribute(
          "stroke-width",
          (width * smoothstep(0, 0.25, length)).toFixed(1)
        )
        path.style.display = ""
      }
      draw(base, 60, "brand-logo-frame")
      draw(front, 80, "brand-logo-spoke")
    }
    for (let index = used; index < paths.length; index++) {
      paths[index].style.display = "none"
    }
    mark.setAttribute("display", "none")
    cube.removeAttribute("display")
    request = requestAnimationFrame(frame)
  }

  // At t=0 use the exact static paths, including their line joins.
  let request = requestAnimationFrame((now) => {
    start = now
    request = requestAnimationFrame(frame)
  })
  return () => {
    cancelAnimationFrame(request)
    cube.setAttribute("display", "none")
    mark.removeAttribute("display")
  }
}
