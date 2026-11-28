<script setup lang="ts">
// 网格：三区同在 y=-72，x=0..336、352..544、560..832；终端与四台机箱中心在 y=0。
// 控制台在 y=-200..-104，配置线沿 y=-88 分支；陌生终端在网关正前方 y=120。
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
import { getIsoFaceTransform, type Vec3 } from "../primitives/iso"
import { getShowStops, getPortPulseStops, getSocketStops, getDropStops, getZoneStops, vTrack, type SceneStop } from "../primitives/motion"

const { localeIndex } = useData()
const isEn = computed(() => localeIndex.value === "en")
const terminal: Vec3 = [16, -48, 8]
const visitor: Vec3 = [224, -48, 8]
const gateway: Vec3 = [424, -48, 8]
const provider: Vec3 = [584, -48, 8]
const database: Vec3 = [720, -48, 8]
const master: Vec3 = [320, -200, 8]
const stranger: Vec3 = [384, 120, 8]

const outlet = getConsoleFaceCenter(master, "front-y")
const configSpan = 0.06
const hop = 0.04
const requestAt = 0.25
const responseAt = 0.42
const configs = [visitor, provider].map((at, i) => {
  const inlet = getChassisFaceCenter(at, "back-y")
  const points: Vec3[] = [outlet, [outlet[0], -88, outlet[2]], [inlet[0], -88, inlet[2]], inlet]
  return { points, start: 0.06 + i * 0.015, key: getIsoFaceTransform(getChassisFaceCenter(at, "top"), "floor", 24, 28) }
})
const links = [visitor, gateway, provider, database].map((at, i, nodes) => [
  i === 0 ? getTerminalFaceCenter(terminal, "front-x") : getChassisFaceCenter(nodes[i - 1], "front-x"),
  getChassisFaceCenter(at, "back-x"),
])
const strangerPort = getTerminalFaceCenter(stranger, "back-y")
const gateFront = getChassisFaceCenter(gateway, "front-y")
const strangerLink = [strangerPort, gateFront]
const rejected: Vec3[] = [strangerPort, [gateFront[0], gateFront[1] + 12, gateFront[2]]]
const cross = getIsoFaceTransform(getChassisFaceCenter(gateway, "top"), "floor", 0, -22)
const appear = (at: number): SceneStop[] => [[at, { opacity: 0 }], [at + 0.02, { opacity: 1 }]]
</script>

