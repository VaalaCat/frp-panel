import type { Directive } from "vue"
import { getIsoTranslate, type Vec2 } from "./iso"

// 场景动画的时间约定：每个场景有一个循环周期，场景里所有动作都写成周期内的停靠点，
// 由 SceneCanvas 在同一时刻用 Web Animations 创建，进入视口时一起播放、离开时一起暂停，
// 因而始终同步。脚本加载前或减少动态时显示模板里写的静态样式，所以模板样式写成有意义的最终状态。

// SceneStop 是轨道上的一个停靠点：at 是循环中的位置（0–1），style 是该时刻的样式。
export type SceneStop = [at: number, style: Keyframe]

const trackByElement = new WeakMap<Element, SceneStop[]>()

// vTrack 把一条停靠点轨道挂到元素上：v-track="[[0, { opacity: 0 }], [0.2, { opacity: 1 }]]"。
export const vTrack: Directive<Element, SceneStop[]> = {
  created(element, binding) {
    trackByElement.set(element, binding.value)
    element.setAttribute("data-track", "")
  },
  updated(element, binding) {
    trackByElement.set(element, binding.value)
  },
  getSSRProps() {
    return { "data-track": "" }
  },
}

export const easeSpring = "cubic-bezier(0.34, 1.56, 0.64, 1)"
export const easeInOut = "cubic-bezier(0.65, 0, 0.35, 1)"
export const easeExit = "cubic-bezier(0.5, 0, 0.75, 0)"

// 循环尾部用来淡回首帧状态的时长（占周期比例）。
const loopFade = 0.04

// getKeyframes 把停靠点补齐到 0 和 1，换成 Web Animations 关键帧；末态在周期尾部淡回首态，循环无接缝。
function getKeyframes(stops: SceneStop[]): Keyframe[] {
  // 1. 排序并补齐开头关键帧。
  const sorted = [...stops].sort((p, q) => p[0] - q[0])
  if (sorted[0][0] > 0) sorted.unshift([0, sorted[0][1]])
  // 2. 末态保持到尾部，再在最后 loopFade 内回到首态。
  const last = sorted[sorted.length - 1]
  if (last[0] < 1 - loopFade) sorted.push([1 - loopFade, last[1]])
  const tail = sorted.length - 1
  if (sorted[tail][0] < 1) {
    sorted[tail] = [sorted[tail][0], { ...sorted[tail][1], easing: easeExit }]
    sorted.push([1, sorted[0][1]])
  }
  return sorted.map(([at, style], index) => ({
    easing: Number(style.opacity) > 0 && sorted[index + 1]?.[1].opacity === 0 ? easeExit : easeInOut,
    ...style,
    offset: Math.min(1, Math.max(0, at)),
  }))
}

// createTrackAnimations 为 root 里所有挂了轨道的元素创建暂停在起点的动画。
export function createTrackAnimations(root: Element, period: number): Animation[] {
  // 1. 遍历带 data-track 的节点创建循环动画。
  const animations: Animation[] = []
  for (const element of root.querySelectorAll("[data-track]")) {
    const stops = trackByElement.get(element)
    if (!stops || stops.length === 0) continue
    const animation = element.animate(getKeyframes(stops), { duration: period, iterations: Infinity, fill: "both" })
    animation.pause()
    animation.currentTime = 0
    animations.push(animation)
  }
  return animations
}

// ---------- 常用轨道 ----------

// 让对象从目标正上方落下，同时淡入。
export function getDropStops(start: number, span = 0.035, lift = 32): SceneStop[] {
  const above = getIsoTranslate([0, 0, lift])
  return [
    [start, { opacity: 0, transform: above, easing: easeInOut }],
    [start, { transform: above, easing: easeSpring }],
    [start + span * 0.4, { opacity: 1 }],
    [start + span, { opacity: 1, transform: getIsoTranslate([0, 0, 0]) }],
  ]
}

// 让底板从上方 16 个单位落下。
export function getZoneStops(start: number): SceneStop[] {
  return getDropStops(start, 0.025, 16)
}

