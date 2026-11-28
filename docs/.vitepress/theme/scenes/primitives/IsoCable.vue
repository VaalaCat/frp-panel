<script lang="ts">
import { getRoundedPolylinePath, type Vec3 } from "./iso"
import { easeInOut, getPathTravelStops, type SceneStop } from "./motion"

// 让配置包沿线缆的圆角路径前进。
export function getCablePacketStops(points: Vec3[], start: number, span: number): SceneStop[] {
  return getPathTravelStops(start, span, getRoundedPolylinePath(points))
}
</script>

<script setup lang="ts">
// IsoCable：沿世界坐标折线走的线缆或隧道，拐角自动倒圆。
import { computed, useId } from "vue"
import { project } from "./iso"
import { vTrack } from "./motion"

defineOptions({ inheritAttrs: false })
const props = withDefaults(defineProps<{
  points: Vec3[]
  tone?: "lo" | "mid" | "hi" | "ghost"
  radius?: number
  drawAt?: number
  drawSpan?: number
}>(), { tone: "mid", radius: 8, drawSpan: 0.1 })

const path = computed(() => getRoundedPolylinePath(props.points, props.radius))
const maskId = useId()
const maskBounds = computed(() => {
  const points = props.points.map(project)
  const xs = points.map(([x]) => x)
  const ys = points.map(([, y]) => y)
  const x = Math.min(...xs) - 6
  const y = Math.min(...ys) - 6
  return { x, y, width: Math.max(...xs) + 6 - x, height: Math.max(...ys) + 6 - y }
})
</script>

<template>
  <path v-if="drawAt === undefined" v-bind="$attrs" class="scene-wire" :class="`scene-wire--${tone}`" :d="path" />
  <g v-else v-track="[[drawAt, { opacity: 0 }], [drawAt + drawSpan * 0.05, { opacity: 1 }]]">
    <defs>
      <mask :id="maskId" maskUnits="userSpaceOnUse" v-bind="maskBounds">
        <path :d="path" fill="none" stroke="white" stroke-width="10" pathLength="1"
          stroke-dasharray="1 1" stroke-dashoffset="0"
          v-track="[[drawAt, { strokeDashoffset: 1, easing: easeInOut }], [drawAt + drawSpan, { strokeDashoffset: 0 }]]" />
      </mask>
    </defs>
    <path v-bind="$attrs" class="scene-wire" :class="`scene-wire--${tone}`" :d="path" :mask="`url(#${maskId})`" />
  </g>
</template>

<style scoped>
/* 遮罩的笔划与路径一同缩放，使归一化的虚线长度始终覆盖整条线。 */
mask path { vector-effect: none; }

@media (prefers-reduced-motion: reduce) {
  .scene-wire[mask] { mask: none; }
}
</style>
