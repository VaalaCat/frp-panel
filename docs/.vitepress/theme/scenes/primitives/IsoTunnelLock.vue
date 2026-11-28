<script setup lang="ts">
import { computed } from "vue"
import IsoCable from "./IsoCable.vue"
import IsoSlab from "./IsoSlab.vue"
import { getIsoFaceCenter, getIsoFaceTransform, project, slabThickness, type Vec3 } from "./iso"
import { vTrack, type SceneStop } from "./motion"

const props = defineProps<{ from: Vec3; to: Vec3; readyAt: number; trafficAt: number }>()

const points = computed(() => [props.from, props.to])
const plugs = computed(() => points.value.map(project))
const lockSize: Vec3 = [16, 16, slabThickness]
const lockAt = computed<Vec3>(() => [
  (props.from[0] + props.to[0] - lockSize[0]) / 2,
  (props.from[1] + props.to[1] - lockSize[1]) / 2,
  props.from[2] - slabThickness / 2,
])
const lockTop = computed(() => getIsoFaceTransform(getIsoFaceCenter(lockAt.value, lockSize, "top"), "floor"))
const lockStops = computed<SceneStop[]>(() => [
  [props.readyAt, { color: "var(--ink-muted)", opacity: 0.45 }],
  [props.readyAt + 0.035, { color: "var(--scene-hi)", opacity: 1 }],
])
const trafficStops = computed<SceneStop[]>(() => [
  [props.trafficAt, { stroke: "var(--scene-lo)" }],
  [props.trafficAt + 0.03, { stroke: "var(--scene-hi)" }],
])
const plugStops = computed<SceneStop[]>(() => [
  [props.readyAt, { fill: "var(--scene-edge)" }],
  [props.readyAt + 0.03, { fill: "var(--scene-hi)" }],
])
</script>

<template>
  <g>
    <IsoCable v-track="trafficStops" :points="points" tone="hi" class="tunnel-lock-cable" />
    <circle v-for="([x, y], index) in plugs" :key="index" v-track="plugStops"
      class="tunnel-lock-plug" :cx="x" :cy="y" r="1.5" />
    <IsoSlab :at="lockAt" :size="lockSize" :radius="4">
      <g v-track="lockStops" :transform="lockTop" class="tunnel-lock-mark">
        <path d="M-2.5 -0.5V-2.5a2.5 2.5 0 0 1 5 0v2" />
        <rect x="-4.5" y="-0.5" width="9" height="5.5" rx="1.5" />
        <path d="M0 1.5v1.5" />
      </g>
    </IsoSlab>
  </g>
</template>

<style scoped>
.tunnel-lock-cable {
  stroke-width: 3;
  stroke-linecap: butt;
}

.tunnel-lock-plug {
  fill: var(--scene-hi);
  stroke: var(--scene-plate);
  stroke-width: 0.65;
}

.tunnel-lock-mark {
  color: var(--scene-hi);
  fill: none;
  stroke: currentColor;
  stroke-width: 1.5;
  stroke-linecap: round;
  stroke-linejoin: round;
}
</style>
