<script setup lang="ts">
// IsoSlab：等轴测圆角棱柱，场景里的机器、网关、板卡、按键、卡片和竖立屏幕都用它。
import { computed } from "vue"
import { getFaceLine, getFaceRoundedRect, getIsoPrism, type IsoPlane, type Vec3 } from "./iso"

const props = withDefaults(
  defineProps<{
    at: Vec3
    size: Vec3
    plane?: IsoPlane
    radius?: number
    tone?: "edge" | "hi" | "ghost"
    insets?: [number, number, number, number, number][]
    rows?: [number, number, number][]
    rowTone?: "lo" | "hi"
    hasCornerEdge?: boolean
  }>(),
  { plane: "floor", radius: 6, tone: "edge", insets: () => [], rows: () => [], rowTone: "lo", hasCornerEdge: false },
)

const prism = computed(() => getIsoPrism(props.plane, props.at, props.size, props.radius))
const insetPaths = computed(() => props.insets.map((inset) => getFaceRoundedRect(prism.value.getFacePoint, inset)))
const rowPaths = computed(() => props.rows.map((row) => getFaceLine(prism.value.getFacePoint, row)))
</script>

<template>
  <g class="iso-slab" :class="`iso-slab--${tone}`">
    <path class="iso-silhouette" :d="prism.silhouette" />
    <path class="iso-rim" :d="prism.rim" />
    <path v-if="hasCornerEdge" class="iso-corner" :d="prism.cornerEdge" />
    <path v-for="(inset, index) in insetPaths" :key="`inset-${index}`" class="iso-inset" :d="inset" />
    <path v-for="(row, index) in rowPaths" :key="`row-${index}`" class="iso-row" :class="`iso-row--${rowTone}`" :d="row" />
    <slot />
  </g>
</template>
