<script lang="ts">
import { slabThickness, type Vec3 } from "./iso"

export const zoneDepth = 160
</script>

<script setup lang="ts">
// IsoZone：带名字的区域底板，名字印在顶面前沿。
import { computed } from "vue"
import IsoFaceText from "./IsoFaceText.vue"
import IsoSlab from "./IsoSlab.vue"

const props = withDefaults(defineProps<{ at: Vec3; width: number; depth?: number; label: string; tone: "public" | "private" | "visitor" }>(), { depth: zoneDepth })
const size = computed<Vec3>(() => [props.width, props.depth, slabThickness])
</script>

<template>
  <g class="iso-zone" :class="`iso-zone--${tone}`">
    <IsoSlab :at="at" :size="size" :radius="8" />
    <IsoFaceText :at="at" :size="size" :text="label" :font-size="9" :v="depth / 2 - 14" tone="muted" />
  </g>
</template>
