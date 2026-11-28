<script setup lang="ts">
// 布局网格：底板 y=-72，管理员 x=0..208，公网 x=224..368，家里 x=384..528。
// 浏览器和两台节点的面中心都在 y=0；控制台前沿 y=-136，管理线和配置线分别走 y=-120、-104。
import { computed } from "vue"
import { useData } from "vitepress"
import IsoBrowser, { browserSize, getBrowserFaceCenter } from "../primitives/IsoBrowser.vue"
import IsoCable from "../primitives/IsoCable.vue"
import IsoChassis, { getChassisFaceCenter } from "../primitives/IsoChassis.vue"
import IsoConsole, { getConsoleFaceCenter } from "../primitives/IsoConsole.vue"
import IsoFaceText from "../primitives/IsoFaceText.vue"
import IsoPacket from "../primitives/IsoPacket.vue"
import IsoPort from "../primitives/IsoPort.vue"
import IsoZone from "../primitives/IsoZone.vue"
import SceneCanvas from "../primitives/SceneCanvas.vue"
import { getIsoFaceTransform, project, slabThickness, type Vec3 } from "../primitives/iso"
import { getDropStops, getShowStops, getLightStops, getSocketStops, getZoneStops, vTrack, type SceneStop } from "../primitives/motion"

const { localeIndex } = useData()
const isEn = computed(() => localeIndex.value === "en")
const browser: Vec3 = [16, -64, 8]
const master: Vec3 = [264, -232, 8]
const browserBack = getBrowserFaceCenter(browser, "back-y")
const outlet = getConsoleFaceCenter(master, "front-y")
const httpPort: Vec3 = [master[0] + 40, outlet[1], outlet[2]]
const configY = -104
const adminY = (outlet[1] + configY) / 2
const adminLink: Vec3[] = [browserBack, [browserBack[0], adminY, browserBack[2]], [httpPort[0], adminY, httpPort[2]], httpPort]
const masterAt = 0
const dropSpan = 0.035
const adminAt = 0.015 + dropSpan
const adminSpan = 0.06
const configSpan = 0.06
const registerSpan = 0.06
const nodes = [
  { at: [248, -48, 8], dropAt: 0.025, registerAt: 0.19, zh: "公网", en: "Public" },
  { at: [408, -48, 8], dropAt: 0.035, registerAt: 0.205, zh: "家里", en: "Home" },
] satisfies { at: Vec3; dropAt: number; registerAt: number; zh: string; en: string }[]
const links = nodes.map(node => {
  const inlet = getChassisFaceCenter(node.at, "back-y")
  const points: Vec3[] = [outlet, [outlet[0], configY, outlet[2]], [inlet[0], configY, inlet[2]], inlet]
  return { ...node, inlet, points, drawAt: node.dropAt + dropSpan, onlineAt: node.registerAt + registerSpan }
})
const screen = getIsoFaceTransform([browser[0], browser[1], browser[2] + slabThickness], "floor")

// 在线缆到达或节点登记时淡入对应标记。
function appear(at: number): SceneStop[] {
  return [[at, { opacity: 0 }], [at + 0.018, { opacity: 1 }]]
}
const masterLight = project([master[0] + 16, master[1] + 16, master[2] + slabThickness])
</script>

<template>
  <SceneCanvas class="scene-canvas--storyboard" view-box="-84 -54 702 372" :period="10000"
    :label="isEn ? 'Install the same frp-panel package on all three machines. Both agents register with Master on :9882 and appear online in the admin browser on :9881.' : '三台机器安装同一个 frp-panel 程序。两台 agent 主动接入控制台 :9882，管理员在 :9881 看到两个节点在线。'">
    <!-- 动画画幅为顶部落差留出 32 个单位，减少动态时沿用静态画幅。 -->
    <g v-track="[[0, { transform: 'translate(23.56px, 24.41px) scale(0.91176)' }]]">
      <IsoZone v-track="getZoneStops(0)" :at="[0, -72, 0]" :width="208" tone="visitor" :label="isEn ? 'Admin' : '管理员'" />
      <IsoZone v-track="getZoneStops(0.01)" :at="[224, -72, 0]" :width="144" tone="public" :label="isEn ? 'Public server' : '公网服务器'" />
      <IsoZone v-track="getZoneStops(0.02)" :at="[384, -72, 0]" :width="144" tone="private" :label="isEn ? 'Home PC' : '家里电脑'" />
      <g v-track="getDropStops(masterAt, dropSpan)">
        <IsoConsole :at="master" :title="isEn ? 'Console · master' : '控制台 master'" config=":9881 / :9882" :dim-at="links[0].registerAt" />
        <circle class="scene-light" :cx="masterLight[0]" :cy="masterLight[1]" r="2" />
        <IsoPort :at="outlet" plane="wall-x" :lit-at="links[0].onlineAt" />
      </g>
      <IsoPort v-track="getDropStops(0.015)" :at="browserBack" plane="wall-x" />
      <IsoPort v-track="getSocketStops(adminAt + adminSpan, 0.02)" :at="httpPort" plane="wall-x" />
      <IsoCable :points="adminLink" :draw-at="adminAt" :draw-span="adminSpan" />
      <g v-track="getShowStops(links[0].onlineAt, links[1].onlineAt, 0.025)" opacity="0">
        <IsoCable :points="adminLink" tone="hi" />
      </g>
      <g v-for="link in links" :key="link.zh">
        <IsoPort v-track="getSocketStops(link.drawAt + configSpan, 0.02)" :at="link.inlet" plane="wall-x" :lit-at="link.registerAt" />
        <IsoCable :points="link.points" tone="hi" class="scene-config-link" :draw-at="link.drawAt" :draw-span="configSpan" />
        <IsoPacket :points="link.points" :at="link.registerAt" :span="registerSpan" is-reverse class="scene-config-packet" />
      </g>
      <IsoBrowser v-track="getDropStops(0.015)" :at="browser" address=":9881">
        <g v-for="(node, i) in links" :key="i">
          <g :transform="screen">
            <rect class="row-frame" x="16" :y="40 + 32 * i" width="144" height="28" rx="4" />
            <circle class="iso-corner" cx="32" :cy="54 + 32 * i" r="3" />
            <circle v-track="getLightStops(node.onlineAt)" class="scene-light" cx="32" :cy="54 + 32 * i" r="3" />
          </g>
          <IsoFaceText v-track="appear(node.onlineAt)" :at="browser" :size="browserSize" :u="4" :v="-10 + 32 * i"
            :text="isEn ? node.en + ' · online' : node.zh + ' · 在线'" :font-size="8" tone="hi" />
        </g>
      </IsoBrowser>
      <g v-for="node in links" :key="node.zh" v-track="getDropStops(node.dropAt, dropSpan)">
        <IsoChassis :at="node.at" kind="node" role="agent" :detail="isEn ? node.en : node.zh" :ready-at="node.onlineAt" />
      </g>
    </g>
  </SceneCanvas>
</template>

<style scoped>
.row-frame { fill: var(--paper-sunken); stroke: var(--scene-lo); }
</style>
