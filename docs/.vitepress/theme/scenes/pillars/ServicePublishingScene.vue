<script setup lang="ts">
import { computed } from "vue"
import { useData } from "vitepress"
import IsoBrowser, { getBrowserFaceCenter } from "../primitives/IsoBrowser.vue"
import IsoCable, { getCablePacketStops } from "../primitives/IsoCable.vue"
import IsoChassis, { getChassisFaceCenter } from "../primitives/IsoChassis.vue"
import IsoConsole, { getConsoleFaceCenter } from "../primitives/IsoConsole.vue"
import IsoFaceText from "../primitives/IsoFaceText.vue"
import IsoPort from "../primitives/IsoPort.vue"
import IsoSlab from "../primitives/IsoSlab.vue"
import IsoTerminal, { getTerminalFaceCenter } from "../primitives/IsoTerminal.vue"
import SceneCanvas from "../primitives/SceneCanvas.vue"
import { project, slabThickness, type Vec3 } from "../primitives/iso"
import { getDropStops, getLightStops, getPortPulseStops, getSocketStops, vTrack, type SceneStop } from "../primitives/motion"

const props = defineProps<{ layout?: "wide" | "narrow" }>()
const { localeIndex } = useData()
const isEn = computed(() => localeIndex.value === "en")

const period = 11000
const drawSpan = 0.055
const configAt = 0.13
const readyAt = configAt + drawSpan
const hop = 0.036
const httpAt = 0.32
const sshAt = httpAt + 0.3 / 11
const replyDelay = 0.018
const httpResult = httpAt + 6 * hop + replyDelay
const sshResult = sshAt + 6 * hop + replyDelay
const dimConfig: SceneStop[] = [[readyAt, { opacity: 1 }], [readyAt + 0.04, { opacity: 0.55 }]]

// 两端先沿 x 轴进出接口，再在空隙中央沿 y 轴合流或分流。
function connect(from: Vec3, to: Vec3): Vec3[] {
  if (from[1] === to[1]) return [from, to]
  const forkX = (from[0] + to[0]) / 2
  return [from, [forkX, from[1], from[2]], [forkX, to[1], to[2]], to]
}

const scene = computed(() => {
  const narrow = props.layout === "narrow"
  const publicY = narrow ? 200 : 0
  const privateY = narrow ? 360 : 0
  const zoneDepth = narrow ? 160 : 264
  const nodeY = narrow ? 16 : 88
  const siteY = narrow ? 16 : 48
  const shellY = narrow ? 88 : 160
  const serviceDepth = narrow ? 56 : 64
  const browser: Vec3 = [16, 8, slabThickness]
  const terminal: Vec3 = [16, 152, slabThickness]
  const gateway: Vec3 = [248, publicY + nodeY, slabThickness]
  const connector: Vec3 = [400, privateY + nodeY, slabThickness]
  const consoleAt: Vec3 = [narrow ? 224 : 256, publicY - 144, slabThickness]
  const consoleLight = project([consoleAt[0] + 12, consoleAt[1] + 12, consoleAt[2] + slabThickness])
  const services = [
    { at: [560, privateY + siteY, slabThickness] as Vec3, role: isEn.value ? "Your site" : "你的网站", port: ":8080" },
    { at: [560, privateY + shellY, slabThickness] as Vec3, role: isEn.value ? "Your SSH" : "你的 SSH", port: ":22" },
  ]
  const zones: { at: Vec3; size: Vec3; tone: string; label: string }[] = [
    { at: [0, 0, 0], size: [208, 272, slabThickness], tone: "visitor", label: isEn.value ? "Visitors" : "访问者" },
    { at: [224, publicY, 0], size: [144, zoneDepth, slabThickness], tone: "public", label: isEn.value ? "Public" : "公网" },
    { at: [384, privateY, 0], size: [288, zoneDepth, slabThickness], tone: "private", label: isEn.value ? "Home LAN" : "家里内网" },
  ]
  const configOut = getConsoleFaceCenter(consoleAt, "front-y")
  const configY = publicY - 24
  const nodes = [
    { at: gateway, role: isEn.value ? "frps gateway" : "frps 网关" },
    { at: connector, role: isEn.value ? "frpc connector" : "frpc 连接器" },
  ]
  const config = nodes.map(node => {
    const inlet = getChassisFaceCenter(node.at, "back-y")
    return { inlet, points: [configOut, [configOut[0], configY, configOut[2]], [inlet[0], configY, inlet[2]], inlet] as Vec3[] }
  })

  const gatewayIn = getChassisFaceCenter(gateway, "back-x")
  const gatewayOut = getChassisFaceCenter(gateway, "front-x")
  const connectorIn = getChassisFaceCenter(connector, "back-x")
  const connectorOut = getChassisFaceCenter(connector, "front-x")
  const clients = [getBrowserFaceCenter(browser, "front-x"), getTerminalFaceCenter(terminal, "front-x")]
  const servers = services.map(service => getChassisFaceCenter(service.at, "back-x", serviceDepth))
  const ingress = clients.map(client => connect(client, gatewayIn))
  const trunk = connect(gatewayOut, connectorIn)
  const branches = servers.map(server => connect(connectorOut, server))
  const cables = [...ingress, trunk, ...branches]
  const packets = [httpAt, sshAt].flatMap((start, i) =>
    [ingress[i], trunk, branches[i]].flatMap((points, step) => [
      getCablePacketStops(points, start + step * hop, hop),
      getCablePacketStops([...points].reverse(), start + (5 - step) * hop + replyDelay, hop),
    ]),
  )
  const sockets = [
    { at: clients[0], request: httpAt, response: httpResult },
    { at: clients[1], request: sshAt, response: sshResult },
    { at: gatewayIn, request: httpAt + hop, response: httpResult - hop },
    { at: gatewayOut, request: httpAt + hop, response: httpResult - hop },
    { at: connectorIn, request: httpAt + 2 * hop, response: httpResult - 2 * hop },
    { at: connectorOut, request: httpAt + 2 * hop, response: httpResult - 2 * hop },
    ...servers.map((at, i) => ({
      at, request: (i ? sshAt : httpAt) + 3 * hop, response: (i ? sshAt : httpAt) + 3 * hop + replyDelay,
    })),
  ]
  return { consoleLight, browser, terminal, consoleAt, services, serviceDepth, zones, nodes, configOut, config, cables, trunk, packets, sockets }
})
</script>

