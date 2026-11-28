<script setup lang="ts">
import { computed } from "vue"
import { useData } from "vitepress"
import IsoCable, { getCablePacketStops } from "../primitives/IsoCable.vue"
import IsoChassis, { chassisSize, getChassisFaceCenter } from "../primitives/IsoChassis.vue"
import IsoConsole, { getConsoleFaceCenter } from "../primitives/IsoConsole.vue"
import IsoFaceText from "../primitives/IsoFaceText.vue"
import IsoPort from "../primitives/IsoPort.vue"
import IsoSlab from "../primitives/IsoSlab.vue"
import IsoTunnelLock from "../primitives/IsoTunnelLock.vue"
import IsoZone, { zoneDepth } from "../primitives/IsoZone.vue"
import SceneCanvas from "../primitives/SceneCanvas.vue"
import { getIsoFaceTransform, getIsoFaceCenter, project, slabThickness, type IsoPlane, type Vec3 } from "../primitives/iso"
import { getCaptionStops, getDropStops, getLightStops, getShowStops, getSocketStops, vTrack, type SceneStop } from "../primitives/motion"

const props = defineProps<{ layout?: "wide" | "narrow" }>()
const { localeIndex } = useData()
const isEn = computed(() => localeIndex.value === "en")
const cloudZoneSize: Vec3 = [128, zoneDepth, slabThickness]
const configAt = 0.11
const drawSpan = 0.06
const readyAt = configAt + drawSpan
const directAt = 0.345
const failedAt = 0.385
const replyAt = 0.65
const hopSpan = 0.04

const dimConfig: SceneStop[] = [[0.27, { opacity: 1 }], [0.32, { opacity: 0.42 }]]
const directVisible: SceneStop[] = [[failedAt, { opacity: 1 }], [failedAt + 0.035, { opacity: 0 }]]
const failoverVisible = getShowStops(failedAt + 0.035, 1, 0.035)

