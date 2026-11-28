<script setup lang="ts">
// 网格：访问者在 x=0..208，数据面在 x=224..504，用户网络在 x=520..664，y 均为 -72。
// 网关、连接器和服务中心 x=296、440、592，业务线在 y=0；控制台后排 y=-200，配置总线 y=-88。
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
import { getIsoFaceTransform, type Vec3 } from "../primitives/iso"
import { getPortPulseStops, getSocketStops, getDropStops, getZoneStops, vTrack, type SceneStop } from "../primitives/motion"

const { localeIndex } = useData()
const isEn = computed(() => localeIndex.value === "en")
const browser: Vec3 = [16, -64, 8]
const master: Vec3 = [272, -200, 8]
const outlet = getConsoleFaceCenter(master, "front-y")
const face = getIsoFaceTransform(getConsoleFaceCenter(master, "top"), "floor")
const nodes = [
  { at: [248, -48, 8], zh: "网关", en: "Gateway", detail: "frps" },
  { at: [392, -48, 8], zh: "连接器", en: "Connector", detail: "frpc" },
] satisfies { at: Vec3; zh: string; en: string; detail: string }[]
const service: Vec3 = [544, -48, 8]
const configSpan = 0.06
const configs = nodes.map(({ at }, i) => {
  const inlet = getChassisFaceCenter(at, "back-y")
  const points: Vec3[] = [outlet, [outlet[0], -88, outlet[2]], [inlet[0], -88, inlet[2]], inlet]
  return { points, send: 0.06 + i * 0.015, report: 0.13 + i * 0.015 }
})
const reportedAt = configs[configs.length - 1].report + configSpan
const waiting: SceneStop[] = [[0, { opacity: 1 }], [reportedAt, { opacity: 1 }], [reportedAt + 0.02, { opacity: 0 }]]
const links = [
  [getBrowserFaceCenter(browser, "front-x"), getChassisFaceCenter(nodes[0].at, "back-x")],
  [getChassisFaceCenter(nodes[0].at, "front-x"), getChassisFaceCenter(nodes[1].at, "back-x")],
  [getChassisFaceCenter(nodes[1].at, "front-x"), getChassisFaceCenter(service, "back-x")],
]
const offline: SceneStop[] = [[0.25, { opacity: 0 }], [0.28, { opacity: 1 }], [0.56, { opacity: 1 }], [0.60, { opacity: 0 }]]
const online: SceneStop[] = offline.map(([at, style]) => [at, { opacity: 1 - Number(style.opacity) }])
const reported: SceneStop[] = [[reportedAt, { opacity: 0 }], [reportedAt + 0.02, { opacity: 1 }], ...online]
const consoleStates = [
  { name: "waiting", stops: waiting, dimAt: 1, zh: "控制面 · Master", en: "Control · Master", zhConfig: "等待节点回报", enConfig: "Waiting for nodes" },
  { name: "reported", stops: reported, dimAt: 1, zh: "控制面 · Master", en: "Control · Master", zhConfig: "2 台节点在线", enConfig: "2 nodes online" },
  { name: "offline", stops: offline, dimAt: 0.25, zh: "Master 离线", en: "Master offline", zhConfig: "2 台节点在线", enConfig: "2 nodes online" },
]
const hop = 0.04
</script>

