<script setup lang="ts">
import { computed } from "vue"
import { useData } from "vitepress"
import IsoBrowser, { getBrowserFaceCenter } from "../primitives/IsoBrowser.vue"
import IsoCable, { getCablePacketStops } from "../primitives/IsoCable.vue"
import IsoChassis, { getChassisFaceCenter } from "../primitives/IsoChassis.vue"
import IsoConsole, { getConsoleFaceCenter } from "../primitives/IsoConsole.vue"
import IsoPacket from "../primitives/IsoPacket.vue"
import IsoPort from "../primitives/IsoPort.vue"
import IsoZone from "../primitives/IsoZone.vue"
import SceneCanvas from "../primitives/SceneCanvas.vue"
import type { Vec3 } from "../primitives/iso"
import { getPortPulseStops, getSocketStops, getDropStops, getZoneStops, vTrack, type SceneStop } from "../primitives/motion"

const { localeIndex } = useData()
const isEn = computed(() => localeIndex.value === "en")

const zones = [
  { tone: "visitor", at: [0, -72, 0], width: 208, zh: "浏览器", en: "Browser" },
  { tone: "public", at: [224, -72, 0], width: 144, zh: "公网", en: "Public" },
  { tone: "private", at: [384, -72, 0], width: 304, zh: "家里内网", en: "Home LAN" },
] satisfies { tone: "visitor" | "public" | "private"; at: Vec3; width: number; zh: string; en: string }[]

const browserAt: Vec3 = [16, -64, 8]
const gatewayAt: Vec3 = [256, -48, 8]
const connectorAt: Vec3 = [416, -48, 8]
const siteAt: Vec3 = [576, -48, 8]
const consoleAt: Vec3 = [280, -200, 8]
const configSpan = 0.06
const nodes = [
  { at: gatewayAt, configAt: 0.06, zh: ["网关", "frps :80"], en: ["Gateway", "frps :80"] },
  { at: connectorAt, configAt: 0.075, zh: ["连接器", "frpc"], en: ["Connector", "frpc"] },
]

// 配置线：从控制台正面中心向前出来，沿 x 轴分到两个节点正后方，再沿 y 轴接到节点朝向控制台的侧面中心，全程同一高度。
const outlet = getConsoleFaceCenter(consoleAt, "front-y")
const front = outlet[1] + 16
const configLinks = nodes.map(node => {
  const inlet = getChassisFaceCenter(node.at, "back-y")
  return { ...node, inlet, points: [outlet, [outlet[0], front, outlet[2]], [inlet[0], front, inlet[2]], inlet] as Vec3[] }
})

// 访问链：沿 x 轴在三段相对侧面的中心之间直线连接。
const links = [
  [getBrowserFaceCenter(browserAt, "front-x"), getChassisFaceCenter(gatewayAt, "back-x")],
  [getChassisFaceCenter(gatewayAt, "front-x"), getChassisFaceCenter(connectorAt, "back-x")],
  [getChassisFaceCenter(connectorAt, "front-x"), getChassisFaceCenter(siteAt, "back-x")],
]
const linkSpan = 0.04

const configStops: SceneStop[] = [[0.14, { opacity: 1 }], [0.19, { opacity: 0.72 }]]
const trafficStops: SceneStop[] = [[0.14, { opacity: 0 }], [0.175, { opacity: 1 }]]
</script>

