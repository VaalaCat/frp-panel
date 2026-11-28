<script setup lang="ts">
import { computed } from "vue"
import { useData } from "vitepress"
import IsoSlab from "../primitives/IsoSlab.vue"
import SceneCanvas from "../primitives/SceneCanvas.vue"
import { getFaceLine, getFaceRoundedRect, getIsoPrism, getRoundedPolylinePath, type Vec3 } from "../primitives/iso"
import { getDropStops, getRiseStops, getShowStops, vTrack, type SceneStop } from "../primitives/motion"

const { localeIndex } = useData()
const isEn = computed(() => localeIndex.value === "en")

const screenAt: Vec3 = [-78, 4, 6]
const screenSize: Vec3 = [156, 82, 6]
const face = getIsoPrism("wall-x", screenAt, screenSize, 8).getFacePoint
const prompt = getRoundedPolylinePath([face(18, 61), face(24, 57), face(18, 53)], 1)
const command = [[31, 57, 35], [71, 57, 12], [88, 57, 19]].map(([a, b, length]) => getFaceLine(face, [a, b, length]))
const typingAt = 0.11
const outputs = [
  { at: 0.24, marks: [[24, 42, 16], [46, 42, 54], [105, 42, 16]] },
  { at: 0.265, marks: [[24, 30, 16], [46, 30, 40], [91, 30, 12]] },
].map(({ at, marks }) => ({
  at,
  paths: marks.map(([a, b, length]) => getFaceLine(face, [a, b, length])),
}))
const cursor = getFaceRoundedRect(face, [18, 14, 7, 9, 1])
const blink: SceneStop[] = [0, 0.195, 0.225, 0.255, 0.285, 0.315, 0.345, 0.375].map(
  (at, index) => [typingAt + at, { opacity: index % 2, easing: "steps(1, end)" }],
)

const keyboardAt: Vec3 = [-66, 19, 0]
const keyboardSize: Vec3 = [132, 44, 6]
const presses = [14, 7, 18, 24, 30]
const keys = [
  ...[6, 15, 24].flatMap((b) => Array.from({ length: 10 }, (_, column) => [10 + column * 11.3, b, 9])),
  [10, 33, 13],
  [29, 33, 12],
  [46, 33, 52],
  [103, 33, 18],
].map(([a, b, width], index) => {
  const press = presses.indexOf(index)
  const at = typingAt + press * 0.024
  const stops: SceneStop[] = press < 0 ? [] : [
    [at, { transform: "translateY(0px)" }],
    [at + 0.01, { transform: "translateY(2.5px)" }],
    [at + 0.024, { transform: "translateY(0px)" }],
  ]
  return {
    at: [keyboardAt[0] + a, keyboardAt[1] + b, keyboardSize[2]] as Vec3,
    size: [width, 6, 3] as Vec3,
    stops,
  }
})
</script>

<template>
  <SceneCanvas
    view-box="-162 -145 280 228"
    :period="9000"
    :label="isEn ? 'Keys press on the mechanical keyboard while a terminal prints the command and two lines of output' : '机械键盘的键帽依次按下，终端显示命令和两行输出'"
  >
    <IsoSlab v-track="getDropStops(0.005, 0.061, 5)" :at="screenAt" :size="screenSize" plane="wall-x" :radius="8" :insets="[[7, 7, 142, 68, 5]]">
      <g v-track="getShowStops(typingAt + 0.177, 0.93, 0.027)">
        <path class="iso-row iso-row--hi" :d="prompt" />
        <path v-for="segment in command" :key="segment" class="iso-row" :d="segment" />
      </g>
      <g v-for="row in outputs" :key="row.at" v-track="getRiseStops(typingAt + row.at, 0.93, 2, 0.027)">
        <path v-for="segment in row.paths" :key="segment" class="iso-row" :d="segment" />
      </g>
      <path v-track="blink" class="scene-light" :d="cursor" />
    </IsoSlab>

    <IsoSlab v-track="getDropStops(0.055, 0.05, 12)" :at="keyboardAt" :size="keyboardSize" :radius="7" :insets="[[5, 3, 122, 39, 5]]">
      <g v-for="(key, index) in keys" :key="index" v-track="getDropStops(0.063 + Math.floor(index / 10) * 0.008, 0.032, 6)">
        <IsoSlab v-track="key.stops" :at="key.at" :size="key.size" :radius="1.8" />
      </g>
    </IsoSlab>
  </SceneCanvas>
</template>
