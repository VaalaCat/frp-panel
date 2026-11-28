<script setup lang="ts">
import { computed, useId } from "vue"
import { useData } from "vitepress"
import IsoSlab from "../primitives/IsoSlab.vue"
import SceneCanvas from "../primitives/SceneCanvas.vue"
import { getFaceLine, getFaceRoundedRect, getIsoPrism, getIsoTranslate, project, type Vec3 } from "../primitives/iso"
import { easeInOut, getDropStops, getShowStops, vTrack, type SceneStop } from "../primitives/motion"

const { localeIndex } = useData()
const isEn = computed(() => localeIndex.value === "en")

const sheetAt: Vec3 = [-92, -62, 0]
const sheetSize: Vec3 = [184, 124, 5]
const face = getIsoPrism("floor", sheetAt, sheetSize, 11).getFacePoint
const knobSize: Vec3 = [16, 12, 4]
const rows = [
  { b: 25, lengths: [65, 52, 29], tone: "hi" },
  { b: 62, lengths: [56, 45, 24], tone: "edge" },
  { b: 99, lengths: [70, 50, 34], tone: "edge" },
].map(({ b, lengths, tone }, index) => {
  const flipAt = 0.117 + index * 0.027
  const off = getIsoTranslate([-20, 0, 0])
  const on = getIsoTranslate([0, 0, 0])
  const stops: SceneStop[] = [
    [flipAt, { transform: off }],
    [flipAt + 0.055, { transform: on }],
    [0.93, { transform: on }],
    [0.98, { transform: off }],
  ]
  return {
    b,
    tone: tone as "hi" | "edge",
    flipAt,
    stops,
    marks: lengths.map((length, i) => getFaceLine(face, [19, b - 8 + i * 8, length])),
    slot: getFaceRoundedRect(face, [108, b - 8, 42, 16, 8]),
    knobAt: face(131, b - 6),
    led: project(face(163, b)),
  }
})
const dividers = [43.5, 80.5].map((b) => getFaceLine(face, [16, b, 151]))
const drawId = useId()
const buildLines = dividers.map((d, index) => ({ d, start: 0.077 + index * 0.008 }))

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
    view-box="-156 -101 312 196"
    :period="9000"
    :label="isEn ? 'Three Agent settings switches turn on in sequence and light their status indicators' : 'Agent 的三行功能开关依次拨到开启位置并点亮指示灯'"
  >
    <defs>
      <mask v-for="({ d, start }, index) in buildLines" :id="`${drawId}-${index}`" :key="index"
        maskUnits="userSpaceOnUse" x="-180" y="-155" width="360" height="275">
        <path v-track="drawLine(start)" class="build-mask" :d="d" fill="none" stroke="white" stroke-width="5"
          pathLength="1" stroke-dasharray="1 1" />
      </mask>
    </defs>
    <IsoSlab v-track="getDropStops(0.005, 0.06, 5)" :at="sheetAt" :size="sheetSize" :radius="11" :insets="[[8, 8, 168, 108, 7]]">
      <path v-for="(divider, index) in dividers" :key="divider" :mask="`url(#${drawId}-${index})`"
        data-build-line class="scene-wire scene-wire--lo" :d="divider" />
      <g v-for="(row, index) in rows" :key="row.b" v-track="getDropStops(0.055 + index * 0.009, 0.042, 7)">
        <path v-for="mark in row.marks" :key="mark" class="iso-row" :d="mark" />
        <path class="slot" :d="row.slot" />
        <g v-track="row.stops" :class="{ 'knob--ink': row.tone === 'edge' }">
          <IsoSlab :at="row.knobAt" :size="knobSize" :radius="6" :tone="row.tone" />
        </g>
        <ellipse class="iso-inset" :cx="row.led[0]" :cy="row.led[1]" rx="4.2" ry="2.8" />
        <ellipse
          v-track="getShowStops(row.flipAt + 0.085, 0.93)"
          class="scene-light"
          :cx="row.led[0]"
          :cy="row.led[1]"
          rx="2.5"
          ry="1.6"
        />
      </g>
    </IsoSlab>
  </SceneCanvas>
</template>

<style scoped>
.slot {
  fill: color-mix(in srgb, var(--ink) 7%, var(--scene-plate));
  stroke: var(--scene-mid);
}

.knob--ink :deep(.iso-silhouette) {
  fill: color-mix(in srgb, var(--ink) 22%, var(--scene-plate));
}

.build-mask {
  vector-effect: none;
}

@media (prefers-reduced-motion: reduce) {
  [data-build-line] { mask: none; }
}
</style>
