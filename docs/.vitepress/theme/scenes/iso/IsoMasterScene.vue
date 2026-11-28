<script setup lang="ts">
import { computed } from "vue"
import { useData } from "vitepress"
import IsoBrowser, { getBrowserFaceCenter } from "../primitives/IsoBrowser.vue"
import IsoCable, { getCablePacketStops } from "../primitives/IsoCable.vue"
import IsoChassis, { getChassisFaceCenter } from "../primitives/IsoChassis.vue"
import IsoConsole, { getConsoleFaceCenter } from "../primitives/IsoConsole.vue"
import IsoPort from "../primitives/IsoPort.vue"
import IsoZone from "../primitives/IsoZone.vue"
import SceneCanvas from "../primitives/SceneCanvas.vue"
import { project, slabThickness, type IsoPlane, type Vec3 } from "../primitives/iso"
import { easeInOut, getDropStops, getPortPulseStops, getSignalStops, getSocketStops, getZoneStops, vTrack, type SceneStop } from "../primitives/motion"

const { localeIndex } = useData()
const isEn = computed(() => localeIndex.value === "en")

const zones = [
  { at: [0, -104, 0], width: 208, tone: "visitor", zh: "管理员", en: "Admin" },
  { at: [240, -104, 0], width: 240, tone: "public", zh: "控制面", en: "Control plane" },
  { at: [512, -104, 0], width: 128, tone: "private", zh: "节点", en: "Agents" },
] satisfies { at: Vec3; width: number; tone: "visitor" | "public" | "private"; zh: string; en: string }[]

const browserAt: Vec3 = [16, -64, slabThickness]
const masterAt: Vec3 = [256, -16, slabThickness]
const databaseAt: Vec3 = [312, -88, slabThickness]
const databaseDepth = 56
const zoneDepth = 208
const agentDepth = 72

const drawAt = 0.067
const drawSpan = 0.055
const socketSpan = 0.015
const trunkAt = drawAt + drawSpan
const trunkSpan = 0.013
const browserRequest = 0.15
const browserSpan = 0.04
const readAt = browserRequest + browserSpan
const browserReply = 0.225
const agentSpan = 0.06

// 记录插座位置和插头的变色时刻。
function port(at: Vec3, plane: IsoPlane, showAt: number, litAt: number) {
  const [x, y] = project(at)
  const plugStops: SceneStop[] = [
    [litAt, { fill: "var(--scene-edge)" }],
    [litAt + 0.03, { fill: "var(--scene-hi)" }],
  ]
  return { at, plane, showAt, litAt, x, y, plugStops }
}

// 在线路接通时将业务线变为信号蓝。
function getLinkStops(at: number): SceneStop[] {
  return [
    [at, { stroke: "var(--scene-mid)", easing: easeInOut }],
    [at + 0.03, { stroke: "var(--scene-hi)" }],
  ]
}

const apiPorts = [
  port(getBrowserFaceCenter(browserAt, "front-x"), "wall-y", drawAt, browserRequest),
  port(getConsoleFaceCenter(masterAt, "back-x"), "wall-y", trunkAt, readAt),
]
const databasePorts = [
  port(getConsoleFaceCenter(masterAt, "back-y"), "wall-x", drawAt, readAt),
  port(getChassisFaceCenter(databaseAt, "front-y", databaseDepth), "wall-x", trunkAt, readAt),
]
const [browserPort, masterApiPort] = apiPorts
const apiX = (zones[0].at[0] + zones[0].width + zones[1].at[0]) / 2
const apiLink: Vec3[] = [
  browserPort.at,
  [apiX, browserPort.at[1], browserPort.at[2]],
  [apiX, masterApiPort.at[1], masterApiPort.at[2]],
  masterApiPort.at,
]
const databaseLink = databasePorts.map(socket => socket.at)
const consoleBackPorts = [...apiPorts, ...databasePorts]

const rpcPort = port(getConsoleFaceCenter(masterAt, "front-x"), "wall-y", trunkAt + trunkSpan, 0.34)
const forkX = (zones[1].at[0] + zones[1].width + zones[2].at[0]) / 2
const [, rpcY, rpcZ] = rpcPort.at
const trunkEnd: Vec3 = [forkX - 16, rpcY, rpcZ]
const agentPositions = [
  { at: [528, -80, slabThickness], dropAt: 0.026, request: 0.28, reply: 0.35, zh: "公网", en: "Public" },
  { at: [528, 8, slabThickness], dropAt: 0.032, request: 0.295, reply: 0.365, zh: "家里", en: "Home" },
] satisfies { at: Vec3; dropAt: number; request: number; reply: number; zh: string; en: string }[]
const agents = agentPositions.map(agent => {
  const inlet = getChassisFaceCenter(agent.at, "back-x", agentDepth)
  const elbows: Vec3[] = [[forkX, inlet[1], inlet[2]], [forkX, rpcY, rpcZ]]
  const points = [inlet, ...elbows, rpcPort.at]
  return {
    ...agent,
    socket: port(inlet, "wall-y", drawAt, agent.reply + agentSpan),
    branch: [inlet, ...elbows, trunkEnd],
    points,
  }
})
const rpcPorts = [rpcPort, ...agents.map(agent => agent.socket)]
</script>