<template>
  <SceneCanvas class="scene-canvas--storyboard" view-box="-84 -54 729 440" :period="10000"
    :label="isEn ? 'Master configures the gateway and connector, then both report their status. While Master is offline the browser can still reach your service on :8080 through both nodes and receive its response. Master then recovers.' : 'Master 配置网关、连接器，两台节点依次回报状态。Master 离线时，浏览器仍经这两台节点访问你的服务 :8080 并收到响应，随后控制台恢复。'">
    <!-- 动画画幅为顶部落差留出 32 个单位，减少动态时沿用静态画幅。 -->
    <g v-track="[[0, { transform: 'translate(21.21px, 25.50px) scale(0.92437)' }]]">
      <IsoZone v-track="getZoneStops(0)" :at="[0,-72,0]" :width="208" tone="visitor" :label="isEn ? 'Visitors' : '访问者'" />
      <IsoZone v-track="getZoneStops(0.01)" :at="[224,-72,0]" :width="280" tone="public" :label="isEn ? 'Data plane' : '数据面'" />
      <IsoZone v-track="getZoneStops(0.02)" :at="[520,-72,0]" :width="144" tone="private" :label="isEn ? 'Your network' : '你的网络'" />

      <g v-track="getDropStops(0)">
        <g v-for="state in consoleStates" :key="state.name" v-track="state.stops" :opacity="state.name === 'reported' ? 1 : 0">
          <IsoConsole :at="master" :title="isEn ? state.en : state.zh" :config="isEn ? state.enConfig : state.zhConfig" :dim-at="state.dimAt" />
        </g>
        <g :transform="face">
          <circle class="lamp-base" cx="-88" cy="-32" r="3" />
          <circle v-track="online" class="scene-light" cx="-88" cy="-32" r="3" />
        </g>
      </g>
      <g v-track="[[0.27,{opacity:1}],[0.31,{opacity:0.28}],[0.56,{opacity:0.28}],[0.60,{opacity:1}]]">
        <IsoPort v-track="getDropStops(0)" :at="outlet" plane="wall-x" :lit-at="configs[0].send" />
        <g v-for="cfg in configs" :key="cfg.send">
          <IsoPort :at="cfg.points[3]" plane="wall-x" v-track="getSocketStops(cfg.send + configSpan, 0.02)"
            :lit-at="cfg.send + configSpan" />
          <IsoCable :points="cfg.points" tone="hi" class="scene-config-link" :draw-at="cfg.send" :draw-span="configSpan" />
          <circle v-track="getCablePacketStops(cfg.points, cfg.send, configSpan)" class="scene-packet scene-config-packet" />
          <IsoPacket :points="cfg.points" :at="cfg.report" :span="configSpan" is-reverse />
        </g>
      </g>
      <IsoBrowser v-track="getDropStops(0.015)" :at="browser" address="app.example.com" :load-at="0.546" />
      <g v-for="(points, i) in links" :key="i">
        <g v-track="getPortPulseStops(0.28 + i * hop, 0.41 + (3 - i) * hop)">
          <IsoPort v-track="getDropStops(i === 0 ? 0.015 : 0.025)" :at="points[0]" plane="wall-y" :lit-at="0.28 + i * hop" />
        </g>
        <g v-track="getPortPulseStops(0.28 + (i + 1) * hop, 0.41 + (2 - i) * hop)">
          <IsoPort v-track="getSocketStops(0.13, 0.02)" :at="points[1]" plane="wall-y" :lit-at="i === 2 ? undefined : 0.28 + (i + 1) * hop" :ghost="i === 2" />
        </g>
        <IsoCable :points="points" :draw-at="0.07" :draw-span="0.06" tone="mid" />
        <g v-track="[[0.28 + i * hop,{opacity:0}],[0.295 + i * hop,{opacity:1}]]"><IsoCable :points="points" tone="hi" class="scene-traffic-link" /></g>
        <IsoPacket :points="points" :at="0.28 + i * hop" :span="hop" class="scene-traffic-packet" />
        <IsoPacket :points="points" :at="0.41 + (2-i) * hop" :span="hop" is-reverse class="scene-traffic-packet" />
        <IsoChassis v-track="getDropStops(0.025)" v-if="i < nodes.length" :at="nodes[i].at" kind="node"
          :role="isEn ? nodes[i].en : nodes[i].zh" :ready-at="configs[i].send + configSpan" />
        <IsoChassis v-track="getDropStops(0.035)" v-else :at="service" kind="service" :role="isEn ? 'Your app' : '你的服务'" detail=":8080" />
      </g>
    </g>
  </SceneCanvas>
</template>

<style scoped>
.lamp-base { fill: var(--scene-lo); }
</style>
