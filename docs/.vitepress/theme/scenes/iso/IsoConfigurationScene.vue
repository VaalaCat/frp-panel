<script setup lang="ts">
import { computed, useId } from "vue"
import { useData } from "vitepress"
import IsoSlab from "../primitives/IsoSlab.vue"
import SceneCanvas from "../primitives/SceneCanvas.vue"
import { getIsoPrism, getRoundedPolylinePath, type Vec2, type Vec3 } from "../primitives/iso"
import { easeInOut, getDropStops, getShowStops, vTrack, type SceneStop } from "../primitives/motion"

const { localeIndex } = useData()
const isEn = computed(() => localeIndex.value === "en")

const size: Vec3 = [124, 76, 6]
const artwork: Vec2[][][] = [
  [
    ...[54, 62, 70].map((b): Vec2[] => [[81, b], [111, b]]),
    ...[81, 91, 101, 111].map((a): Vec2[] => [[a, 54], [a, 70]]),
  ],
  [
    [[94, 70], [88, 70], [88, 65], [83, 62], [88, 59], [88, 54], [94, 54]],
    [[101, 70], [107, 70], [107, 65], [112, 62], [107, 59], [107, 54], [101, 54]],
  ],
  [56, 67].flatMap((b): Vec2[][] => [
    [[80, b], [91, b]],
    [[96, b - 2], [101, b - 2]],
    [[96, b + 2], [101, b + 2]],
    [[106, b], [114, b]],
  ]),
  [
    [[81, 68], [88, 62], [81, 56]],
    [[94, 62], [100, 62]],
    [[104, 62], [111, 62]],
    [[115, 62], [118, 62]],
  ],
]

const layers = artwork.map((marks, index) => {
  const at: Vec3 = [-60, -4, index * 26]
  const face = getIsoPrism("floor", at, size, 7).getFacePoint
  const stacked = `translateY(${index * 19}px)`
  const raised = "translateY(0px)"
  const stops: SceneStop[] = [
    [0.122, { transform: stacked }],
    [0.198, { transform: raised }],
    [0.93, { transform: raised }],
    [0.98, { transform: stacked }],
  ]
  return {
    at,
    stops,
    isTop: index === 3,
    marks: marks.map((mark) => getRoundedPolylinePath(mark.map(([a, b]) => face(a, b)), 1)),
  }
})
const ticks = [-52, -26, 0, 26]
const drawId = useId()
const buildLines = [{ d: "M83 -60V34", start: 0.077 }, ...ticks.map((y, index) => ({ d: `M72 ${y}H94`, start: 0.08 + index * 0.003 }))]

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
    view-box="-156 -135 312 217"
    :period="9000"
    :label="isEn ? 'CLI flags, environment variables, JSON settings and defaults separate into four layers in priority order' : 'CLI 参数、环境变量、JSON 配置与默认值按优先级展开为四层'"
  >
    <defs>
      <mask v-for="({ d, start }, index) in buildLines" :id="`${drawId}-${index}`" :key="index"
        maskUnits="userSpaceOnUse" x="-180" y="-155" width="360" height="275">
        <path v-track="drawLine(start)" class="build-mask" :d="d" fill="none" stroke="white" stroke-width="5"
          pathLength="1" stroke-dasharray="1 1" />
      </mask>
    </defs>
    <path :mask="`url(#${drawId}-0)`" data-build-line class="scene-wire scene-wire--hi" d="M83 -60V34" opacity=".35" />
    <g v-for="(y, index) in ticks" :key="y">
      <path :mask="`url(#${drawId}-${index + 1})`" data-build-line class="scene-wire scene-wire--lo" :d="`M72 ${y}H94`" />
      <g v-track="getShowStops(0.227 + index * 0.022, 0.93, 0.027)">
        <path class="scene-wire scene-wire--hi" :d="`M77 ${y}H91`" />
        <circle class="scene-light" cx="83" :cy="y" r="2.8" />
      </g>
    </g>
    <g v-for="(layer, index) in layers" :key="index" v-track="getDropStops(0.005 + index * 0.009, 0.062, 13)">
      <g v-track="layer.stops">
        <IsoSlab :at="layer.at" :size="size" :radius="7" :tone="layer.isTop ? 'hi' : 'edge'">
          <path v-for="mark in layer.marks" :key="mark" class="etching" :class="{ 'etching--active': layer.isTop }" :d="mark" />
        </IsoSlab>
      </g>
    </g>
  </SceneCanvas>
</template>

<style scoped>
.etching {
  fill: none;
  stroke: var(--scene-mid);
  stroke-width: 1.4;
  stroke-linecap: round;
  stroke-linejoin: round;
}

.etching--active {
  stroke: var(--scene-hi);
}

.build-mask {
  vector-effect: none;
}

@media (prefers-reduced-motion: reduce) {
  [data-build-line] { mask: none; }
}
</style>
