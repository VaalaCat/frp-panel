<script setup lang="ts">
// SceneCanvas：每个场景的 SVG 画布和播放控制。
// 挂载后为画布内所有 v-track 元素创建同一周期的动画，进入视口播放、离开视口暂停；
// 开启系统减少动态时取消轨道动画，保留有意义的静态完成态画面。
import { onMounted, onUnmounted, ref } from "vue"
import { createTrackAnimations } from "./motion"

const props = withDefaults(defineProps<{ viewBox?: string; period?: number; label: string }>(), {
  viewBox: "-170 -112 340 216",
  period: 10000,
})

const rootEl = ref<HTMLElement>()
const isPlaying = ref(false)
let animations: Animation[] = []
let visibilityObserver: IntersectionObserver | undefined
let motionPreference: MediaQueryList | undefined
let isVisible = false

// updatePlayback 在画布可见、页面处于前台且未启用减少动态时同步播放，否则暂停。
function updatePlayback() {
  // 1. 减少动态时取消全部轨道，回落到静态 SVG 画面。
  isPlaying.value = isVisible && !document.hidden && !motionPreference?.matches
  if (motionPreference?.matches) {
    for (const animation of animations) animation.cancel()
    animations = []
    return
  }
  if (!rootEl.value) return
  // 2. 首次进入视口时创建动画轨道，并对齐同一时间起点。
  if (!animations.length && isPlaying.value) {
    animations = createTrackAnimations(rootEl.value, props.period)
  }
  const elapsed = Number(animations[0]?.currentTime ?? 0)
  const timelineNow = Number(document.timeline.currentTime ?? performance.now())
  for (const animation of animations) {
    if (isPlaying.value) {
      animation.play()
      animation.startTime = timelineNow - elapsed
    } else {
      animation.pause()
    }
  }
}

onMounted(() => {
  if (!rootEl.value) return
  // 1. 监听减少动态偏好、页面前后台切换与视口交叉状态。
  motionPreference = window.matchMedia("(prefers-reduced-motion: reduce)")
  motionPreference.addEventListener("change", updatePlayback)
  document.addEventListener("visibilitychange", updatePlayback)
  visibilityObserver = new IntersectionObserver(
    (entries) => {
      isVisible = entries.some((entry) => entry.isIntersecting && entry.intersectionRatio >= 0.15)
      updatePlayback()
    },
    { threshold: 0.15 },
  )
  visibilityObserver.observe(rootEl.value)
})

onUnmounted(() => {
  visibilityObserver?.disconnect()
  motionPreference?.removeEventListener("change", updatePlayback)
  document.removeEventListener("visibilitychange", updatePlayback)
  for (const animation of animations) animation.cancel()
})
</script>

<template>
  <div ref="rootEl" class="scene-canvas" :class="{ 'is-playing': isPlaying }">
    <svg class="scene-drawing" :viewBox="viewBox" role="img" :aria-label="label">
      <slot />
    </svg>
    <div v-if="$slots.caption" class="scene-captions"><slot name="caption" /></div>
  </div>
</template>