<template>
  <SceneCanvas class="scene-canvas--storyboard"
    :view-box="layout === 'narrow' ? '-248 -53 586 666' : '-248 -53 842 538'"
    :period="period" :label="isEn
      ? 'Master configures the gateway and one connector. The browser reaches your website on port 8080 over HTTP, while SSH on public port 2222 reaches your SSH server on port 22 through the same connector.'
      : 'Master 配置公网网关和一个内网连接器。浏览器通过 HTTP 打开你在 8080 端口的网站，终端通过公网 2222 端口访问你的 SSH 22 端口；两路请求共用同一个连接器。'">
    <g v-for="zone in scene.zones" :key="zone.tone" v-track="getDropStops(0.008)"
      class="iso-zone" :class="`iso-zone--${zone.tone}`">
      <IsoSlab :at="zone.at" :size="zone.size" :radius="8" />
      <IsoFaceText :at="zone.at" :size="zone.size" :text="zone.label" :font-size="9" :v="zone.size[1] / 2 - 12" tone="muted" />
    </g>

    <g v-track="getDropStops(0.018)">
      <IsoConsole :at="scene.consoleAt" :title="isEn ? 'Master console' : '控制台 Master'" config="HTTP + TCP" :dim-at="readyAt" />
      <ellipse v-track="getLightStops(configAt)" class="scene-light" :cx="scene.consoleLight[0]" :cy="scene.consoleLight[1]" rx="3.6" ry="2.1" />
    </g>
    <g v-track="getSocketStops(0.078)">
      <IsoPort :at="scene.configOut" plane="wall-x" :lit-at="configAt" />
    </g>
    <g v-for="(link, i) in scene.config" :key="i">
      <g v-track="getSocketStops(0.078)">
        <IsoPort :at="link.inlet" plane="wall-x" :lit-at="readyAt" />
      </g>
      <g v-track="dimConfig">
        <IsoCable :points="link.points" tone="hi" class="scene-config-link" :draw-at="configAt" :draw-span="drawSpan" />
      </g>
      <circle v-track="getCablePacketStops(link.points, configAt, drawSpan)" class="scene-packet scene-config-packet" />
    </g>

    <g v-for="(node, i) in scene.nodes" :key="i" v-track="getDropStops(0.025)">
      <IsoChassis kind="node" :at="node.at" :role="node.role" :ready-at="readyAt" />
    </g>
    <g v-for="service in scene.services" :key="service.port" v-track="getDropStops(0.038)">
      <IsoChassis kind="service" :at="service.at" :depth="scene.serviceDepth" :role="service.role" :detail="service.port" />
    </g>
    <g v-track="getDropStops(0.052)">
      <IsoBrowser :at="scene.browser" address="app.example.com" :load-at="httpResult + 0.016" />
      <IsoTerminal :at="scene.terminal" command="ssh -p 2222 gw" :output="['user@home:~$']" :output-at="sshResult" />
    </g>

    <g v-for="(socket, i) in scene.sockets" :key="i" v-track="getSocketStops(0.094)">
      <g v-track="getPortPulseStops(socket.request, socket.response)">
        <IsoPort :at="socket.at" plane="wall-y" :ghost="i >= 6" :lit-at="i >= 6 ? undefined : socket.request" />
      </g>
    </g>
    <IsoCable v-for="(cable, i) in scene.cables" :key="i" :points="cable" :tone="i === 2 ? 'mid' : 'hi'"
      :class="{ 'scene-traffic-link': i !== 2 }" :draw-at="readyAt + 0.015" :draw-span="drawSpan" />
    <g v-track="[[httpAt + hop - 0.02, { opacity: 0 }], [httpAt + hop, { opacity: 1 }]]">
      <IsoCable :points="scene.trunk" tone="hi" class="scene-traffic-link" />
    </g>
    <circle v-for="(packet, i) in scene.packets" :key="i" v-track="packet" class="scene-packet scene-traffic-packet" />

    <template v-if="layout === 'narrow'" #caption>
      <p class="publishing-caption">{{ isEn ? 'Gateway → one connector' : '网关 → 同一个连接器' }}<br>{{ isEn ? 'HTTP → your site :8080' : 'HTTP → 你的网站 :8080' }}<br>{{ isEn ? 'TCP :2222 → your SSH :22' : 'TCP :2222 → 你的 SSH :22' }}</p>
    </template>
  </SceneCanvas>
</template>

<style scoped>
.publishing-caption {
  margin: 0;
  color: var(--ink-soft);
  font: 0.8125rem/1.6 var(--font-code);
}
</style>
