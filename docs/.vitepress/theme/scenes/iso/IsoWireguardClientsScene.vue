<script setup lang="ts">
import { computed, useId } from "vue"
import { useData } from "vitepress"
import IsoSlab from "../primitives/IsoSlab.vue"
import SceneCanvas from "../primitives/SceneCanvas.vue"
import { getFaceLine, getFaceRoundedRect, getIsoPrism, getIsoTranslate, getRoundedPolylinePath, project, type Vec3 } from "../primitives/iso"
import { easeInOut, getDropStops, getShowStops, vTrack, type SceneStop } from "../primitives/motion"

const { localeIndex } = useData()
const isEn = computed(() => localeIndex.value === "en")

const cardAt: Vec3 = [-58, 22, 0]
const cardSize: Vec3 = [84, 84, 5]
const cardFace = getIsoPrism("floor", cardAt, cardSize, 6).getFacePoint
const finderOrigins = [[0, 0], [14, 0], [0, 14]]
function qrModule(column: number, row: number, modules = 1) {
  const x = 10.5 + column * 3
  const y = 10.5 + row * 3
  const size = modules * 3
  const corners = [cardFace(x, y), cardFace(x + size, y), cardFace(x + size, y + size), cardFace(x, y + size)]
  return getRoundedPolylinePath(corners, 0) + "Z"
}
const finderSquares = finderOrigins.map(([x, y]) =>
  [qrModule(x, y, 7), qrModule(x + 1, y + 1, 5), qrModule(x + 2, y + 2, 3)].join(""),
)
const qrDots = Array.from({ length: 21 * 21 }, (_, index) => {
  const x = index % 21
  const y = Math.floor(index / 21)
  const isReserved = finderOrigins.some(([left, top]) => x >= left - 1 && x <= left + 7 && y >= top - 1 && y <= top + 7)
  const isInk = x === 6 || y === 6 ? (x + y) % 2 === 0 : (x * 13 + y * 7 + x * y * 3) % 17 < 8
  return !isReserved && isInk ? qrModule(x, y) : ""
}).join("")

const phoneAt: Vec3 = [35, -56, 0]
const phoneSize: Vec3 = [54, 96, 6]
const phoneSurface = getIsoPrism("wall-y", phoneAt, phoneSize, 9).getFacePoint
const phoneFace = (u: number, v: number) => phoneSurface(phoneSize[0] - u, phoneSize[1] - v)
const phoneInset = (x: number, y: number, w: number, h: number, r: number) =>
  getFaceRoundedRect(phoneFace, [x, y, w, h, r])
const brackets: [number, number][][] = [
  [[13, 31], [13, 23], [21, 23]], [[33, 23], [41, 23], [41, 31]],
  [[13, 47], [13, 55], [21, 55]], [[33, 55], [41, 55], [41, 47]],
]
const scanBrackets = brackets.map((points) =>
  getRoundedPolylinePath(points.map(([u, v]) => phoneFace(u, v)), 1),
)
const scanLine = getFaceLine(phoneFace, [11, 23, 32])
const scanStops: SceneStop[] = [
  [0.104, { opacity: 0, transform: "translateY(0px)" }],
  [0.13, { opacity: 1, transform: "translateY(0px)", easing: easeInOut }],
  [0.2, { opacity: 1, transform: "translateY(32px)" }],
  [0.226, { opacity: 0, transform: "translateY(32px)" }],
]
const toggleOff = getIsoTranslate([0, 16, 0])
const toggleStops: SceneStop[] = [
  [0.2, { transform: toggleOff }],
  [0.266, { transform: "translate(0px, 0px)" }],
  [0.93, { transform: "translate(0px, 0px)" }],
  [0.965, { transform: toggleOff }],
]
const endpointAt: Vec3 = [0, -12, 0]
const endpointSize: Vec3 = [25, 20, 8]
const endpointLight = project([13, -2, 8])
const arcStart = project([41, -11, 2])
const arc = `M${arcStart.join(" ")}C48 45 17 40 ${endpointLight.join(" ")}`
const arcMaskId = useId()
const arcStops: SceneStop[] = [
  [0.26, { opacity: 0, strokeDasharray: "none" }],
  [0.286, { opacity: 1, strokeDasharray: "none" }],
  [0.93, { opacity: 1, strokeDasharray: "none" }],
  [0.96, { opacity: 0, strokeDasharray: "none" }],
]
const arcDrawStops: SceneStop[] = [
  [0.286, { strokeDashoffset: 1, easing: easeInOut }],
  [0.351, { strokeDashoffset: 0 }],
]
</script>

