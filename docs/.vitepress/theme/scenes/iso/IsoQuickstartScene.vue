<script setup lang="ts">
// 令牌从控制台底部插入，列表浮出第三个节点，状态灯亮起并显示心跳。
import { computed, useId } from "vue"
import { useData } from "vitepress"
import IsoSlab from "../primitives/IsoSlab.vue"
import SceneCanvas from "../primitives/SceneCanvas.vue"
import { getFaceLine, getFaceRoundedRect, getRoundedPolylinePath, project, type Vec3 } from "../primitives/iso"
import { easeInOut, getDropStops, getRiseStops, getShowStops, getTravelStops, vTrack, type SceneStop } from "../primitives/motion"

const { localeIndex } = useData()
const isEn = computed(() => localeIndex.value === "en")
const windowAt: Vec3 = [-6, -94, -54]
const windowSize: Vec3 = [188, 108, 6]
const face = (u: number, v: number): Vec3 =>
  [windowAt[0] + windowSize[2], windowAt[1] + windowSize[0] - u, windowAt[2] + windowSize[1] - v]
const line = (u: number, v: number, length: number) => getFaceLine(face, [u, v, length])
const rect = (u: number, v: number, w: number, h: number, r: number) =>
  getFaceRoundedRect(face, [u, v, w, h, r])

const rows = [{ v: 47, name: 35, address: 20 }, { v: 63, name: 27, address: 26 }, { v: 79, name: 39, address: 23 }]
const slot = rect(91, 92, 46, 9, 4)
const slotCenter = project(face(114, 96.5))
const tokenRoute = [project(face(114, 123)), project(face(114, 109)), slotCenter]
const tokenStops = getTravelStops(0.115, 0.07, tokenRoute)
const token = getFaceRoundedRect((u, v) => [0, -u, -v], [-9, -3, 18, 6, 3])
const heartbeat = getRoundedPolylinePath(
  [[150, 79], [155, 79], [158, 75.5], [161, 82.3], [164, 77.5], [167, 79], [174, 79]]
    .map(([u, v]) => face(u, v)),
  0.7,
)
const linkPath = line(104, 96.5, 21)
const linkStops: SceneStop[] = [
  [0.193, { opacity: 0 }],
  [0.199, { opacity: 1 }],
  [0.93, { opacity: 1 }],
  [0.96, { opacity: 0 }],
]
const heartbeatStops: SceneStop[] = [
  [0.29, { opacity: 0.45 }],
  [0.32, { opacity: 1 }],
  [0.35, { opacity: 0.52 }],
  [0.38, { opacity: 0.52 }],
  [0.41, { opacity: 1 }],
  [0.44, { opacity: 0.52 }],
  [0.93, { opacity: 0.52 }],
]
const drawId = useId()
const buildLines = [{ d: linkPath, start: 0.193 }]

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
    view-box="-118 -122 236 244"
    :period="9000"
    :label="isEn ? 'Enroll a node with a join token and see it come online in the Nodes console' : '使用接入口令注册节点，在控制台的节点列表中看到新节点上线'"
  >
    <defs>
      <mask v-for="({ d, start }, index) in buildLines" :id="`${drawId}-${index}`" :key="index"
        maskUnits="userSpaceOnUse" x="-180" y="-155" width="360" height="275">
        <path v-track="drawLine(start)" class="build-mask" :d="d" fill="none" stroke="white" stroke-width="5"
          pathLength="1" stroke-dasharray="1 1" />
      </mask>
    </defs>
    <IsoSlab v-track="getDropStops(0.005, 0.063, 4)" :at="windowAt" :size="windowSize" plane="wall-y" :radius="8" />
    <g v-track="getDropStops(0.059, 0.028, 6)">
      <path v-for="u in [11, 18, 25]" :key="u" class="window-dot" :d="rect(u - 2, 7, 4, 4, 2)" />
      <path class="iso-row" :d="line(35, 9, 21)" />
    </g>
    <g v-track="getDropStops(0.068, 0.03, 6)">
      <path class="iso-inset" :d="rect(7, 17, 33, 85, 4) + rect(46, 17, 135, 70, 4)" />
      <path class="nav-active" :d="rect(10, 24, 27, 12, 2)" />
      <path v-for="v in [30, 46, 59, 72]" :key="v" class="iso-row" :d="line(16, v, 15)" />
    </g>

    <g v-track="getDropStops(0.077, 0.03, 6)">
      <path class="table-heading" :d="line(56, 25, 24)" />
      <path class="iso-row" :d="line(65, 34, 20) + line(117, 34, 17) + line(149, 34, 21)" />
    </g>
    <g v-for="(row, index) in rows" :key="row.v" v-track="index === 2 ? getRiseStops(0.288, 0.93, 7, 0.027) : getDropStops(0.086 + index * 0.009, 0.035, 6)">
      <path class="scene-wire scene-wire--lo" :d="line(52, row.v - 7, 123)" />
      <path class="status-off" :d="rect(53, row.v - 2.7, 5.4, 5.4, 2.7)" />
      <path v-if="index === 2" v-track="getShowStops(0.318, 0.93, 0.027)"
        class="scene-light" :d="rect(53, row.v - 2.7, 5.4, 5.4, 2.7)" />
      <path class="iso-row" :d="line(65, row.v, row.name) + line(117, row.v, row.address)" />
      <path v-if="index === 2" v-track="heartbeatStops" class="scene-wire scene-wire--hi" :d="heartbeat" />
      <path v-else class="iso-row" :d="line(150, row.v, 14)" />
    </g>

    <path v-track="getDropStops(0.077, 0.03, 6)" class="iso-inset" :d="slot" />
    <path v-track="linkStops" class="scene-wire scene-wire--hi" :d="linkPath" :mask="`url(#${drawId}-0)`" data-build-line />
    <path v-track="tokenStops" class="token" :d="token" />
  </SceneCanvas>
</template>

<style scoped>
.window-dot,
.status-off {
  fill: var(--scene-mid);
}

.nav-active {
  fill: color-mix(in srgb, var(--scene-hi) 13%, transparent);
}

.table-heading {
  fill: none;
  stroke: var(--scene-edge);
  stroke-width: 2.7;
  stroke-linecap: round;
}

.token {
  fill: var(--scene-hi);
  opacity: 0;
}

.build-mask {
  vector-effect: none;
}

@media (prefers-reduced-motion: reduce) {
  [data-build-line] { mask: none; }
}
</style>
