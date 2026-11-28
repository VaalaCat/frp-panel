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
  { tone: "private", at: [368, -72, 0], width: 304, zh: "家里局域网", en: "Home LAN" },
] satisfies { tone: "visitor" | "private"; at: Vec3; width: number; zh: string; en: string }[]

const terminalAt: Vec3 = [16, -48, slabThickness]
const officeAt: Vec3 = [216, -48, slabThickness]
const homeAt: Vec3 = [392, -48, slabThickness]
const serviceDepth = 40
const nasAt: Vec3 = [552, 8, slabThickness]
const printerAt: Vec3 = [552, -48, slabThickness]
const consoleAt: Vec3 = [256, -200, slabThickness]
const configSpan = 0.06
const nodes = [
  { at: officeAt, start: 0.075 },
  { at: homeAt, start: 0.06 },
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
const serviceOutlet = getChassisFaceCenter(homeAt, "front-x")
const nasInlet = getChassisFaceCenter(nasAt, "back-x", serviceDepth)
const printerInlet = getChassisFaceCenter(printerAt, "back-x", serviceDepth)
const forkX = 520

// 从出口插座经分叉接到服务插座。
function serviceLink(inlet: Vec3): Vec3[] {
  return [serviceOutlet, [forkX, serviceOutlet[1], serviceOutlet[2]], [forkX, inlet[1], inlet[2]], inlet]
}

const links = [
  [getTerminalFaceCenter(terminalAt, "front-x"), getChassisFaceCenter(officeAt, "back-x")],
  [getChassisFaceCenter(officeAt, "front-x"), getChassisFaceCenter(homeAt, "back-x")],
  serviceLink(nasInlet),
].map((points, index) => ({
  points,
  inlet: points[points.length - 1],
  request: trafficAt + index * linkSpan,
  response: 0.305 + (2 - index) * linkSpan,
}))

const printerLink = serviceLink(printerInlet)
const tunnelReady = configLinks[0].ready

const dimAt = 0.14
const configStops: SceneStop[] = [[dimAt, { opacity: 1 }], [0.19, { opacity: 0.55 }]]
const trafficStops: SceneStop[] = [[trafficAt - 0.04, { opacity: 0 }], [trafficAt, { opacity: 1 }]]

</script>

<template>
  <SceneCanvas
    class="scene-canvas--storyboard"
    view-box="-72 -48 726 440"
    :period="10000"
    :label="isEn
      ? 'The home node advertises 192.168.1.0/24 and the office node receives a route. The office terminal reaches your NAS at 192.168.1.20 through the encrypted tunnel and home node. Your printer is also on the home LAN.'
      : '家里出口节点公布 192.168.1.0/24，公司节点收到路由。公司终端通过加密隧道和家里节点访问你的 NAS 192.168.1.20，你的打印机也在家里局域网。'"
  >
    <!-- 动画画幅为顶部落差留出 32 个单位，减少动态时沿用静态画幅。 -->
    <g v-track="[[0, { transform: 'translate(22.01px, 25.95px) scale(0.92437)' }]]">
      <IsoZone v-for="(zone, index) in zones" v-track="getZoneStops(index * 0.01)" :key="zone.tone" :at="zone.at" :width="zone.width" :depth="zone.tone === 'visitor' ? 128 : undefined" :tone="zone.tone"
        :label="isEn ? zone.en : zone.zh" />

      <IsoConsole v-track="getDropStops(0)" :at="consoleAt" :dim-at="dimAt" :title="isEn ? 'Console · Master' : '控制台 Master'" config="192.168.1.0/24" />
      <IsoPort v-track="getDropStops(0)" :at="outlet" plane="wall-x" :lit-at="nodes[1].start" />
      <IsoPort v-for="link in configLinks" :key="link.start" :at="link.inlet" plane="wall-x" v-track="getSocketStops(link.ready, 0.02)"
        :lit-at="link.ready" />
      <g v-track="configStops">
        <IsoCable v-for="link in configLinks" :key="link.start" :points="link.points" tone="hi" class="scene-config-link" :draw-at="link.start" :draw-span="configSpan" />
      </g>
      <circle v-for="link in configLinks" :key="link.start"
        v-track="getCablePacketStops(link.points, link.start, configSpan)" class="scene-packet scene-config-packet" />

      <IsoTerminal v-track="getDropStops(0.015)" :at="terminalAt" command="open 192.168.1.20"
        :output="[isEn ? 'NAS responded' : 'NAS 已响应']" :output-at="links[0].response + linkSpan" />
      <g v-for="(link, index) in links" :key="index">
        <g v-track="getPortPulseStops(link.request, link.response + linkSpan)">
          <IsoPort v-track="getDropStops([0.015, 0.015, 0.025][index])" :at="link.points[0]" plane="wall-y" :lit-at="index === 1 ? tunnelReady : link.request" />
        </g>
        <g v-track="getPortPulseStops(link.request + linkSpan, link.response, index === 2 ? 5 : 2)">
          <IsoPort v-track="getSocketStops(0.13, 0.02)" :at="link.inlet" plane="wall-y" :lit-at="index === 2 ? undefined : index === 1 ? tunnelReady : link.request + linkSpan" :ghost="index === 2" />
        </g>
        <template v-if="index === 2">
          <IsoPort v-track="getSocketStops(0.13, 0.02)" :at="printerInlet" plane="wall-y" ghost />
          <g v-track="[[0, { '--scene-lo': 'var(--scene-mid)' }]]">
            <IsoCable :points="printerLink" :draw-at="0.07" :draw-span="0.06" tone="ghost" />
          </g>
        </template>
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
        <IsoChassis v-track="getDropStops(0.015)" v-if="index === 0" :at="officeAt" kind="node" role="wg" detail="10.10.0.1" :ready-at="configLinks[0].ready" />
        <IsoChassis v-track="getDropStops(0.025)" v-if="index === 1" :at="homeAt" kind="node" :ready-at="configLinks[1].ready"
          :role="isEn ? 'Exit node' : '出口节点'" detail="10.10.0.2" />
        <IsoChassis v-track="getDropStops(0.025)" v-if="index === 2" :at="printerAt" :depth="serviceDepth" kind="service"
          :role="isEn ? 'Your printer' : '你的打印机'" detail=".30" />
        <IsoChassis v-track="getDropStops(0.025)" v-if="index === 2" :at="nasAt" :depth="serviceDepth" kind="service"
          :role="isEn ? 'Your NAS' : '你的 NAS'" detail=".20" />
      </g>
    </g>
  </SceneCanvas>
</template>
