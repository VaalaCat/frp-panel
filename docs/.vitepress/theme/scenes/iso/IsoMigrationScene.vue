<script setup lang="ts">
// 网格：v1 x=0..352，本地工具 x=368..576，v2 x=592..864；三区的后沿均在 y=-72。
// 数据库卡从 v1 控制台沿 x 到工具，再沿 y=-120 的横行接入 v2 控制台前沿。配置线走 y=-104。
// v2 网关中心 x=656，前排浏览器与其对齐；业务线沿 -y 入网关，再沿 x 到连接器。
import { computed } from "vue"
import { useData } from "vitepress"
import IsoBrowser, { getBrowserFaceCenter } from "../primitives/IsoBrowser.vue"
import IsoCable, { getCablePacketStops } from "../primitives/IsoCable.vue"
import IsoChassis, { getChassisFaceCenter } from "../primitives/IsoChassis.vue"
import IsoConsole, { getConsoleFaceCenter } from "../primitives/IsoConsole.vue"
import IsoFaceText from "../primitives/IsoFaceText.vue"
import IsoPacket from "../primitives/IsoPacket.vue"
import IsoPort from "../primitives/IsoPort.vue"
import IsoSlab from "../primitives/IsoSlab.vue"
import IsoZone, { zoneDepth } from "../primitives/IsoZone.vue"
import SceneCanvas from "../primitives/SceneCanvas.vue"
import { getIsoFaceCenter, getIsoFaceTransform, getRoundedPolylinePath, slabThickness, type Vec3 } from "../primitives/iso"
import { easeInOut, getPortPulseStops, getSocketStops, getDropStops, getZoneStops, vTrack, type SceneStop } from "../primitives/motion"

const { localeIndex } = useData()
const isEn = computed(() => localeIndex.value === "en")
const oldZone: Vec3 = [0, -72, 0]
const oldSize: Vec3 = [352, zoneDepth, slabThickness]
const oldLabelY = zoneDepth / 2 - 14
const oldLabel = getIsoFaceTransform(getIsoFaceCenter(oldZone, oldSize, "top"), "floor", 0, oldLabelY)
const oldMaster: Vec3 = [240, -48, 8]
const tool: Vec3 = [384, -64, 8]
const master: Vec3 = [624, -232, 8]
const gateway: Vec3 = [608, -48, 8]
const connector: Vec3 = [752, -48, 8]
const visitor: Vec3 = [568, 120, 8]
const screen = getIsoFaceTransform(getBrowserFaceCenter(tool, "top"), "floor")
const outlet = getConsoleFaceCenter(master, "front-y")
const configY = -104
const configSpan = 0.06
const hop = 0.04
const requestAt = 0.41
const responseAt = 0.5
const configs = [gateway, connector].map((at, i) => {
  const inlet = getChassisFaceCenter(at, "back-y")
  const points: Vec3[] = [outlet, [outlet[0], configY, outlet[2]], [inlet[0], configY, inlet[2]], inlet]
  return { at, points, start: 0.303 + i * 0.015 }
})
const traffic = [
  [getBrowserFaceCenter(visitor, "back-y"), getChassisFaceCenter(gateway, "front-y")],
  [getChassisFaceCenter(gateway, "front-x"), getChassisFaceCenter(connector, "back-x")],
]
const oldOut = getChassisFaceCenter(oldMaster, "front-x")
const toolIn = getBrowserFaceCenter(tool, "back-x")
const toolOut = getBrowserFaceCenter(tool, "back-y")
const masterIn: Vec3 = [master[0] + 40, outlet[1], outlet[2]]
const importY = (outlet[1] + configY) / 2
const imports: Vec3[][] = [
  [oldOut, toolIn],
  [toolOut, [toolOut[0], importY, toolOut[2]], [masterIn[0], importY, masterIn[2]], masterIn],
]
const cardSize: Vec3 = [128, 48, slabThickness]
const cardAt: Vec3 = [-64, -24, -slabThickness / 2]
const [fromV1, toV2] = imports.map(route => `path("${getRoundedPolylinePath(route)}")`)
const transfer: SceneStop[] = [
  [0.05, { opacity: 0, offsetPath: fromV1, offsetDistance: "0%" }],
  [0.07, { opacity: 1, offsetPath: fromV1, offsetDistance: "0%", easing: easeInOut }],
  [0.13, { opacity: 1, offsetPath: fromV1, offsetDistance: "100%" }],
  [0.15, { opacity: 0, offsetPath: fromV1, offsetDistance: "100%" }],
  [0.22, { opacity: 0, offsetPath: toV2, offsetDistance: "0%" }],
  [0.235, { opacity: 1, offsetPath: toV2, offsetDistance: "0%", easing: easeInOut }],
  [0.295, { opacity: 1, offsetPath: toV2, offsetDistance: "100%" }],
  [0.315, { opacity: 0, offsetPath: toV2, offsetDistance: "100%" }],
]
const appear = (at: number): SceneStop[] => [[at, { opacity: 0 }], [at + 0.018, { opacity: 1 }]]
const retired = appear(0.60)
</script>

