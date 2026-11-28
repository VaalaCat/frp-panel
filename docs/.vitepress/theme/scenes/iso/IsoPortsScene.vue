<script setup lang="ts">
import { computed } from "vue"
import { useData } from "vitepress"
import IsoCable, { getCablePacketStops } from "../primitives/IsoCable.vue"
import IsoChassis, { getChassisFaceCenter } from "../primitives/IsoChassis.vue"
import IsoConsole, { getConsoleFaceCenter } from "../primitives/IsoConsole.vue"
import IsoPacket from "../primitives/IsoPacket.vue"
import IsoPort from "../primitives/IsoPort.vue"
import IsoTerminal, { getTerminalFaceCenter } from "../primitives/IsoTerminal.vue"
import IsoZone from "../primitives/IsoZone.vue"
import SceneCanvas from "../primitives/SceneCanvas.vue"
import { getIsoFaceTransform, slabThickness, type Vec3 } from "../primitives/iso"
import { getSignalStops, getPortPulseStops, getSocketStops, getDropStops, getZoneStops, vTrack, type SceneStop } from "../primitives/motion"

const { localeIndex } = useData()
const isEn = computed(() => localeIndex.value === "en")

const zones = [
  { tone: "visitor", at: [0, -56, 0], width: 208, zh: "访问者", en: "Visitor" },
  { tone: "public", at: [224, -72, 0], width: 144, zh: "公网", en: "Public" },
  { tone: "private", at: [384, -72, 0], width: 304, zh: "家里内网", en: "Home LAN" },
] satisfies { tone: "visitor" | "public" | "private"; at: Vec3; width: number; zh: string; en: string }[]

const terminalAt: Vec3 = [16, -48, slabThickness]
const gatewayAt: Vec3 = [256, -48, slabThickness]
const connectorAt: Vec3 = [416, -48, slabThickness]
const sshAt: Vec3 = [576, -48, slabThickness]
const consoleAt: Vec3 = [280, -200, slabThickness]
const configSpan = 0.06
const nodes = [
  { at: gatewayAt, start: 0.06 },
  { at: connectorAt, start: 0.075 },
]

const outlet = getConsoleFaceCenter(consoleAt, "front-y")
const configY = -88
const configLinks = nodes.map(node => {
  const inlet = getChassisFaceCenter(node.at, "back-y")
  const points: Vec3[] = [outlet, [outlet[0], configY, outlet[2]], [inlet[0], configY, inlet[2]], inlet]
  return { ...node, inlet, points, ready: node.start + configSpan }
})

const linkSpan = 0.04
const links = [
  [getTerminalFaceCenter(terminalAt, "front-x"), getChassisFaceCenter(gatewayAt, "back-x")],
  [getChassisFaceCenter(gatewayAt, "front-x"), getChassisFaceCenter(connectorAt, "back-x")],
  [getChassisFaceCenter(connectorAt, "front-x"), getChassisFaceCenter(sshAt, "back-x")],
].map((points, index) => ({
  points,
  request: 0.175 + index * linkSpan,
  response: 0.305 + (2 - index) * linkSpan,
  tunnel: index === 1,
  service: index === 2,
}))

const dimAt = 0.14
const configStops: SceneStop[] = [[dimAt, { opacity: 1 }], [0.19, { opacity: 0.55 }]]
const trafficStops: SceneStop[] = [[0.14, { opacity: 0 }], [0.175, { opacity: 1 }]]


const portLabels = [
  { at: gatewayAt, hit: links[0].request + linkSpan },
  { at: sshAt, hit: links[2].request + linkSpan },
].map(({ at, hit }) => ({
  transform: getIsoFaceTransform(getChassisFaceCenter(at, "top"), "floor", 0, 7),
  flash: getSignalStops(hit, hit + 0.045, 0.02),
}))
</script>

