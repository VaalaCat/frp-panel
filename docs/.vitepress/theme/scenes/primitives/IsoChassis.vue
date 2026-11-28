<script lang="ts">
import { getIsoFaceCenter, slabThickness, type IsoFace, type Vec3 } from "./iso"

export const chassisSize: Vec3 = [96, 96, slabThickness]

// 取机箱指定面的中心。
export function getChassisFaceCenter(at: Vec3, face: IsoFace, depth = chassisSize[1]): Vec3 {
  return getIsoFaceCenter(at, [chassisSize[0], depth, chassisSize[2]], face)
}
</script>

<script setup lang="ts">
// IsoChassis：节点（kind=node）和用户服务（kind=service）共用的扁机箱，角色名和说明居中印在顶面；不传说明时角色名单行居中。
// node 顶面一角有状态灯，readyAt 收到配置后亮起、文字由灰变蓝；service 是灰色虚线，没有状态灯。
import { computed } from "vue"
import IsoFaceText from "./IsoFaceText.vue"
import IsoSlab from "./IsoSlab.vue"
import { project } from "./iso"
import { getLightStops, vTrack, type SceneStop } from "./motion"

const props = withDefaults(defineProps<{
  at: Vec3
  kind: "node" | "service"
  role: string
  detail?: string
  readyAt?: number
  depth?: number
}>(), { depth: chassisSize[1] })
const size = computed<Vec3>(() => [chassisSize[0], props.depth, chassisSize[2]])
const light = computed(() => project([props.at[0] + 12, props.at[1] + 12, props.at[2] + chassisSize[2]]))
const lightStops = computed(() => props.readyAt === undefined ? [] : getLightStops(props.readyAt))
const textStops = computed<SceneStop[]>(() => props.readyAt === undefined ? [] : [
  [props.readyAt, { fill: "var(--ink-muted)" }],
  [props.readyAt + 0.035, { fill: "var(--scene-hi)" }],
])
const tone = computed(() => props.kind === "node" ? "hi" : "ink")
</script>

<template>
  <g :class="kind === 'node' ? 'scene-node' : 'scene-user-service'">
    <IsoSlab :at="at" :size="size" :radius="8" has-corner-edge />
    <ellipse v-if="kind === 'node'" v-track="lightStops" class="scene-light" :cx="light[0]" :cy="light[1]" rx="3.6" ry="2.1" />
    <IsoFaceText v-track="textStops" :at="at" :size="size" :text="role" :font-size="9" :v="detail ? -6 : 0" :tone="tone" />
    <IsoFaceText v-if="detail" v-track="textStops" :at="at" :size="size" :text="detail" :font-size="8" :v="7" :tone="tone" />
  </g>
</template>