const mesh = computed(() => {
  const narrow = props.layout === "narrow"
  const a: Vec3 = [0, 0, slabThickness]
  const b: Vec3 = [narrow ? 192 : 224, 0, slabThickness]
  const c: Vec3 = [b[0] / 2, narrow ? -200 : -208, slabThickness]
  const master: Vec3 = [c[0] + 128, c[1] - 64, slabThickness]
  const consoleLight = project([master[0] + 12, master[1] + 12, master[2] + slabThickness])
  const outlet = getConsoleFaceCenter(master, "front-y")
  const nodes = [
    { id: "A", at: a, place: isEn.value ? "Office" : "公司", tone: "visitor" },
    { id: "B", at: b, place: isEn.value ? "Home" : "家里", tone: "private" },
    { id: "C", at: c, place: isEn.value ? "Cloud server" : "云服务器", tone: "public" },
  ] as const
  const aBack = getChassisFaceCenter(a, "back-y")
  const bRear = getChassisFaceCenter(b, "back-y")
  const cFront = getChassisFaceCenter(c, "front-y")
  // 云底板前沿至前排底板后沿的空隙中，C 走靠云的一侧，A 由 B 的配置干线向左分出。
  const cloudLane = c[1] + 136 + 8
  const homeLane = cloudLane + 8
  const officeLane = -32
  const atLane = (port: Vec3, y: number): Vec3 => [port[0], y, port[2]]
  const toHome = [outlet, atLane(outlet, homeLane), atLane(bRear, homeLane)]
  const configs: Vec3[][] = [
    [...toHome, atLane(bRear, officeLane), atLane(aBack, officeLane), aBack],
    [...toHome, bRear],
    [outlet, atLane(outlet, cloudLane), atLane(cFront, cloudLane), cFront],
  ]
  const peers = nodes.map((node, index) => {
    const zone: Vec3 = [node.at[0] - 16, node.at[1] - 24, 0]
    return { ...node, zone, config: configs[index], ip: `10.10.0.${index + 1}`, drop: 0.01 + index * 0.012 }
  })

  // A、B 正对的侧面构成直连；两条后行路线沿对称支路汇合在 C 朝前的同一插座。
  const aFront = getChassisFaceCenter(a, "front-x")
  const bBack = getChassisFaceCenter(b, "back-x")
  const direct = [aFront, bBack]
  const relayY = narrow ? -40 : -48
  const toRelay = (from: Vec3): Vec3[] => [
    from, [from[0], relayY, from[2]], [cFront[0], relayY, cFront[2]], cFront,
  ]
  const first = toRelay(aBack)
  const second = toRelay(bRear).reverse()

  // 每把锁占据隧道中央的一小段直线；圆角、配置包、请求和回包都使用同一条路径。
  const tunnels = [
    { id: "direct", points: direct, leg: 0, draw: 0.205, traffic: directAt },
    { id: "ac", points: first, leg: 1, draw: 0.215, traffic: 0.445 },
    { id: "cb", points: second, leg: 1, draw: 0.225, traffic: 0.485 },
  ].map(tunnel => {
    const from = tunnel.points[tunnel.leg]
    const to = tunnel.points[tunnel.leg + 1]
    const mid: Vec3 = [(from[0] + to[0]) / 2, (from[1] + to[1]) / 2, from[2]]
    const dx = Math.sign(to[0] - from[0]) * 8
    const dy = Math.sign(to[1] - from[1]) * 8
    const lockFrom: Vec3 = [mid[0] - dx, mid[1] - dy, mid[2]]
    const lockTo: Vec3 = [mid[0] + dx, mid[1] + dy, mid[2]]
    return { ...tunnel, mid, lockFrom, lockTo }
  })
  const ports: { at: Vec3; plane: IsoPlane; config?: boolean; frontOf?: string }[] = [
    { at: aFront, plane: "wall-y", frontOf: "A" }, { at: bBack, plane: "wall-y" },
    { at: cFront, plane: "wall-x", config: true, frontOf: "C" },
    { at: aBack, plane: "wall-x", config: true }, { at: bRear, plane: "wall-x", config: true },
  ]
  const stopped = [aFront, tunnels[0].mid]
  const packets = [
    { tunnel: "direct", points: stopped, at: directAt }, { tunnel: "ac", points: first, at: 0.445 }, { tunnel: "cb", points: second, at: 0.485 },
    { tunnel: "cb", points: [...second].reverse(), at: 0.57 }, { tunnel: "ac", points: [...first].reverse(), at: 0.61 },
  ]
  // 机箱先于其前侧插座和线缆绘制；另一端的机箱随后遮住背面的端点。
  const cableLayers = [["ac", "cb"], ["direct"], []]
  const [office, home, cloud] = peers
  const layers = [cloud, office, home].map((peer, index) => ({
    peer,
    ports: ports.filter(port => port.frontOf === peer.id),
    tunnels: tunnels.filter(tunnel => cableLayers[index].includes(tunnel.id)).map(tunnel => ({
      ...tunnel, packets: packets.filter(packet => packet.tunnel === tunnel.id),
    })),
  }))
  return { consoleLight, peers, master, outlet, layers, backPorts: ports.filter(port => !port.frontOf), cross: project(tunnels[0].mid),
    reply: getIsoFaceTransform(getIsoFaceCenter(a, chassisSize, "top"), "floor", 28, -27) }
})
</script>

