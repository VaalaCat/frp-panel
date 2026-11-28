<script setup lang="ts">
import { computed, useId } from "vue"
import { useData } from "vitepress"
import IsoCursor from "../primitives/IsoCursor.vue"
import IsoSlab from "../primitives/IsoSlab.vue"
import SceneCanvas from "../primitives/SceneCanvas.vue"
import { getFaceLine, getFaceRoundedRect, getIsoPrism, getRoundedPolylinePath, project, type Vec3 } from "../primitives/iso"
import { easeInOut, getDropStops, getShowStops, vTrack, type SceneStop } from "../primitives/motion"

const { localeIndex } = useData()
const isEn = computed(() => localeIndex.value === "en")

const boardAt: Vec3 = [-86, -57, -2]
const boardSize: Vec3 = [172, 114, 8]
const face = getIsoPrism("floor", boardAt, boardSize, 8).getFacePoint
const box = (u: number, v: number, w: number, h: number, r: number) => getFaceRoundedRect(face, [u, v, w, h, r])
const line = (u: number, v: number, length: number) => getFaceLine(face, [u, v, length])
const trace = (points: [number, number][]) => getRoundedPolylinePath(points.map(([u, v]) => face(u, v)), 2)
const navRows = [
  { v: 24, length: 12, icon: box(13, 29, 5, 5, 1) },
  { v: 42, length: 14, icon: trace([[13, 49], [16, 46], [19, 49], [16, 52], [13, 49]]) },
  { v: 60, length: 10, icon: trace([[13, 65], [15, 67], [13, 69]]) + trace([[19, 65], [17, 69]]) },
  { v: 78, length: 13, icon: box(13, 83, 5, 5, 2.5) },
]
const statCards = [48, 88, 128]
const topologyNodes: [number, number][] = [[72, 72], [104, 69], [139, 57], [139, 83]]
const topologyRoutes = [
  trace([[77, 72], [90, 72], [90, 69], [99, 69]]),
  trace([[109, 69], [122, 69], [122, 57], [134, 57]]),
  trace([[109, 69], [122, 69], [122, 83], [134, 83]]),
]
const topologyStops = getShowStops(0.225, 0.363, 0.027)
const cardsStops = getShowStops(0.411, 0.93, 0.027)

function cursorAt(u: number, v: number) {
  const [x, y] = project(face(u, v))
  return `translate(${x}px, ${y}px)`
}

const cursorStops: SceneStop[] = [
  [0.123, { transform: cursorAt(53, 88) }],
  [0.176, { transform: cursorAt(31, 49) }],
  [0.277, { transform: cursorAt(31, 49) }],
  [0.343, { transform: cursorAt(31, 67) }],
  [0.93, { transform: cursorAt(31, 67) }],
  [0.98, { transform: cursorAt(53, 88) }],
]
const clickStops: SceneStop[] = [
  [0.176, { transform: "scale(1)" }], [0.19, { transform: "scale(.82)" }], [0.211, { transform: "scale(1)" }],
  [0.343, { transform: "scale(1)" }], [0.358, { transform: "scale(.82)" }], [0.38, { transform: "scale(1)" }],
]
const defaultCursor = project(face(31, 49))
const drawId = useId()
const buildLines = topologyRoutes.map(d => ({ d, start: 0.225 }))

// 从起点揭开连线。
function drawLine(start: number): SceneStop[] {
  return [
    [start, { strokeDashoffset: 1, easing: easeInOut }],
    [start + 0.065, { strokeDashoffset: 0 }],
  ]
}
</script>

