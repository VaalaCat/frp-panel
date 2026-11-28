<script setup lang="ts">
import { computed } from "vue"
import { useData } from "vitepress"
import IsoCable, { getCablePacketStops } from "../primitives/IsoCable.vue"
import IsoChassis, { chassisSize, getChassisFaceCenter } from "../primitives/IsoChassis.vue"
import IsoConsole, { getConsoleFaceCenter } from "../primitives/IsoConsole.vue"
import IsoPort from "../primitives/IsoPort.vue"
import IsoTerminal, { getTerminalFaceCenter } from "../primitives/IsoTerminal.vue"
import IsoZone from "../primitives/IsoZone.vue"
import SceneCanvas from "../primitives/SceneCanvas.vue"
import { getIsoPrism, project, slabThickness, type Vec3 } from "../primitives/iso"
import { easeSpring, getCaptionStops, getDropStops, getLightStops, getPortPulseStops, getSocketStops, vTrack, type SceneStop } from "../primitives/motion"

const props = defineProps<{ layout?: "wide" | "narrow" }>()
const { localeIndex } = useData()
const isEn = computed(() => localeIndex.value === "en")
const workerDepth = 48
const deployAt = 0.16
const drawSpan = 0.06
const readyAt = deployAt + drawSpan
const requestAt = 0.365
const hop = 0.04
const executeAt = requestAt + 2 * hop
const respondAt = 0.49
const resultAt = respondAt + 2 * hop
const result = '200 {"ok":true}'

const configDim: SceneStop[] = [[0.27, { opacity: 1 }], [0.31, { opacity: 0.55 }]]
const execution: SceneStop[] = [
  [executeAt, { opacity: 0, strokeWidth: 1, easing: easeSpring }],
  [executeAt + 0.012, { opacity: 1, strokeWidth: 2.5 }],
  [respondAt, { opacity: 0, strokeWidth: 1 }],
]

const scene = computed(() => {
  const compact = props.layout === "narrow"
  // 窄屏沿纵向错开三块底板，控制台位于网关右后方。
  const visitorY = compact ? -56 : 0
  const gatewayY = compact ? 168 : 0
  const workerY = compact ? 288 : 0
  const zones = [
    { tone: "visitor", at: [0, visitorY + 16, 0], width: 208, label: isEn.value ? "Caller" : "访问者" },
    { tone: "public", at: [240, gatewayY, 0], width: 128, label: isEn.value ? "Public" : "公网" },
    { tone: "private", at: [400, workerY, 0], width: 208, label: isEn.value ? "Nodes" : "节点" },
  ] satisfies { tone: "visitor" | "public" | "private"; at: Vec3; width: number; label: string }[]
  const terminal: Vec3 = [16, visitorY + 24, slabThickness]
  const master: Vec3 = compact ? [232, -8, slabThickness] : [208, -144, slabThickness]
  const consoleLight = project([master[0] + 12, master[1] + 12, master[2] + slabThickness])
  const gateway: Vec3 = [256, gatewayY + 24, slabThickness]
  const workers: Vec3[] = [[416, workerY + 80, slabThickness], [480, workerY + 8, slabThickness]]

  // 三路从同一横梁直入背面中心，前排分支与后排 Worker 相距 16。
  const outlet = getConsoleFaceCenter(master, "front-y")
  const z = outlet[2]
  const busY = (outlet[1] + gatewayY) / 2
  const inlets = [
    getChassisFaceCenter(gateway, "back-y"),
    ...workers.map(at => getChassisFaceCenter(at, "back-y", workerDepth)),
  ]
  const config = inlets.map((inlet): Vec3[] => [
    outlet, [outlet[0], busY, z], [inlet[0], busY, z], inlet,
  ])

  const callerPort = getTerminalFaceCenter(terminal, "front-x")
  const gatewayIn = getChassisFaceCenter(gateway, "back-x")
  const gatewayOut = getChassisFaceCenter(gateway, "front-x")
  const workerIn = getChassisFaceCenter(workers[0], "back-x", workerDepth)
  const ingress: Vec3[] = compact
    ? [callerPort, [224, callerPort[1], z], [224, gatewayIn[1], z], gatewayIn]
    : [callerPort, gatewayIn]
  const invocation: Vec3[] = [gatewayOut, [384, gatewayOut[1], z], [384, workerIn[1], z], workerIn]
  const links = [ingress, invocation].map((points, index) => ({
    points,
    draw: 0.275 + index * 0.01,
    request: requestAt + index * hop,
    response: respondAt + (1 - index) * hop,
  }))
  const outline = getIsoPrism("floor", workers[0], [chassisSize[0], workerDepth, slabThickness], 8).silhouette
  return { viewBox: compact ? "-96 -70 496 616" : "-130 -42 670 444", consoleLight, zones, terminal, master, gateway, workers, outlet, config, links, outline }
})
</script>