<template>
  <SceneCanvas
    class="scene-canvas--storyboard"
    view-box="-72 -44 740 444"
    :period="10000"
    :label="isEn
      ? 'The Master console configures the public gateway and home connector. A terminal connects to public port 2222, and the nodes forward it to your SSH service on port 22.'
      : 'Master 控制台配置公网网关和家里内网的连接器。终端连接公网 2222 端口，节点将请求转发到你的 SSH 服务的 22 端口。'"
  >
    <!-- 动画画幅为顶部落差留出 32 个单位，减少动态时沿用静态画幅。 -->
    <g v-track="[[0, { transform: 'translate(22.61px, 26.30px) scale(0.92500)' }]]">
      <IsoZone v-for="(zone, index) in zones" v-track="getZoneStops(index * 0.01)" :key="zone.tone" :at="zone.at" :width="zone.width" :depth="zone.tone === 'visitor' ? 128 : undefined" :tone="zone.tone"
        :label="isEn ? zone.en : zone.zh" />

      <IsoConsole v-track="getDropStops(0)" :at="consoleAt" :dim-at="dimAt" :title="isEn ? 'Console · Master' : '控制台 Master'" config="TCP 2222 → 22" />
      <IsoPort v-track="getDropStops(0)" :at="outlet" plane="wall-x" :lit-at="nodes[0].start" />
      <IsoPort v-for="link in configLinks" :key="link.start" :at="link.inlet" plane="wall-x" v-track="getSocketStops(link.ready, 0.02)"
        :lit-at="link.ready" />
      <g v-track="configStops">
        <IsoCable v-for="link in configLinks" :key="link.start" :points="link.points" tone="hi" class="scene-config-link" :draw-at="link.start" :draw-span="configSpan" />
      </g>
      <circle v-for="link in configLinks" :key="link.start"
        v-track="getCablePacketStops(link.points, link.start, configSpan)" class="scene-packet scene-config-packet" />

      <IsoTerminal v-track="getDropStops(0.015)" :at="terminalAt" command="ssh -p 2222 gw"
        :output="[isEn ? 'Connected: home' : '已连接家里设备']" :output-at="links[0].response + linkSpan" />
      <g v-for="(link, index) in links" :key="index">
        <g v-track="getPortPulseStops(link.request, link.response + linkSpan)">
          <IsoPort v-track="getDropStops(0.015 + index * 0.01)" :at="link.points[0]" plane="wall-y" :lit-at="link.request" />
        </g>
        <g v-track="getPortPulseStops(link.request + linkSpan, link.response)">
          <IsoPort v-track="getSocketStops(0.13, 0.02)" :at="link.points[1]" plane="wall-y" :lit-at="link.service ? undefined : link.request + linkSpan" :ghost="link.service" />
        </g>
        <g v-track="[[0, { '--scene-lo': 'var(--scene-mid)' }]]">
          <IsoCable :points="link.points" :draw-at="0.07" :draw-span="0.06" :tone="link.tunnel ? 'lo' : 'mid'" :class="{ 'scene-tunnel': link.tunnel }" />
        </g>
        <g v-track="trafficStops">
          <IsoCable :points="link.points" tone="hi" class="scene-traffic-link" />
          <IsoCable v-if="link.tunnel" :points="link.points" tone="hi" class="scene-tunnel scene-tunnel--active" />
        </g>
        <IsoPacket :points="link.points" :at="link.request" :span="linkSpan" class="scene-traffic-packet" />
        <IsoPacket :points="link.points" :at="link.response" :span="linkSpan" is-reverse class="scene-traffic-packet" />

        <IsoChassis v-track="getDropStops(0.025)" v-if="index === 0" :at="gatewayAt" kind="node"
          :ready-at="configLinks[0].ready" :role="isEn ? 'Gateway' : '网关'" detail=":2222" />
        <IsoChassis v-track="getDropStops(0.035)" v-if="index === 1" :at="connectorAt" kind="node" :ready-at="configLinks[1].ready"
          :role="isEn ? 'Connector' : '连接器'" detail="frpc" />
        <IsoChassis v-track="getDropStops(0.035)" v-if="index === 2" :at="sshAt" kind="service"
          :role="isEn ? 'Your SSH' : '你的 SSH'" detail=":22" />
      </g>
      <rect v-for="label in portLabels" :key="label.transform" v-track="label.flash" :transform="label.transform"
        class="port-label-flash" x="-14" y="-5.5" width="28" height="11" rx="2" opacity="0" />
    </g>
  </SceneCanvas>
</template>

<style scoped>
.port-label-flash {
  fill: none;
  stroke: var(--scene-hi);
  stroke-width: 1;
}
</style>