<template>
  <SceneCanvas class="scene-canvas--storyboard" view-box="-99 -70 753 454" :period="10000"
    :label="isEn
      ? 'The administrator opens the Master console on port 9881. Master reads its configuration from SQLite or MySQL. Both agents connect to Master on port 9882.'
      : '管理员通过 9881 访问 Master 控制台。Master 从 SQLite 或 MySQL 读取配置。两台 agent 通过 9882 主动连接 Master。'"
  >
    <!-- 搭建时为落下的底板留出空间。 -->
    <g v-track="[[0, { transform: 'translate(11.1px, 15.36px) scale(0.96)' }]]">
      <IsoZone v-for="(zone, index) in zones" :key="zone.tone" v-track="getZoneStops(index * 0.009)"
        :at="zone.at" :width="zone.width" :depth="zoneDepth" :tone="zone.tone" :label="isEn ? zone.en : zone.zh" />

      <IsoBrowser v-track="getDropStops(0.021, 0.034)" :at="browserAt" address=":9881" :load-at="browserReply + browserSpan" />
      <IsoChassis v-track="getDropStops(0.023, 0.034)" :at="databaseAt" :depth="databaseDepth" kind="node"
        :role="isEn ? 'Database' : '数据库'" detail="SQLite / MySQL" />

      <g v-for="socket in consoleBackPorts" :key="socket.x" v-track="getPortPulseStops(socket.litAt, browserReply)">
        <IsoPort v-track="getSocketStops(socket.showAt, socketSpan)" :at="socket.at" :plane="socket.plane" :lit-at="socket.litAt" />
      </g>
      <g v-track="getLinkStops(readAt)" stroke="var(--scene-hi)">
        <IsoCable :points="apiLink" :draw-at="drawAt" :draw-span="drawSpan" style="stroke: inherit" />
      </g>
      <IsoCable :points="databaseLink" :draw-at="drawAt" :draw-span="drawSpan" tone="mid" />
      <g v-track="getSignalStops(readAt, browserReply, 0.012)" opacity="0">
        <IsoCable :points="databaseLink" tone="hi" class="scene-traffic-link" />
      </g>
      <g v-for="socket in consoleBackPorts" :key="socket.x"
        v-track="getSocketStops(socket.showAt, socketSpan)" class="scene-port--lit">
        <circle v-track="socket.plugStops" class="scene-port-plug" :cx="socket.x" :cy="socket.y" r="1.5" />
      </g>
      <circle v-track="getCablePacketStops(apiLink, browserRequest, browserSpan)" class="scene-packet" r="2.2" />
      <circle v-track="getCablePacketStops([...apiLink].reverse(), browserReply, browserSpan)" class="scene-packet" r="2.2" />

      <IsoConsole v-track="getDropStops(0.023, 0.034)" :at="masterAt" title="Master" config="API :9881 · RPC :9882" :dim-at="1" />

      <g v-track="getPortPulseStops(rpcPort.litAt, agents[1].reply)">
        <IsoPort v-track="getSocketStops(rpcPort.showAt, socketSpan)" :at="rpcPort.at" :plane="rpcPort.plane" :lit-at="rpcPort.litAt" />
      </g>
      <IsoPort v-for="agent in agents" :key="agent.zh" v-track="getSocketStops(agent.socket.showAt, socketSpan)"
        :at="agent.socket.at" :plane="agent.socket.plane" :lit-at="agent.socket.litAt" />
      <g v-track="getLinkStops(rpcPort.litAt)" stroke="var(--scene-hi)">
        <IsoCable v-for="agent in agents" :key="agent.zh" :points="agent.branch" :draw-at="drawAt" :draw-span="drawSpan" style="stroke: inherit" />
        <IsoCable :points="[trunkEnd, rpcPort.at]" :draw-at="trunkAt" :draw-span="trunkSpan" style="stroke: inherit" />
      </g>
      <g v-for="socket in rpcPorts" :key="socket.x" v-track="getSocketStops(socket.showAt, socketSpan)" class="scene-port--lit">
        <circle v-track="socket.plugStops" class="scene-port-plug" :cx="socket.x" :cy="socket.y" r="1.5" />
      </g>
      <g v-for="agent in agents" :key="agent.zh">
        <circle v-track="getCablePacketStops(agent.points, agent.request, agentSpan)" class="scene-packet" r="2.2" />
        <circle v-track="getCablePacketStops([...agent.points].reverse(), agent.reply, agentSpan)" class="scene-packet" r="2.2" />
        <IsoChassis v-track="getDropStops(agent.dropAt, 0.034)" :at="agent.at" :depth="agentDepth" kind="node"
          role="agent" :detail="isEn ? agent.en : agent.zh" :ready-at="agent.reply + agentSpan" />
      </g>
    </g>
  </SceneCanvas>
</template>
