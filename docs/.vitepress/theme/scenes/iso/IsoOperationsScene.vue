<script setup lang="ts">
import { computed, useId } from "vue"
import { useData } from "vitepress"
import IsoSlab from "../primitives/IsoSlab.vue"
import SceneCanvas from "../primitives/SceneCanvas.vue"
import { getFaceLine, getFaceRoundedRect, getIsoPrism, getIsoTranslate, getRoundedPolylinePath, type Vec3 } from "../primitives/iso"
import { easeInOut, getDropStops, getShowStops, vTrack, type SceneStop } from "../primitives/motion"

const { localeIndex } = useData()
const isEn = computed(() => localeIndex.value === "en")
const logClipID = `operations-log-${useId()}`

const windowAt: Vec3 = [-6, -96, -51]
const windowSize: Vec3 = [192, 108, 6]
const windowSurface = getIsoPrism("wall-y", windowAt, windowSize, 8).getFacePoint
const face = (u: number, v: number) => windowSurface(windowSize[0] - u, windowSize[1] - v)
const box = (u: number, v: number, w: number, h: number, r: number) => getFaceRoundedRect(face, [u, v, w, h, r])
const line = (u: number, v: number, length: number) => getFaceLine(face, [u, v, length])
const trace = (points: [number, number][]) => getRoundedPolylinePath(points.map(([u, v]) => face(u, v)), 0)

const command = line(45, 65, 9) + line(58, 65, 14) + line(77, 65, 3)
const workAt = 0.112
const typingSteps = [
  { at: 0, width: 0, cursor: 46 },
  { at: 0.028, width: 0.28, cursor: 57 },
  { at: 0.053, width: 0.72, cursor: 72 },
  { at: 0.078, width: 1, cursor: 83 },
]
const typingStops = typingSteps.map(({ at, width }): SceneStop =>
  [workAt + at, { transform: `scale(${width})`, easing: "steps(1, end)" }],
)
const cursorMoveStops = typingSteps.map(({ at, cursor }): SceneStop =>
  [workAt + at, { transform: getIsoTranslate([0, 83 - cursor, 0]), easing: "steps(1, end)" }],
)
const scrollSpan = 0.43
const scrollEnd = workAt + scrollSpan
const cursorStops: SceneStop[] = Array.from({ length: 17 }, (_, index) =>
  [workAt + index * scrollSpan / 17, { opacity: index % 2 ? 0 : 1, easing: "steps(1, end)" }],
)
const logPatterns = [[23, 33], [18, 25], [30, 14], [16, 37], [27, 22], [21, 29], [33, 17]]
const logRows = logPatterns.map(([first, second], index) => {
  const v = 34 + index * 10
  const stops: SceneStop[] = []
  for (let step = 0; step < logPatterns.length; step++) {
    const slot = (index - step + logPatterns.length) % logPatterns.length
    const start = workAt + step * scrollSpan / logPatterns.length
    const end = workAt + (step + 1) * scrollSpan / logPatterns.length
    const shift = (slot - index) * 10
    stops.push([start, { transform: `translateY(${shift}px)` }])
    stops.push([end - 0.045, { transform: `translateY(${shift}px)`, easing: "linear" }])
    stops.push([end - 0.001, { transform: `translateY(${shift - 10}px)`, easing: "steps(1, end)" }])
  }
  stops.push([scrollEnd, { transform: "translateY(0px)" }])
  return { v, stops, path: line(116, v, first) + line(121 + first, v, second) }
})
const latestStops: SceneStop[] = logPatterns.flatMap((_, index): SceneStop[] => {
  const start = workAt + index * scrollSpan / logPatterns.length
  const end = workAt + (index + 1) * scrollSpan / logPatterns.length
  return [
    [start, { opacity: 1 }],
    [end - 0.05, { opacity: 1 }],
    [end - 0.035, { opacity: 0 }],
    [end - 0.001, { opacity: 0 }],
  ]
})
latestStops.push([scrollEnd, { opacity: 1 }])
const drawId = useId()
const buildLines = [28, 92].map(y => ({ d: line(10, y, 80) + line(102, y, 80), start: 0.073 }))

