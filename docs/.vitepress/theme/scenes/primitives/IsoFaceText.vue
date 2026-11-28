<script setup lang="ts">
// IsoFaceText：把文字印在物体顶面上，随顶面倾斜；u、v 是相对顶面中心的面内偏移（向右、向下）。
import { computed } from "vue"
import { getIsoFaceCenter, getIsoFaceTransform, type Vec3 } from "./iso"

const props = withDefaults(defineProps<{
  at: Vec3
  size: Vec3
  text: string
  fontSize: number
  u?: number
  v?: number
  tone?: "muted" | "ink" | "hi"
}>(), { u: 0, v: 0, tone: "ink" })

const transform = computed(() => getIsoFaceTransform(getIsoFaceCenter(props.at, props.size, "top"), "floor", props.u, props.v))
</script>

<template>
  <text :transform="transform" :font-size="fontSize" text-anchor="middle" dominant-baseline="central"
    class="scene-face-text" :class="`scene-label--${tone}`">{{ text }}</text>
</template>
