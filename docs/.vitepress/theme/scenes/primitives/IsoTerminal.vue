<script lang="ts">
import { getIsoFaceCenter, getIsoFaceTransform, windowContentPadding, windowSlab, type IsoFace, type Vec3 } from "./iso"

export const terminalSize: Vec3 = [windowSlab.size[0], 96, windowSlab.size[2]]

// 取终端窗口指定面的中心。
export function getTerminalFaceCenter(at: Vec3, face: IsoFace): Vec3 {
  return getIsoFaceCenter(at, terminalSize, face)
}
</script>

<script setup lang="ts">
import { computed } from "vue"
import IsoSlab from "./IsoSlab.vue"
import { easeInOut, vTrack, type SceneStop } from "./motion"

const props = withDefaults(defineProps<{
  at: Vec3
  command: string
  output?: string[]
  outputAt?: number
}>(), { output: () => [], outputAt: 0.82 })

const prompt = computed(() => `$ ${props.command}`)
const insetWidth = terminalSize[0] - 16
const contentWidth = insetWidth - 2 * windowContentPadding
const left = -insetWidth / 2 + windowContentPadding
// 窗口栏占顶面前 32 个单位，内衬与栏底之间留 8 个单位。
const insetTop = 32 + 8 - terminalSize[1] / 2
const insetBottom = terminalSize[1] / 2 - 4
const fontSize = computed(() => {
  const columns = Math.max(...[prompt.value, ...props.output].map(line => line.replace(/[^\x00-\x7f]/gu, "MM").length))
  const widthLimit = contentWidth * 0.9 / (columns * 0.6)
  const heightLimit = (insetBottom - insetTop - 2 * windowContentPadding) / ((props.output.length + 1) * 1.6)
  return Math.min(10, widthLimit, heightLimit)
})
const lineHeight = computed(() => fontSize.value * 1.6)
const firstY = computed(() => insetTop + windowContentPadding + lineHeight.value / 2)
const top = computed(() => getIsoFaceTransform(getTerminalFaceCenter(props.at, "top"), "floor"))
const rows = computed(() => props.output.map((text, index) => {
  const step = Math.min(0.015, (1 - props.outputAt) / props.output.length)
  const start = props.outputAt + index * step
  const end = start + step
  return {
    text,
    y: firstY.value + (index + 1) * lineHeight.value,
    skeleton: [[start, { opacity: 1, easing: easeInOut }], [end, { opacity: 0 }]] as SceneStop[],
    reveal: [[start, { opacity: 0 }], [end, { opacity: 1 }]] as SceneStop[],
  }
}))
</script>

<template>
  <IsoSlab :at="at" v-bind="windowSlab" :size="terminalSize" class="iso-terminal">
    <g :transform="top" :font-size="fontSize" text-anchor="start" dominant-baseline="central">
      <rect class="terminal-inset" :x="-insetWidth / 2" :y="insetTop" :width="insetWidth" :height="insetBottom - insetTop" rx="5" />
      <text class="scene-face-text scene-label--ink" :x="left" :y="firstY">{{ prompt }}</text>
      <g v-for="(row, index) in rows" :key="index">
        <rect v-track="row.skeleton" class="terminal-skeleton" opacity="0"
          :x="left" :y="row.y - 2" :width="index % 2 ? 40 : 64" height="4" rx="2" />
        <text v-track="row.reveal" class="scene-face-text scene-label--hi" :x="left" :y="row.y">{{ row.text }}</text>
      </g>
    </g>
  </IsoSlab>
</template>

<style scoped>
.iso-terminal .scene-face-text {
  font-family: var(--font-code);
}

.terminal-inset {
  fill: var(--paper-sunken);
  stroke: var(--scene-lo);
  stroke-width: 1;
}

.terminal-skeleton {
  fill: color-mix(in srgb, var(--ink) 10%, transparent);
}
</style>