<template>
  <SceneCanvas class="scene-canvas--storyboard" view-box="-72 -48 865 520" :period="10000"
    :label="isEn ? 'Master gives the visitor and provider connectors the same STCP key. The gateway rejects a stranger without opening a public port. The visitor runs psql through both connectors to reach your database on :5432.' : '控制台向访问者和提供方下发同一把 STCP 密钥。网关不开公网端口，陌生人被拒绝。访客通过两端连接器用 psql 访问你的数据库 :5432。'">
    <!-- 动画画幅为顶部落差留出 32 个单位，减少动态时沿用静态画幅。 -->
    <g v-track="[[0, { transform: 'translate(23.34px, 26.82px) scale(0.93525)' }]]">
      <IsoZone v-track="getZoneStops(0)" :at="[0,-56,0]" :width="336" :depth="128" tone="visitor" :label="isEn ? 'Visitor PC' : '访客电脑'" />
      <IsoZone v-track="getZoneStops(0.01)" :at="[352,-72,0]" :width="192" tone="public" :label="isEn ? 'Public' : '公网'" />
      <IsoZone v-track="getZoneStops(0.02)" :at="[560,-72,0]" :width="272" tone="private" :label="isEn ? 'Home LAN' : '家里内网'" />
      <IsoConsole v-track="getDropStops(0)" :at="master" :title="isEn ? 'Console · Master' : '控制台 Master'" :config="isEn ? 'STCP · shared key' : 'STCP · 共享密钥'" :dim-at="0.14" />
      <IsoPort v-track="getDropStops(0)" :at="outlet" plane="wall-x" :lit-at="configs[0].start" />
      <g v-for="cfg in configs" :key="cfg.start">
        <IsoPort :at="cfg.points[3]" plane="wall-x" v-track="getSocketStops(cfg.start + configSpan, 0.02)"
          :lit-at="cfg.start + configSpan" />
        <g v-track="[[0.14,{opacity:1}],[0.17,{opacity:0.55}]]" opacity=".55">
          <IsoCable :points="cfg.points" tone="hi" class="scene-config-link" :draw-at="cfg.start" :draw-span="configSpan" />
        </g>
        <circle v-track="getCablePacketStops(cfg.points, cfg.start, configSpan)" class="scene-packet scene-config-packet" />
      </g>
      <IsoTerminal v-track="getDropStops(0.015)" :at="terminal" command="psql 127.0.0.1:9000" :output="['db=>']" :output-at="responseAt + links.length * hop" />
      <g v-for="(link, i) in links" :key="i">
        <g v-track="getPortPulseStops(requestAt + i * hop, responseAt + (4 - i) * hop)">
          <IsoPort v-track="getDropStops([0.015, 0.015, 0.025, 0.035][i])" :at="link[0]" plane="wall-y" :lit-at="requestAt + i * hop" />
        </g>
        <g v-track="getPortPulseStops(requestAt + (i + 1) * hop, responseAt + (3 - i) * hop)">
          <IsoPort v-track="getSocketStops(0.13, 0.02)" :at="link[1]" plane="wall-y" :ghost="i === 3" :lit-at="i === 3 ? undefined : requestAt + (i + 1) * hop" />
        </g>
        <g v-track="[[0, { '--scene-lo': 'var(--scene-mid)' }]]">
          <IsoCable :points="link" :draw-at="0.07" :draw-span="0.06" :tone="i === 3 ? 'ghost' : 'mid'" />
        </g>
        <g v-track="appear(requestAt + i * hop)"><IsoCable :points="link" tone="hi" class="scene-traffic-link" /></g>
        <IsoPacket :points="link" :at="requestAt + i * hop" :span="hop" class="scene-traffic-packet" />
        <IsoPacket :points="link" :at="responseAt + (3-i) * hop" :span="hop" is-reverse class="scene-traffic-packet" />
        <IsoChassis v-track="getDropStops(0.015)" v-if="i === 0" :at="visitor" kind="node" :role="isEn ? 'Connector' : '连接器'" :detail="isEn ? 'visitor' : '访问者'" :ready-at="configs[0].start + configSpan" />
        <IsoChassis v-track="getDropStops(0.025)" v-else-if="i === 1" :at="gateway" kind="node" :role="isEn ? 'Gateway' : '网关'" />
        <IsoChassis v-track="getDropStops(0.035)" v-else-if="i === 2" :at="provider" kind="node" :role="isEn ? 'Connector' : '连接器'" :detail="isEn ? 'provider' : '提供方'" :ready-at="configs[1].start + configSpan" />
        <IsoChassis v-track="getDropStops(0.035)" v-else :at="database" kind="service" :role="isEn ? 'Your DB :5432' : '你的数据库 :5432'" />
      </g>
      <g v-for="cfg in configs" :key="cfg.key" :transform="cfg.key">
        <g v-track="appear(cfg.start + configSpan)" class="key-mark">
          <circle cx="-6" cy="0" r="4" /><path d="M-2 0H10M6 0V4M10 0V3" />
        </g>
      </g>
      <IsoPort v-track="getDropStops(0.025)" :at="strangerPort" plane="wall-x" ghost />
      <IsoPort v-track="getSocketStops(0.13, 0.02)" :at="gateFront" plane="wall-x" ghost />
      <IsoCable :points="strangerLink" :draw-at="0.07" :draw-span="0.06" tone="ghost" />
      <IsoPacket :points="rejected" :at="0.16" :span="hop" class="scene-traffic-packet" />
      <g :transform="cross"><path v-track="getShowStops(0.208, 0.242, 0.008)" opacity="0" class="deny-mark" d="M-5 -5L5 5M5 -5L-5 5" /></g>
      <IsoTerminal v-track="getDropStops(0.025)" class="stranger" :at="stranger" :command="isEn ? 'Stranger' : '陌生人'" />
    </g>
  </SceneCanvas>
</template>

<style scoped>
.key-mark, .deny-mark { fill: none; stroke: var(--signal); stroke-width: 1.6; stroke-linecap: round; }
.deny-mark { stroke: var(--ink); stroke-width: 2; }
.stranger { --scene-plate: var(--paper-sunken); --scene-edge: var(--scene-mid); }
</style>
