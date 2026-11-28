<script setup lang="ts">
// 三张功能卡依次插入节点主板，前沿对应的指示灯随之点亮。
import { computed, useId } from "vue"
import { useData } from "vitepress"
import IsoSlab from "../primitives/IsoSlab.vue"
import SceneCanvas from "../primitives/SceneCanvas.vue"
import { getFaceLine, getFaceRoundedRect, getIsoTranslate, getRoundedPolylinePath, type Vec3 } from "../primitives/iso"
import { easeInOut, getDropStops, getShowStops, vTrack, type SceneStop } from "../primitives/motion"

const { localeIndex } = useData()
const isEn = computed(() => localeIndex.value === "en")
const boardAt: Vec3 = [-78, -56, 0]
const boardSize: Vec3 = [156, 112, 10]
const boardFace = (u: number, v: number): Vec3 => [boardAt[0] + u, boardAt[1] + v, boardSize[2]]

const cards = [
  { kind: "web", offset: 9, size: [76, 26, 6], radius: 3, dockAt: 0.125 },
  { kind: "mesh", offset: 43, size: [70, 27, 6], radius: 7, dockAt: 0.134 },
  { kind: "worker", offset: 78, size: [74, 25, 6], radius: 4, dockAt: 0.143 },
] satisfies { kind: string; offset: number; size: Vec3; radius: number; dockAt: number }[]

const slots = cards.map(({ offset, size: [width, depth], radius }): [number, number, number, number, number] =>
  [117 - width, offset - 2, width + 4, depth + 4, radius + 1],
)
const away = getIsoTranslate([-12, 0, 26])
const docked = getIsoTranslate([0, 0, 0])

const modules = cards.map(({ kind, offset, size, radius, dockAt }) => {
  const at = boardFace(119 - size[0], offset)
  const face = (u: number, v: number): Vec3 => [at[0] + u, at[1] + v, at[2] + size[2]]
  const line = (u: number, v: number, length: number) => getFaceLine(face, [u, v, length])
  const rect = (u: number, v: number, width: number, depth: number, r: number) =>
    getFaceRoundedRect(face, [u, v, width, depth, r])
  const stroke = (points: [number, number][]) => getRoundedPolylinePath(points.map(([u, v]) => face(u, v)), 1)
  const ledY = offset + size[1] / 2
  const slide: SceneStop[] = [
    [dockAt - 0.07, { opacity: 0, transform: away }],
    [dockAt - 0.047, { opacity: 1, transform: away }],
    [dockAt, { opacity: 1, transform: docked }],
    [0.93, { opacity: 1, transform: docked }],
    [0.96, { opacity: 0, transform: docked }],
  ]

  return {
    kind, at, size, radius, dockAt, slide, line, rect, stroke,
    led: getFaceRoundedRect(boardFace, [135, ledY - 2.6, 8, 5.2, 2.6]),
    trace: getRoundedPolylinePath(
      [boardFace(17, ledY - 4), boardFace(28, ledY - 4), boardFace(28, ledY), boardFace(115 - size[0], ledY)],
      2,
    ),
    contact: getFaceLine(boardFace, [123, ledY, 8]),
  }
})
const drawId = useId()
const buildLines = modules.map((card, index) => ({ d: card.trace + card.contact, start: 0.077 + index * 0.006 }))

// 从起点揭开连线。
function drawLine(start: number): SceneStop[] {
  return [
    [start, { strokeDashoffset: 1, easing: easeInOut }],
    [start + 0.065, { strokeDashoffset: 0 }],
  ]
}
</script>

<template>
  <SceneCanvas
    view-box="-138 -110 276 202"
    :period="9000"
    :label="isEn ? 'One frp-panel node powers tunneling, WireGuard networking, and Workers' : '同一个 frp-panel 节点承载内网穿透、WireGuard 组网与 Worker 函数'"
  >
    <defs>
      <mask v-for="({ d, start }, index) in buildLines" :id="`${drawId}-${index}`" :key="index"
        maskUnits="userSpaceOnUse" x="-180" y="-155" width="360" height="275">
        <path v-track="drawLine(start)" class="build-mask" :d="d" fill="none" stroke="white" stroke-width="5"
          pathLength="1" stroke-dasharray="1 1" />
      </mask>
    </defs>
    <IsoSlab v-track="getDropStops(0.005, 0.06, 16)" :at="boardAt" :size="boardSize" :radius="9" :insets="slots" has-corner-edge>
      <path v-for="(v, index) in [12, 30, 46, 64, 80, 98]" :key="v"
        v-track="getDropStops(0.055 + Math.floor(index / 2) * 0.009, 0.027, 5)" class="iso-inset"
        :d="getFaceRoundedRect(boardFace, [8, v, 10, 3, 1])" />
      <g v-for="(card, index) in modules" :key="card.kind">
        <path :mask="`url(#${drawId}-${index})`" data-build-line class="scene-wire scene-wire--lo" :d="card.trace + card.contact" />
        <path v-track="getDropStops(0.055 + index * 0.009, 0.027, 5)" class="led-off" :d="card.led" />
        <path v-track="getShowStops(card.dockAt + 0.035, 0.93, 0.03)" class="scene-light" :d="card.led" />
      </g>
    </IsoSlab>

    <g v-for="card in modules" :key="card.kind" v-track="card.slide">
      <IsoSlab :at="card.at" :size="card.size" :radius="card.radius">
        <template v-if="card.kind === 'web'">
          <path class="iso-inset" :d="card.rect(10, 4, 56, 18, 2) + card.line(10, 11, 56)" />
          <path v-for="u in [14, 19, 24]" :key="u" class="art-dot" :d="card.rect(u, 6, 2.5, 2.5, 1.25)" />
          <path class="iso-row" :d="card.line(32, 7.3, 25) + card.line(17, 16, 29)" />
        </template>
        <template v-else-if="card.kind === 'mesh'">
          <path class="art-wire" :d="card.rect(13, 5, 24, 13, 6.5)" />
          <path class="mesh-overlap" :d="card.rect(32, 9, 24, 13, 6.5)" />
          <path class="art-wire" :d="card.rect(32, 9, 24, 13, 6.5) + card.line(27, 18, 9)" />
        </template>
        <template v-else>
          <path class="art-wire" :d="card.stroke([[17, 8], [11, 13], [17, 18]]) + card.stroke([[22, 18], [28, 13], [22, 8]])" />
          <path class="iso-row" :d="card.line(36, 7, 27) + card.line(42, 13, 17) + card.line(36, 19, 21)" />
        </template>
      </IsoSlab>
    </g>
  </SceneCanvas>
</template>

<style scoped>
.led-off,
.art-dot {
  fill: var(--scene-lo);
}

.art-wire,
.mesh-overlap {
  fill: none;
  stroke: var(--scene-mid);
  stroke-width: 1.4;
  stroke-linecap: round;
  stroke-linejoin: round;
}

.mesh-overlap {
  stroke: var(--scene-plate);
  stroke-width: 3.6;
}

.build-mask {
  vector-effect: none;
}

@media (prefers-reduced-motion: reduce) {
  [data-build-line] { mask: none; }
}
</style>