<template>
  <SceneCanvas class="scene-canvas--storyboard" :view-box="scene.viewBox" :period="10000"
    :label="isEn
      ? 'Master configures the gateway and deploys entry.js to two Worker nodes at once. A terminal calls /hello through the gateway. Node 1 returns HTTP 200 and JSON while node 2 stays ready.'
      : 'Master 配置网关，同时把 entry.js 下发给两台 Worker 节点。终端经网关调用 /hello，节点 1 返回 HTTP 200 和 JSON，节点 2 保持就绪。'">
    <IsoZone v-for="zone in scene.zones" :key="zone.tone" v-track="getDropStops(0.01)"
      :at="zone.at" :width="zone.width" :depth="zone.tone === 'visitor' ? 128 : undefined" :tone="zone.tone" :label="zone.label" />
    <g v-track="getDropStops(0.025)">
      <IsoConsole :at="scene.master" :dim-at="0.27"
        :title="isEn ? 'Console · Master' : '控制台 Master'" config="entry.js" />
      <ellipse v-track="getLightStops(deployAt)" class="scene-light" :cx="scene.consoleLight[0]" :cy="scene.consoleLight[1]" rx="3.6" ry="2.1" />
    </g>

    <IsoPort v-track="getSocketStops(0.095)" :at="scene.outlet" plane="wall-x" :lit-at="deployAt" />
    <IsoPort v-for="(points, i) in scene.config" :key="i" v-track="getSocketStops(0.11)"
      :at="points[points.length - 1]" plane="wall-x" :lit-at="readyAt" />
    <g v-track="configDim" opacity=".55">
      <IsoCable v-for="(points, i) in scene.config" :key="i" :points="points" tone="hi" class="scene-config-link"
        :draw-at="deployAt" :draw-span="drawSpan" />
    </g>
    <circle v-for="(points, i) in scene.config" :key="i" v-track="getCablePacketStops(points, deployAt, drawSpan)"
      class="scene-packet scene-config-packet" />

    <IsoTerminal v-track="getDropStops(0.035)" :at="scene.terminal" command="curl api.example.com/hello"
      :output="[result]" :output-at="resultAt" />
    <IsoChassis v-track="getDropStops(0.04)" :at="scene.gateway" kind="node" :ready-at="readyAt"
      :role="isEn ? 'Gateway' : '网关'" detail="frps" />
    <IsoChassis v-for="(at, i) in scene.workers" :key="i" v-track="getDropStops(0.045)" :at="at" kind="node"
      :depth="workerDepth" :ready-at="readyAt" role="Worker" :detail="isEn ? `Node ${i + 1}` : `节点 ${i + 1}`" />

    <g v-for="(link, i) in scene.links" :key="i">
      <g v-track="getSocketStops(0.23)">
        <g v-track="getPortPulseStops(link.request, link.response + hop)">
          <IsoPort :at="link.points[0]" plane="wall-y" :lit-at="link.request" />
        </g>
      </g>
      <g v-track="getSocketStops(0.23)">
        <g v-track="getPortPulseStops(link.request + hop, link.response)">
          <IsoPort :at="link.points[link.points.length - 1]" plane="wall-y" :lit-at="link.request + hop" />
        </g>
      </g>
      <IsoCable :points="link.points" tone="hi" class="scene-traffic-link" :draw-at="link.draw" :draw-span="drawSpan" />
      <circle v-track="getCablePacketStops(link.points, link.request, hop)" class="scene-packet scene-traffic-packet" />
      <circle v-track="getCablePacketStops([...link.points].reverse(), link.response, hop)" class="scene-packet scene-traffic-packet" />
    </g>
    <path v-track="execution" class="worker-execution" :d="scene.outline" opacity="0" />

    <template v-if="layout === 'narrow'" #caption>
      <p v-track="getCaptionStops(0, requestAt)" class="scene-caption" style="opacity: 0">
        {{ isEn ? 'Master deploys entry.js to both nodes.' : 'Master 同时向两台节点下发 entry.js。' }}
      </p>
      <p v-track="getCaptionStops(requestAt, resultAt)" class="scene-caption" style="opacity: 0">
        {{ isEn ? 'GET /hello → Gateway → Node 1' : 'GET /hello → 网关 → 节点 1' }}
      </p>
      <p v-track="getCaptionStops(resultAt, 1)" class="scene-caption">{{ isEn ? 'Node 1' : '节点 1' }} → {{ result }}</p>
    </template>
  </SceneCanvas>
</template>

<style scoped>
.worker-execution {
  fill: none;
  stroke: var(--scene-hi);
  stroke-linejoin: round;
}
</style>