// 从起点揭开连线。
function drawLine(start: number): SceneStop[] {
  return [
    [start, { strokeDashoffset: 1, easing: easeInOut }],
    [start + 0.065, { strokeDashoffset: 0 }],
  ]
}
</script>

<template>
  <SceneCanvas view-box="-156 -123 312 242" :period="10000"
    :label="isEn ? 'A split operations workbench shows an interactive terminal and scrolling logs' : '分屏运维工作台显示交互终端和实时滚动日志'">
    <defs>
      <mask v-for="({ d, start }, index) in buildLines" :id="`${drawId}-${index}`" :key="index"
        maskUnits="userSpaceOnUse" x="-180" y="-155" width="360" height="275">
        <path v-track="drawLine(start)" class="build-mask" :d="d" fill="none" stroke="white" stroke-width="5"
          pathLength="1" stroke-dasharray="1 1" />
      </mask>
    </defs>
    <defs>
      <clipPath :id="logClipID">
        <path :d="box(103, 29, 79, 61, 0)" />
      </clipPath>
    </defs>
    <IsoSlab v-track="getDropStops(0.005, 0.057, 2)" :at="windowAt" :size="windowSize" plane="wall-y" :radius="8" has-corner-edge>
      <path v-for="u in [11, 18, 25]" :key="u" v-track="getDropStops(0.052, 0.028, 2)" class="iso-inset" :d="box(u, 6, 4, 4, 2)" />
      <path v-track="getDropStops(0.06, 0.032, 6)" class="iso-inset" :d="box(6, 16, 88, 86, 5)" />
      <path v-track="getDropStops(0.068, 0.032, 6)" class="iso-inset" :d="box(98, 16, 88, 86, 5)" />
      <path v-track="getDropStops(0.077, 0.033, 5)" class="iso-row" :d="line(13, 23, 19) + line(106, 23, 19)" />
      <path :mask="`url(#${drawId}-0)`" data-build-line class="scene-wire scene-wire--lo" :d="buildLines[0].d" />
      <g v-track="getDropStops(0.079, 0.031, 5)">
        <path class="scene-wire scene-wire--mid" :d="trace([[14, 38], [17, 41], [14, 44]])" />
        <path class="iso-row" :d="line(22, 41, 44) + line(22, 51, 29)" />
        <path class="scene-wire scene-wire--hi" :d="trace([[14, 62], [17, 65], [14, 68]])" />
        <path class="scene-wire scene-wire--mid" :d="trace([[22, 68], [25, 62], [25, 67], [31, 67], [34, 62]]) + line(36, 65, 5)" />
      </g>
      <path v-track="typingStops" class="iso-row iso-row--hi typed" :d="command" />
      <g v-track="getShowStops(workAt, 0.96, 0.025)">
        <g v-track="cursorMoveStops">
          <path v-track="cursorStops" class="scene-light" :d="box(83, 62, 4, 6, 0.5)" />
        </g>
      </g>
      <path v-track="getShowStops(workAt + 0.108, 0.93, 0.025)" class="iso-row" :d="line(22, 76, 42) + line(22, 85, 35)" />
      <path :mask="`url(#${drawId}-1)`" data-build-line class="scene-wire scene-wire--lo" :d="buildLines[1].d" />
      <path v-track="getDropStops(0.085, 0.032, 5)" class="iso-row" :d="line(14, 97, 18) + line(69, 97, 15) + line(106, 97, 26)" />
      <g v-track="getDropStops(0.087, 0.034, 5)" :clip-path="`url(#${logClipID})`">
        <g v-for="row in logRows" :key="row.v" v-track="row.stops">
          <path class="iso-inset" :d="box(107, row.v - 1.5, 3, 3, 1.5)" />
          <path class="iso-row" :d="row.path" />
        </g>
        <path v-track="latestStops" class="scene-light" :d="box(106.5, 82, 4, 4, 2)" />
      </g>
    </IsoSlab>
  </SceneCanvas>
</template>

<style scoped>
.typed {
  transform-box: fill-box;
  transform-origin: left bottom;
}

.build-mask {
  vector-effect: none;
}

@media (prefers-reduced-motion: reduce) {
  [data-build-line] { mask: none; }
}
</style>