<template>
  <SceneCanvas class="scene-canvas--storyboard" :period="10000"
    :view-box="layout === 'narrow' ? '-140 -122 752 352' : '-140 -118 772 364'"
    :label="isEn
      ? 'Master sets up WireGuard on office A, home B and cloud relay C. The direct request fails. A retries through C, B replies through C, and A receives the reply.'
      : 'Master 为公司 A、家里 B 和云中继 C 配置 WireGuard。直连失败后，A 的请求自动改走 C 到达 B，应答也经 C 返回 A。'">
    <template v-for="peer in mesh.peers" :key="peer.id">
      <g v-if="peer.id === 'C'" v-track="getDropStops(peer.drop)" class="iso-zone iso-zone--public">
        <IsoSlab :at="peer.zone" :size="cloudZoneSize" :radius="8" />
        <IsoFaceText :at="peer.zone" :size="cloudZoneSize" :text="peer.place" :font-size="9" :u="32"
          :v="zoneDepth / 2 - 14" tone="muted" />
      </g>
      <IsoZone v-else v-track="getDropStops(peer.drop)" :at="peer.zone" :width="128" :tone="peer.tone" :label="peer.place" />
    </template>
    <g v-track="getDropStops(0.02)">
      <IsoConsole :at="mesh.master" :dim-at="0.28"
        :title="isEn ? 'Console · Master' : '控制台 Master'" config="WireGuard" />
      <ellipse v-track="getLightStops(configAt)" class="scene-light" :cx="mesh.consoleLight[0]" :cy="mesh.consoleLight[1]" rx="3.6" ry="2.1" />
    </g>
    <IsoPort v-track="getSocketStops(0.075)" :at="mesh.outlet" plane="wall-x" :lit-at="configAt" />
    <IsoPort v-for="port in mesh.backPorts" :key="port.at.join(',')" v-track="getSocketStops(port.config ? 0.075 : readyAt)"
      :at="port.at" :plane="port.plane" :lit-at="readyAt" />
    <g v-for="{ peer, ports, tunnels } in mesh.layers" :key="peer.id">
      <g v-track="getDropStops(peer.drop + 0.015)">
        <IsoChassis :at="peer.at" kind="node" :ready-at="readyAt"
          :role="peer.id === 'C' ? (isEn ? 'C · Relay' : 'C · 中继') : peer.id" />
        <IsoFaceText v-track="getShowStops(readyAt + 0.025, 1, 0.025)" :at="peer.at" :size="chassisSize"
          :text="peer.ip" :font-size="layout === 'narrow' ? 12 : 10" :v="16" tone="hi" />
      </g>
      <IsoPort v-for="port in ports" :key="port.at.join(',')" v-track="getSocketStops(port.config ? 0.075 : readyAt)"
        :at="port.at" :plane="port.plane" :lit-at="readyAt" />
      <g v-if="peer.id === 'C'" v-track="dimConfig" opacity=".55">
        <g v-for="node in mesh.peers" :key="node.id">
          <IsoCable :points="node.config" tone="hi" class="scene-config-link" :draw-at="configAt" :draw-span="drawSpan" />
          <circle v-track="getCablePacketStops(node.config, configAt, drawSpan)" class="scene-packet scene-config-packet" />
        </g>
      </g>
      <g v-for="tunnel in tunnels" :key="tunnel.id" :data-tunnel="tunnel.id">
        <g :opacity="tunnel.id === 'direct' ? 0 : 1" v-track="tunnel.id === 'direct' ? directVisible : []">
          <IsoCable :points="tunnel.points" tone="mid" class="mesh-tunnel" :draw-at="tunnel.draw" :draw-span="drawSpan" />
          <g v-track="getShowStops(tunnel.traffic + 0.018, 1, 0.018)">
            <IsoCable :points="tunnel.points" tone="hi" class="mesh-tunnel" />
          </g>
          <g v-track="getSocketStops(tunnel.draw + drawSpan)">
            <IsoTunnelLock :from="tunnel.lockFrom" :to="tunnel.lockTo" :ready-at="tunnel.draw + drawSpan" :traffic-at="tunnel.traffic" />
          </g>
        </g>
        <g v-if="tunnel.id === 'direct'" v-track="failoverVisible">
          <IsoCable :points="tunnel.points" tone="ghost" />
          <g v-track="getDropStops(failedAt, 0.04, 12)">
            <g :transform="`translate(${mesh.cross.join(' ')})`" class="mesh-blocked">
              <circle r="6" /><path d="M-2.6 -2.6 2.6 2.6 M-2.6 2.6 2.6 -2.6" />
            </g>
          </g>
        </g>
        <circle v-for="packet in tunnel.packets" :key="packet.at" v-track="getCablePacketStops(packet.points, packet.at, hopSpan)"
          class="scene-packet scene-traffic-packet" />
      </g>
    </g>
    <g v-track="getLightStops(replyAt)">
      <path :transform="mesh.reply" class="mesh-reply" d="m-6 0 4 4 8 -9" />
    </g>
    <template v-if="layout === 'narrow'" #caption>
      <p v-track="getCaptionStops(0, directAt)" class="scene-caption" style="opacity: 0">
        {{ isEn ? 'Master configures three WireGuard peers.' : 'Master 为三台节点配置 WireGuard。' }}
      </p>
      <p v-track="getCaptionStops(directAt, failedAt)" class="scene-caption" style="opacity: 0">
        {{ isEn ? 'A → B · direct' : 'A → B · 直连' }}
      </p>
      <p v-track="getCaptionStops(failedAt, replyAt)" class="scene-caption" style="opacity: 0">
        {{ isEn ? 'Direct link blocked · retry via C' : '直连受阻，经云中继 C 重试。' }}
      </p>
      <p v-track="getCaptionStops(replyAt, 1)" class="scene-caption">
        {{ isEn ? 'B → C → A · reply received' : 'B → C → A · 已收到应答' }}
      </p>
    </template>
  </SceneCanvas>
</template>

<style scoped>
.mesh-tunnel { stroke-width: 2; }
.mesh-blocked circle { fill: var(--scene-plate); stroke: var(--scene-mid); }
.mesh-blocked path, .mesh-reply {
  fill: none;
  stroke: var(--ink-muted);
  stroke-width: 1.6;
  stroke-linecap: round;
  stroke-linejoin: round;
}
.mesh-reply { stroke: var(--scene-hi); stroke-width: 2; }
</style>
