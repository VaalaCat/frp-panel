<script setup lang="ts">
// IsoPort：印在面中心的小圆角方形插座，中心有一个插头点，线缆端点落在插头点上；
// litAt 起变为信号蓝，ghost 是灰色虚线。要先于线缆绘制，线盖在插座之上。
import { computed } from "vue"
import { getIsoFaceTransform, project, type IsoPlane, type Vec3 } from "./iso"
import { vTrack, type SceneStop } from "./motion"

const props = defineProps<{ at: Vec3; plane: IsoPlane; litAt?: number; ghost?: boolean }>()
const transform = computed(() => getIsoFaceTransform(props.at, props.plane))
const center = computed(() => project(props.at))
const socketStops = computed<SceneStop[]>(() => props.litAt === undefined ? [] : [
  [props.litAt, { fill: "var(--scene-plate)" }],
  [props.litAt + 0.03, { fill: "color-mix(in srgb, var(--scene-hi) 40%, var(--scene-plate))" }],
])
const plugStops = computed<SceneStop[]>(() => props.litAt === undefined ? [] : [
  [props.litAt, { fill: "var(--scene-edge)" }],
  [props.litAt + 0.03, { fill: "var(--scene-hi)" }],
])
</script>

<template>
  <g :class="{ 'scene-port--lit': litAt !== undefined, 'scene-port--ghost': ghost }">
    <rect v-track="socketStops" class="scene-port" :transform="transform" x="-3" y="-2.5" width="6" height="5" rx="1.5" />
    <circle v-track="plugStops" class="scene-port-plug" :cx="center[0]" :cy="center[1]" r="1.5" />
  </g>
</template>