<template>
  <SceneCanvas view-box="-162 -124 324 212" :period="9000"
    :label="isEn ? 'A phone scans a WireGuard configuration card and switches on its tunnel' : '手机扫描 WireGuard 配置卡并开启隧道'">
    <defs>
      <mask :id="arcMaskId" maskUnits="userSpaceOnUse" x="-80" y="-80" width="160" height="160">
        <path v-track="arcDrawStops" class="arc-mask" :d="arc" fill="none" stroke="white" stroke-width="5"
          pathLength="1" stroke-dasharray="1 1" />
      </mask>
    </defs>
    <IsoSlab v-track="getDropStops(0.005, 0.065, 4)" :at="cardAt" :size="cardSize" :radius="6" :insets="[[5, 5, 74, 74, 3]]">
      <path v-for="(finder, index) in finderSquares" :key="finder"
        v-track="getDropStops(0.061 + index * 0.008, 0.03, 5)" class="qr-ink" :d="finder" fill-rule="evenodd" />
      <path v-track="getDropStops(0.085, 0.03, 5)" class="qr-ink" :d="qrDots" />
    </IsoSlab>
    <IsoSlab v-track="getDropStops(0.059, 0.054, 4)" :at="phoneAt" :size="phoneSize" plane="wall-y" :radius="9">
      <path class="iso-inset" :d="phoneInset(5, 13, 44, 76, 5)" />
      <path class="iso-row" :d="getFaceLine(phoneFace, [22, 7, 10])" />
      <path v-for="bracket in scanBrackets" :key="bracket" class="scene-wire scene-wire--mid" :d="bracket" />
      <path v-track="scanStops" class="iso-row iso-row--hi scan" :d="scanLine" />
      <path class="iso-inset" :d="phoneInset(12, 64, 30, 15, 4)" />
      <path class="iso-inset" :d="phoneInset(15, 67, 24, 9, 4.5)" />
      <path v-track="getShowStops(0.266, 0.93, 0.027)" class="toggle-on" :d="phoneInset(15, 67, 24, 9, 4.5)" />
      <path v-track="toggleStops" class="toggle-thumb" :d="phoneInset(31, 68, 7, 7, 3.5)" />
    </IsoSlab>
    <path v-track="arcStops" class="scene-wire scene-wire--hi arc" :d="arc" :mask="`url(#${arcMaskId})`" pathLength="1" />
    <IsoSlab v-track="getDropStops(0.068, 0.046, 12)" :at="endpointAt" :size="endpointSize" :radius="4" :insets="[[5, 4, 15, 12, 3]]">
      <circle v-track="getShowStops(0.378, 0.93, 0.027)" class="scene-light" :cx="endpointLight[0]" :cy="endpointLight[1]" r="2" />
    </IsoSlab>
  </SceneCanvas>
</template>

<style scoped>
.qr-ink {
  fill: var(--ink);
}

.scan {
  opacity: 0.55;
}

.toggle-on {
  fill: color-mix(in srgb, var(--scene-hi) 20%, var(--scene-plate));
  stroke: var(--scene-hi);
}

.toggle-thumb {
  fill: var(--scene-plate);
  stroke: var(--scene-mid);
}

.arc {
  stroke-width: 1.5;
  stroke-dasharray: 1;
}

.arc-mask {
  vector-effect: none;
}

@media (prefers-reduced-motion: reduce) {
  .arc { mask: none; }
}
</style>
