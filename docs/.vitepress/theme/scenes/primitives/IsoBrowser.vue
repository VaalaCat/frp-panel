<script lang="ts">
import { getIsoFaceCenter, windowContentPadding, windowSlab, type IsoFace, type Vec3 } from "./iso"

export const browserSize = windowSlab.size

// 取浏览器窗口指定面的中心。
export function getBrowserFaceCenter(at: Vec3, face: IsoFace): Vec3 {
  return getIsoFaceCenter(at, browserSize, face)
}
</script>

<script setup lang="ts">
// IsoBrowser：平放的浏览器窗口。顶面是窗口栏（三个圆点和地址栏）和一张网页：
// 导航与标题、图片、正文、按钮按顺序从 loadAt 起依次出现，出现前显示浅灰骨架。
import { getFaceLine, getFaceRoundedRect, getIsoPrism, getRoundedPolylinePath } from "./iso"
import IsoFaceText from "./IsoFaceText.vue"
import IsoSlab from "./IsoSlab.vue"
import { getShowStops, vTrack } from "./motion"

const props = withDefaults(defineProps<{ at: Vec3; address: string; loadAt?: number }>(), { loadAt: 0.82 })
const face = getIsoPrism("floor", props.at, browserSize, windowSlab.radius).getFacePoint
const box = (a: number, b: number, w: number, h: number, r: number) => getFaceRoundedRect(face, [a, b, w, h, r])
const line = (a: number, b: number, length: number) => getFaceLine(face, [a, b, length])
const poly = (points: [number, number][]) => getRoundedPolylinePath(points.map(([a, b]) => face(a, b)), 2)

// kind：line 正文线条，block 实心色块，frame 描边框，detail 图片里的简笔画。
type Piece = { d: string; kind: "line" | "block" | "frame" | "detail" }
const sections: Piece[][] = [
  [
    { d: box(16, 38, 144, 10, 3), kind: "frame" },
    { d: box(20, 40, 8, 6, 2), kind: "block" },
    ...[112, 126, 140].map(a => ({ d: line(a, 43, 8), kind: "line" as const })),
    { d: box(16, 52, 72, 7, 3.5), kind: "block" },
    { d: line(16, 63, 48), kind: "line" },
  ],
  [
    { d: box(16, 68, 64, 34, 4), kind: "frame" },
    { d: box(22, 74, 7, 7, 3.5), kind: "block" },
    { d: poly([[20, 98], [36, 84], [46, 92], [58, 80], [76, 98]]), kind: "detail" },
  ],
  [72, 80, 88].map((b, index) => ({ d: line(92, b, [64, 56, 64][index]), kind: "line" as const })),
  [{ d: box(92, 94, 36, 8, 4), kind: "block" }],
]
const skeleton = sections.flat().filter(piece => piece.kind !== "detail")
</script>

<template>
  <IsoSlab :at="at" v-bind="windowSlab">
    <path class="iso-inset" :d="box(52, 6, 108, 28, 6)" />
    <IsoFaceText :at="at" :size="browserSize" :text="address" :font-size="8" text-anchor="start" :u="52 + windowContentPadding - browserSize[0] / 2" :v="-44" />
    <slot>
      <path v-for="(piece, index) in skeleton" :key="index" class="browser-skeleton" :class="`browser-skeleton--${piece.kind}`" :d="piece.d" />
      <g v-for="(section, index) in sections" :key="index" v-track="getShowStops(loadAt + index * 0.015, 1, 0.016)">
        <path v-for="(piece, pieceIndex) in section" :key="pieceIndex" :class="`browser-${piece.kind}`" :d="piece.d" />
      </g>
    </slot>
  </IsoSlab>
</template>

<style scoped>
.browser-line {
  fill: none;
  stroke: var(--scene-lo);
  stroke-width: 2;
  stroke-linecap: round;
}

.browser-block {
  fill: color-mix(in srgb, var(--scene-hi) 75%, var(--scene-plate));
  stroke: none;
}

.browser-frame,
.browser-detail {
  fill: none;
  stroke: var(--scene-mid);
  stroke-width: 1;
  stroke-linejoin: round;
}

.browser-skeleton {
  fill: var(--paper-sunken);
  stroke: none;
}

.browser-skeleton--line {
  fill: none;
  stroke: color-mix(in srgb, var(--ink) 10%, transparent);
  stroke-width: 2;
  stroke-linecap: round;
}

.browser-skeleton--frame {
  stroke: color-mix(in srgb, var(--ink) 12%, transparent);
  stroke-width: 1;
}
</style>