<template>
  <SceneCanvas view-box="-152 -104 304 208" :period="9000"
    :label="isEn ? 'A dashboard cursor switches between network topology and Worker cards' : '鼠标在管理控制台的网络拓扑和 Worker 卡片之间切换'">
    <defs>
      <mask v-for="({ d, start }, index) in buildLines" :id="`${drawId}-${index}`" :key="index"
        maskUnits="userSpaceOnUse" x="-180" y="-155" width="360" height="275">
        <path v-track="drawLine(start)" class="build-mask" :d="d" fill="none" stroke="white" stroke-width="5"
          pathLength="1" stroke-dasharray="1 1" />
      </mask>
    </defs>
    <IsoSlab v-track="getDropStops(0.005, 0.062, 10)" :at="boardAt" :size="boardSize" :radius="8" has-corner-edge>
      <path v-track="getDropStops(0.057, 0.029, 3)" class="iso-inset" :d="box(6, 6, 160, 10, 3)" />
      <path v-for="u in [10, 16, 22]" :key="u" v-track="getDropStops(0.057, 0.029, 3)" class="iso-inset" :d="box(u, 9, 4, 4, 2)" />
      <path v-track="getDropStops(0.066, 0.03, 3)" class="iso-inset" :d="box(6, 20, 35, 88, 4)" />
      <path v-track="topologyStops" class="active-nav" :d="box(9, 42, 29, 14, 3)" />
      <path v-track="cardsStops" class="active-nav cards" :d="box(9, 60, 29, 14, 3)" />
      <g v-for="(row, index) in navRows" :key="row.v" v-track="getDropStops(0.075 + index * 0.008, 0.03, 6)">
        <path class="iso-inset" :d="row.icon" />
        <path class="iso-row" :d="line(22, row.v + 7, row.length)" />
      </g>
      <g v-for="(u, index) in statCards" :key="u" v-track="getDropStops(0.066 + index * 0.008, 0.035, 6)">
        <path class="iso-inset" :d="box(u, 20, 36, 20, 3)" />
        <path class="iso-row" :d="line(u + 5, 26, 12)" />
        <path class="iso-row" :d="line(u + 5, 33, 8 + index * 4)" />
        <path class="scene-light" :d="box(u + 27, 25, 3, 3, 1.5)" />
      </g>
      <path v-track="getDropStops(0.075, 0.034, 6)" class="iso-inset" :d="box(48, 45, 116, 63, 4)" />
      <path v-for="(v, index) in [53, 64, 75, 86, 97]" :key="v"
        v-track="getDropStops(0.084 + Math.floor(index / 2) * 0.008, 0.032, 5)" class="iso-row" :d="line(54, v, 102)" />
      <g v-track="topologyStops">
        <path class="work-area" :d="box(50, 47, 112, 59, 3)" />
        <path v-for="(route, index) in topologyRoutes" :key="route" :mask="`url(#${drawId}-${index})`"
          data-build-line class="scene-wire scene-wire--hi" :d="route" />
        <path v-for="[u, v] in topologyNodes" :key="u + ',' + v" class="active-nav" :d="box(u - 5, v - 4, 10, 8, 2)" />
      </g>
      <g v-track="cardsStops" class="cards">
        <path class="work-area" :d="box(50, 47, 112, 59, 3)" />
        <g v-for="u in [56, 109]" :key="u">
          <path class="iso-inset" :d="box(u, 53, 46, 43, 3)" />
          <path class="scene-wire scene-wire--hi" :d="trace([[u + 10, 58], [u + 7, 62], [u + 10, 66]])" />
          <path class="scene-wire scene-wire--hi" :d="trace([[u + 15, 58], [u + 18, 62], [u + 15, 66]])" />
          <path v-for="(v, index) in [73, 80, 87]" :key="v" class="iso-row" :d="line(u + 7 + index * 3, v, 29 - index * 7)" />
        </g>
      </g>
    </IsoSlab>
    <g v-track="getDropStops(0.088, 0.035, 6)">
      <g v-track="cursorStops" :style="{ transform: `translate(${defaultCursor[0]}px, ${defaultCursor[1]}px)` }">
        <g v-track="clickStops"><IsoCursor :point="[0, 0]" /></g>
      </g>
    </g>
  </SceneCanvas>
</template>

<style scoped>
.work-area {
  fill: var(--scene-plate);
}

.active-nav {
  fill: color-mix(in srgb, var(--scene-hi) 14%, var(--scene-plate));
  stroke: var(--scene-hi);
  stroke-width: 0.8;
}

.cards {
  opacity: 0;
}

.build-mask {
  vector-effect: none;
}

@media (prefers-reduced-motion: reduce) {
  [data-build-line] { mask: none; }
}
</style>