<template>
  <SceneCanvas
    class="scene-canvas--storyboard"
    view-box="-84 -53 750 450"
    :period="10000"
    :label="isEn
      ? 'The Master console configures the public frps gateway and the home frpc connector. A browser opens app.example.com and loads your website on port 8080.'
      : 'Master 控制台配置公网 frps 网关和家里内网的 frpc 连接器。浏览器打开 app.example.com，加载你在 8080 端口的网站。'"
  >
    <!-- 动画画幅为顶部落差留出 32 个单位，减少动态时沿用静态画幅。 -->
    <g v-track="[[0, { transform: 'translate(21.56px, 25.70px) scale(0.92593)' }]]">
      <IsoZone v-for="(zone, index) in zones" v-track="getZoneStops(index * 0.01)" :key="zone.tone" :at="zone.at" :width="zone.width" :tone="zone.tone"
        :label="isEn ? zone.en : zone.zh" />

      <IsoConsole v-track="getDropStops(0)" class="services-console" :dim-at="0.14" :at="consoleAt" :title="isEn ? 'Console · Master' : '控制台 Master'"
        config="app.example.com → :8080" />
      <IsoPort v-track="getDropStops(0)" :at="outlet" plane="wall-x" :lit-at="nodes[0].configAt" />
      <IsoPort v-for="node in configLinks" :key="node.configAt" :at="node.inlet" plane="wall-x"
        v-track="getSocketStops(node.configAt + configSpan, 0.02)"
        :lit-at="node.configAt + configSpan" />
      <g v-track="configStops" opacity=".72">
        <IsoCable v-for="node in configLinks" :key="node.configAt" :points="node.points" :radius="8"
          tone="hi" class="scene-config-link" :draw-at="node.configAt" :draw-span="configSpan" />
      </g>
      <circle v-for="node in configLinks" :key="node.configAt"
        v-track="getCablePacketStops(node.points, node.configAt, configSpan)" class="scene-packet scene-config-packet" />

      <!-- 从左到右依次画物体和它后面的连线，后画的物体盖住连线伸进它背面的一端。 -->
      <IsoBrowser v-track="getDropStops(0.015)" address="app.example.com" :at="browserAt" :load-at="0.441" />
      <g v-for="(link, index) in links" :key="index">
        <g v-track="getPortPulseStops(0.175 + index * linkSpan, 0.305 + (3 - index) * linkSpan)">
          <IsoPort v-track="getDropStops(0.015 + index * 0.01)" :at="link[0]" plane="wall-y" :lit-at="0.175 + index * linkSpan" />
        </g>
        <g v-track="getPortPulseStops(0.175 + (index + 1) * linkSpan, 0.305 + (2 - index) * linkSpan)">
          <IsoPort v-track="getSocketStops(0.13, 0.02)" :at="link[1]" plane="wall-y" :lit-at="index === 2 ? undefined : 0.175 + (index + 1) * linkSpan" :ghost="index === 2" />
        </g>
        <g v-track="[[0, { '--scene-lo': 'var(--scene-mid)' }]]">
          <IsoCable :points="link" :draw-at="0.07" :draw-span="0.06" :tone="index === 1 ? 'lo' : 'mid'" :class="{ 'scene-tunnel': index === 1 }" />
        </g>
        <g v-track="trafficStops">
          <IsoCable :points="link" tone="hi" class="scene-traffic-link" />
          <IsoCable v-if="index === 1" :points="link" tone="hi" class="scene-tunnel scene-tunnel--active" />
        </g>
        <IsoPacket :points="link" :at="0.175 + index * linkSpan" :span="linkSpan" class="scene-traffic-packet" />
        <IsoPacket :points="link" :at="0.305 + (2 - index) * linkSpan" :span="linkSpan" is-reverse class="scene-traffic-packet" />
        <IsoChassis v-track="getDropStops(0.025)" v-if="index === 0" kind="node" :at="gatewayAt" :ready-at="nodes[0].configAt + configSpan"
          :role="isEn ? nodes[0].en[0] : nodes[0].zh[0]" :detail="nodes[0].zh[1]" />
        <IsoChassis v-track="getDropStops(0.035)" v-if="index === 1" kind="node" :at="connectorAt" :ready-at="nodes[1].configAt + configSpan"
          :role="isEn ? nodes[1].en[0] : nodes[1].zh[0]" :detail="nodes[1].zh[1]" />
        <IsoChassis v-track="getDropStops(0.035)" v-if="index === 2" kind="service" :at="siteAt"
          :role="isEn ? 'Your site' : '你的网站'" detail=":8080" />
      </g>
    </g>
  </SceneCanvas>
</template>

<style scoped>
.services-console :deep(.scene-label--hi) {
  font-size: 7.5px;
}
</style>