<template>
  <SceneCanvas class="scene-canvas--storyboard" view-box="-84 -54 1013 552" :period="10000"
    :label="isEn ? 'Keep v1 running while the local browser converts master.db and sends it to the v2 console. The gateway and connector join in turn. A browser opens the same app.example.com through v2 and receives the response before v1 retires.' : 'v1 继续运行，本地浏览器转换 master.db 并交给 v2 控制台。网关、连接器逐台接入，访问者通过原域名 app.example.com 在 v2 收到响应后，v1 才下线。'">
    <!-- 动画画幅为顶部落差留出 32 个单位，减少动态时沿用静态画幅。 -->
    <g v-track="[[0, { transform: 'translate(25.87px, 26.73px) scale(0.93878)' }]]">
      <g v-track="[[0.60,{opacity:0.82}],[0.64,{opacity:0.48}]]" opacity=".48">
        <IsoZone v-track="getZoneStops(0)" :at="oldZone" :width="oldSize[0]" tone="private" :label="isEn ? 'v1 · old' : 'v1（旧）'" />
        <IsoChassis v-track="getDropStops(0.015)" :at="[16,-48,8]" kind="node" role="frpc" />
        <IsoChassis v-track="getDropStops(0.015)" :at="[128,-48,8]" kind="node" role="frps" />
        <IsoChassis v-track="getDropStops(0)" :at="oldMaster" kind="node" :role="isEn ? 'v1 :9000' : '主控:9000'" />
        <rect v-track="retired" :transform="oldLabel" x="-26" y="-7" width="52" height="14" class="old-label-cover" />
      </g>
      <IsoFaceText v-track="retired" :at="oldZone" :size="oldSize" :v="oldLabelY" :font-size="9" tone="muted"
        :text="isEn ? 'v1 · retired' : 'v1 · 已下线'" />
      <IsoZone v-track="getZoneStops(0.01)" :at="[368,-72,0]" :width="208" tone="visitor" :label="isEn ? 'Migration tool' : '迁移工具'" />
      <IsoZone v-track="getZoneStops(0.02)" :at="[592,-72,0]" :width="272" tone="public" :label="isEn ? 'v2 · new' : 'v2（新）'" />
      <IsoPort v-track="getDropStops(0)" :at="oldOut" plane="wall-y" ghost />
      <IsoPort v-track="getSocketStops(0.13, 0.02)" :at="toolIn" plane="wall-y" ghost />
      <IsoCable :points="imports[0]" :draw-at="0.07" :draw-span="0.06" tone="ghost" />
      <IsoConsole v-track="getDropStops(0)" :at="master" :title="isEn ? 'v2 · Master' : 'v2 控制台 · Master'"
        :config="isEn ? 'Import DB' : '导入数据库'" :dim-at="0.385" />
      <IsoPort v-track="getDropStops(0.025)" :at="toolOut" plane="wall-x" ghost />
      <IsoPort v-track="getSocketStops(0.13, 0.02)" :at="masterIn" plane="wall-x" ghost />
      <IsoCable :points="imports[1]" :draw-at="0.07" :draw-span="0.06" tone="ghost" />
      <IsoPort v-track="getDropStops(0)" :at="outlet" plane="wall-x" :lit-at="configs[0].start" />
      <g v-for="cfg in configs" :key="cfg.start">
        <IsoPort :at="cfg.points[3]" plane="wall-x" v-track="getSocketStops(cfg.start + configSpan, 0.02)"
          :lit-at="cfg.start + configSpan" />
        <g v-track="[[0.385,{opacity:1}],[0.425,{opacity:0.55}]]" opacity=".55"><IsoCable :points="cfg.points" tone="hi" class="scene-config-link" :draw-at="cfg.start" :draw-span="configSpan" /></g>
        <circle v-track="getCablePacketStops(cfg.points, cfg.start, configSpan)" class="scene-packet scene-config-packet" />
      </g>
      <IsoBrowser v-track="getDropStops(0.025)" :at="tool" :address="isEn ? 'Local only' : '本地运行'">
        <g :transform="screen">
          <rect class="table-frame" x="-70" y="-28" width="140" height="66" rx="4" />
          <g v-for="i in 3" :key="i" :transform="`translate(0 ${(i-2)*17 + 5})`">
            <path class="record" d="M-54 0H-35 M-20 0H19 M32 0H54" />
            <path v-track="appear(0.135 + i * 0.02)" class="record converted" d="M-54 0H-35 M-20 0H19 M32 0H54" />
          </g>
        </g>
      </IsoBrowser>
      <IsoChassis v-track="getDropStops(0.035)" :at="gateway" kind="node" :role="isEn ? 'Gateway' : '网关'" :ready-at="configs[0].start + configSpan" />
      <g v-for="(points, i) in traffic" :key="i">
        <g v-track="getPortPulseStops(requestAt + i * hop, responseAt + (2 - i) * hop)">
          <IsoPort v-track="getDropStops(0.035)" :at="points[0]" :plane="i === 0 ? 'wall-x' : 'wall-y'" :lit-at="requestAt + i * hop" />
        </g>
        <g v-track="getPortPulseStops(requestAt + (i + 1) * hop, responseAt + (1 - i) * hop)">
          <IsoPort v-track="getSocketStops(0.13, 0.02)" :at="points[1]" :plane="i === 0 ? 'wall-x' : 'wall-y'" :lit-at="requestAt + (i + 1) * hop" />
        </g>
        <IsoCable :points="points" :draw-at="0.07" :draw-span="0.06" tone="mid" />
        <g v-track="appear(requestAt + i * hop)"><IsoCable :points="points" tone="hi" class="scene-traffic-link" /></g>
        <IsoPacket :points="points" :at="requestAt + i * hop" :span="hop" class="scene-traffic-packet" />
        <IsoPacket :points="points" :at="responseAt + (1-i) * hop" :span="hop" is-reverse class="scene-traffic-packet" />
      </g>
      <IsoChassis v-track="getDropStops(0.035)" :at="connector" kind="node" :role="isEn ? 'Connector' : '连接器'" :ready-at="configs[1].start + configSpan" />
      <IsoBrowser v-track="getDropStops(0.035)" :at="visitor" address="app.example.com" :load-at="responseAt + traffic.length * hop + 0.016" />
      <g v-track="transfer" class="transfer-card" opacity="0">
        <IsoSlab :at="cardAt" :size="cardSize" :radius="5" tone="hi">
          <IsoFaceText class="card-name" :at="cardAt" :size="cardSize" text="master.db v2" :font-size="8"
            v-track="[[0.15,{clipPath:'inset(-20% 23% -20% -5%) fill-box'}],[0.22,{clipPath:'inset(-20% -5% -20% -5%) fill-box'}]]" />
        </IsoSlab>
      </g>
    </g>
  </SceneCanvas>
</template>

<style scoped>
.transfer-card { offset-anchor: 0px 0px; offset-rotate: 0deg; }
.old-label-cover, .table-frame { fill: var(--paper-sunken); }
.table-frame { stroke: var(--scene-lo); stroke-width: 1; }
.record { fill: none; stroke: var(--scene-lo); stroke-linecap: round; stroke-width: 1.7; }
.converted { stroke: var(--signal); }
.card-name { font-family: var(--font-code); }
</style>
