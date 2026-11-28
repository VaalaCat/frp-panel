<script setup lang="ts">
import { computed } from "vue"
import { useData } from "vitepress"
import IsoCable, { getCablePacketStops } from "../primitives/IsoCable.vue"
import IsoChassis, { getChassisFaceCenter } from "../primitives/IsoChassis.vue"
import IsoConsole, { getConsoleFaceCenter } from "../primitives/IsoConsole.vue"
import IsoPacket from "../primitives/IsoPacket.vue"
import IsoPort from "../primitives/IsoPort.vue"
import IsoTerminal, { getTerminalFaceCenter } from "../primitives/IsoTerminal.vue"
import IsoTunnelLock from "../primitives/IsoTunnelLock.vue"
import IsoZone from "../primitives/IsoZone.vue"
import SceneCanvas from "../primitives/SceneCanvas.vue"
import { slabThickness, type Vec3 } from "../primitives/iso"
import { getPortPulseStops, getSocketStops, getDropStops, getZoneStops, getShowStops, vTrack, type SceneStop } from "../primitives/motion"

const { localeIndex } = useData()
const isEn = computed(() => localeIndex.value === "en")

const zones = [
  { tone: "visitor", at: [0, -56, 0], width: 336, zh: "公司", en: "Office" },
  { tone: "private", at: [368, -72, 0], width: 144, zh: "家里", en: "Home" },
] satisfies { tone: "visitor" | "private"; at: Vec3; width: number; zh: string; en: string }[]

const terminalAt: Vec3 = [16, -48, slabThickness]
const officeAt: Vec3 = [216, -48, slabThickness]
const homeAt: Vec3 = [392, -48, slabThickness]
const consoleAt: Vec3 = [256, -200, slabThickness]
const configSpan = 0.06
const nodes = [
  { at: officeAt, start: 0.06, ip: "10.10.0.1" },
  { at: homeAt, start: 0.075, ip: "10.10.0.2" },
]

const outlet = getConsoleFaceCenter(consoleAt, "front-y")
const configY = -88
const configLinks = nodes.map(node => {
  const inlet = getChassisFaceCenter(node.at, "back-y")
  const points: Vec3[] = [outlet, [outlet[0], configY, outlet[2]], [inlet[0], configY, inlet[2]], inlet]
  return { ...node, inlet, points, ready: node.start + configSpan }
})

const trafficAt = 0.175
const linkSpan = 0.04
const links = [
  [getTerminalFaceCenter(terminalAt, "front-x"), getChassisFaceCenter(officeAt, "back-x")],
  [getChassisFaceCenter(officeAt, "front-x"), getChassisFaceCenter(homeAt, "back-x")],
].map((points, index) => ({
  points,
  request: trafficAt + index * linkSpan,
  response: 0.265 + (1 - index) * linkSpan,
}))

const tunnelReady = configLinks[1].ready

const dimAt = 0.14
const configStops: SceneStop[] = [[dimAt, { opacity: 1 }], [0.19, { opacity: 0.55 }]]
const trafficStops: SceneStop[] = [[trafficAt - 0.04, { opacity: 0 }], [trafficAt, { opacity: 1 }]]

</script>

<template>
  <SceneCanvas
    class="scene-canvas--storyboard"
    view-box="-72 -48 657 360"
    :period="10000"
    :label="isEn
      ? 'The Master console gives the office and home nodes WireGuard addresses 10.10.0.1 and 10.10.0.2. An office terminal connects directly to the home node through an encrypted tunnel.'
      : 'Master 控制台为公司和家里的节点分配 WireGuard 地址 10.10.0.1 和 10.10.0.2。公司终端通过加密隧道直连家里的节点。'"
  >
    <!-- 动画画幅为顶部落差留出 32 个单位，减少动态时沿用静态画幅。 -->
    <g v-track="[[0, { transform: 'translate(23.32px, 24.73px) scale(0.90909)' }]]">
      <IsoZone v-for="(zone, index) in zones" v-track="getZoneStops(index * 0.01)" :key="zone.tone" :at="zone.at" :width="zone.width" :depth="zone.tone === 'visitor' ? 128 : undefined" :tone="zone.tone"
        :label="isEn ? zone.en : zone.zh" />

      <IsoConsole v-track="getDropStops(0)" :at="consoleAt" :dim-at="dimAt" :title="isEn ? 'Console · Master' : '控制台 Master'" config="WireGuard" />
      <IsoPort v-track="getDropStops(0)" :at="outlet" plane="wall-x" :lit-at="nodes[0].start" />
      <IsoPort v-for="link in configLinks" :key="link.start" :at="link.inlet" plane="wall-x" v-track="getSocketStops(link.ready, 0.02)"
        :lit-at="link.ready" />
      <g v-track="configStops">
        <IsoCable v-for="link in configLinks" :key="link.start" :points="link.points" tone="hi" class="scene-config-link" :draw-at="link.start" :draw-span="configSpan" />
      </g>
      <circle v-for="link in configLinks" :key="link.start"
        v-track="getCablePacketStops(link.points, link.start, configSpan)" class="scene-packet scene-config-packet" />

      <IsoTerminal v-track="getDropStops(0.015)" :at="terminalAt" command="ssh 10.10.0.2"
        :output="[isEn ? 'Connected: home' : '已连接家里设备']" :output-at="links[0].response + linkSpan" />
      <g v-for="(link, index) in links" :key="index">
        <g v-track="getPortPulseStops(link.request, link.response + linkSpan)">
          <IsoPort v-track="getDropStops(0.015)" :at="link.points[0]" plane="wall-y" :lit-at="index === 1 ? tunnelReady : link.request" />
        </g>
        <g v-track="getPortPulseStops(link.request + linkSpan, link.response)">
          <IsoPort v-track="getSocketStops(0.13, 0.02)" :at="link.points[1]" plane="wall-y" :lit-at="index === 1 ? tunnelReady : link.request + linkSpan" />
        </g>
        <template v-if="index === 1">
          <g v-track="getShowStops(0.07, 0.15, 0.01)" opacity="0">
            <IsoCable :points="link.points" :draw-at="0.07" :draw-span="0.06" />
          </g>
          <IsoTunnelLock v-track="getShowStops(0.15, 1, 0.02)" :from="link.points[0]" :to="link.points[1]"
          :ready-at="tunnelReady" :traffic-at="trafficAt" />
        </template>
        <template v-else>
          <IsoCable :points="link.points" :draw-at="0.07" :draw-span="0.06" />
          <g v-track="trafficStops">
            <IsoCable :points="link.points" tone="hi" class="scene-traffic-link" />
          </g>
        </template>
        <IsoPacket :points="link.points" :at="link.request" :span="linkSpan" class="scene-traffic-packet" />
        <IsoPacket :points="link.points" :at="link.response" :span="linkSpan" is-reverse class="scene-traffic-packet" />
        <IsoChassis v-track="getDropStops(0.015 + index * 0.01)" :at="nodes[index].at" kind="node" role="wg" :detail="nodes[index].ip" :ready-at="configLinks[index].ready" />
      </g>
    </g>
  </SceneCanvas>
</template>
