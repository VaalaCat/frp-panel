<script lang="ts">
import { getIsoFaceCenter, slabThickness, type IsoFace, type Vec3 } from "./iso"

export const consoleSize: Vec3 = [208, 96, slabThickness]

// 取控制台主机指定面的中心。
export function getConsoleFaceCenter(at: Vec3, face: IsoFace): Vec3 {
  return getIsoFaceCenter(at, consoleSize, face)
}
</script>

<script setup lang="ts">
// IsoConsole：控制台主机，标题和印着配置的卡片都在顶面；dimAt 起盖上一层纸色薄膜表示变暗。
import { computed } from "vue"
import IsoFaceText from "./IsoFaceText.vue"
import IsoSlab from "./IsoSlab.vue"
import { getIsoPrism } from "./iso"
import { vTrack } from "./motion"

const props = defineProps<{ at: Vec3; title: string; config: string; dimAt: number }>()
const veil = computed(() => getIsoPrism("floor", props.at, consoleSize, 8).silhouette)
</script>

<template>
  <IsoSlab :at="at" :size="consoleSize" :radius="8" has-corner-edge class="scene-console" :insets="[[52, 38, 104, 20, 6]]">
    <IsoFaceText :at="at" :size="consoleSize" :text="title" :font-size="9" :v="-20" />
    <IsoFaceText :at="at" :size="consoleSize" :text="config" :font-size="8" :v="0" tone="hi" />
    <path v-track="[[dimAt, { opacity: 0 }], [dimAt + 0.06, { opacity: 0.55 }]]" class="scene-veil" :d="veil" opacity=".55" />
  </IsoSlab>
</template>