// 让插座和插头以面中心为原点弹出。
export function getSocketStops(start: number, span = 0.035): SceneStop[] {
  const center = { transformBox: "fill-box", transformOrigin: "center" }
  return [
    [start, { ...center, transform: "scale(0.6)", opacity: 0, easing: easeSpring }],
    [start + span, { ...center, transform: "scale(1)", opacity: 1 }],
  ]
}

// 到达时让灯亮起，光晕随即消退。
export function getLightStops(start: number): SceneStop[] {
  return [
    [start, { opacity: 0, filter: "drop-shadow(0 0 0px transparent)", easing: easeSpring }],
    [start + 0.018, { opacity: 1, filter: "drop-shadow(0 0 2px var(--scene-hi))" }],
    [start + 0.042, { opacity: 1, filter: "drop-shadow(0 0 0px transparent)" }],
  ]
}

// 请求与响应经过插座时各产生一次短暂光晕。
export function getPortPulseStops(request: number, response: number, radius = 2): SceneStop[] {
  return [request, response].flatMap(at => [
    [at, { filter: "none", easing: easeSpring }],
    [at + 0.01, { filter: `drop-shadow(0 0 ${radius}px var(--scene-hi))` }],
    [at + 0.04, { filter: "none" }],
  ] satisfies SceneStop[])
}

// getShowStops 让元素在 [start, end] 之间可见，前后各用 fade 的时长淡入淡出。
export function getShowStops(start: number, end = 0.94, fade = 0.03): SceneStop[] {
  const reveal: SceneStop[] = [[Math.max(0, start - fade), { opacity: 0 }], [start, { opacity: 1 }]]
  if (end >= 1 - loopFade) return reveal
  return [...reveal, [end, { opacity: 1, easing: easeExit }], [Math.min(1, end + fade), { opacity: 0 }]]
}

// getCaptionStops 让相邻两段说明在同一个时间点交接，前一段淡出后下一段才淡入。
export function getCaptionStops(start: number, end: number): SceneStop[] {
  return getShowStops(start + 0.012, end - 0.012, 0.012)
}

// getSignalStops 在指定时段点亮信号，前后淡回底图。
export function getSignalStops(start: number, end: number, fade = 0.035): SceneStop[] {
  return getShowStops(start + fade, end, fade)
}

// getRiseStops 让元素在 start 时从下方 rise 个单位处升起淡入，到 end 时淡出。
export function getRiseStops(start: number, end = 0.94, rise = 6, fade = 0.04): SceneStop[] {
  return [
    [Math.max(0, start - fade), { opacity: 0, transform: `translateY(${rise}px)` }],
    [start, { opacity: 1, transform: "translateY(0px)" }],
    [end, { opacity: 1, transform: "translateY(0px)" }],
    [Math.min(1, end + 0.03), { opacity: 0, transform: "translateY(0px)" }],
  ]
}

// 让数据包沿路径起步、加速并在终点收住。
export function getPathTravelStops(start: number, span: number, path: string): SceneStop[] {
  const from = { offsetPath: `path("${path}")`, offsetAnchor: "0px 0px", offsetRotate: "0deg", offsetDistance: "0%" }
  const to = { ...from, offsetDistance: "100%" }
  return [
    [Math.max(0, start - 0.008), { ...from, opacity: 0 }],
    [start, { ...from, opacity: 0.8, easing: easeInOut }],
    [start + span, { ...to, opacity: 1, easing: easeExit }],
    [Math.min(1, start + span + 0.008), { ...to, opacity: 0 }],
  ]
}

// 沿投影折线正向或反向移动。
export function getTravelStops(start: number, span: number, points: Vec2[], isReverse = false): SceneStop[] {
  const route = isReverse ? [...points].reverse() : points
  const path = route.map(([x, y], index) => `${index === 0 ? "M" : "L"}${x} ${y}`).join(" ")
  return getPathTravelStops(start, span, path)
}

// getPulseStops 让元素在 start 附近轻轻放大再回落一次，表示被选中或收到数据。
export function getPulseStops(start: number, span = 0.08, scale = 1.06): SceneStop[] {
  return [
    [start, { transform: "scale(1)" }],
    [start + span / 2, { transform: `scale(${scale})` }],
    [start + span, { transform: "scale(1)" }],
  ]
}
