<script setup lang="ts">
import { computed, ref } from "vue"
import { useData, withBase } from "vitepress"
import ImageLightbox, { type LightboxImage } from "./ImageLightbox.vue"
import Scene from "../scenes/Scene.vue"
import type { SceneName } from "../scenes/scene-names"
import { useActiveSidebar, useSiteText } from "../site"
import type { HomeFrontmatter } from "../types"

const { frontmatter, localeIndex } = useData()
const text = useSiteText()
const sidebar = useActiveSidebar()

const home = computed(() => frontmatter.value as HomeFrontmatter)
const isEn = computed(() => localeIndex.value === "en")
const lightboxImage = ref<LightboxImage | null>(null)

// 标题按逗号分成几段，每段整体换行，避免在长英文或中文短语中间断开。
const titleSegments = computed(() => (home.value.hero?.title ?? "frp-panel").split(/(?<=[,，])\s*/))

// 首页按穿透、组网、函数三个用途展示动画，文字来自 frontmatter.features。
const pillarScenes: SceneName[] = ["service-publishing", "wireguard-mesh", "worker-deploy"]
const pillars = computed(() =>
  (home.value.features ?? []).slice(0, pillarScenes.length).map((feature, index) => ({
    ...feature,
    number: String(index + 1).padStart(2, "0"),
    sceneName: pillarScenes[index],
    linkTitle: feature.link ? getLinkTitle(feature.link) : undefined,
  })),
)

// getLinkTitle 用侧栏里的页面标题作为链接文字；侧栏里没有的链接显示路径。
function getLinkTitle(link: string): string {
  const normalizedLink = link.replace(/\.md$/, "").replace(/\/$/, "")
  for (const group of sidebar.value) {
    const item = group.items.find((sidebarItem) => sidebarItem.link === normalizedLink)
    if (item) return item.text
  }
  return normalizedLink
}

function getHref(link: string): string {
  return /^https?:\/\//.test(link) ? link : withBase(link)
}

const heroShotLight = computed(() =>
  withBase(isEn.value ? "/images/v2/overview/en-light.png" : "/images/v2/overview/zh-light.png"),
)
const heroShotDark = computed(() =>
  withBase(isEn.value ? "/images/v2/overview/en-dark.png" : "/images/v2/overview/zh-dark.png"),
)

const heroShotCaption = computed(() =>
  isEn.value
    ? "Console Overview — inspect node health and traffic (click to zoom)"
    : "控制台概览 — 查看节点运行状态与流量（点击放大）",
)

function openHeroLightbox() {
  const isDark = typeof document !== "undefined" && document.documentElement.classList.contains("dark")
  lightboxImage.value = {
    src: isDark ? heroShotDark.value : heroShotLight.value,
    alt: isEn.value ? "frp-panel console overview" : "frp-panel 控制台概览",
    caption: isEn.value
      ? "Console Overview — inspect node health and traffic"
      : "控制台概览 — 查看节点运行状态与流量",
  }
}

const installCommand = computed(
  () => home.value.hero?.installCommand ?? "frp-panel master",
)
const isInstallCopied = ref(false)
let installCopiedTimer: ReturnType<typeof setTimeout> | undefined

async function copyInstallCommand() {
  try {
    await navigator.clipboard.writeText(installCommand.value)
  } catch {
    const textarea = document.createElement("textarea")
    textarea.value = installCommand.value
    textarea.style.position = "fixed"
    textarea.style.opacity = "0"
    document.body.appendChild(textarea)
    textarea.select()
    document.execCommand("copy")
    document.body.removeChild(textarea)
  }
  isInstallCopied.value = true
  clearTimeout(installCopiedTimer)
  installCopiedTimer = setTimeout(() => {
    isInstallCopied.value = false
  }, 1800)
}
</script>

<template>
  <div class="home">
    <section class="home-hero">
      <h1 class="home-title">
        <template v-for="(segment, index) in titleSegments" :key="index">
          <span class="home-title-segment">{{ segment }}</span>{{ " " }}
        </template>
        <span class="home-title-caret" aria-hidden="true" />
      </h1>
      <p v-if="home.hero?.tagline" class="home-tagline">{{ home.hero.tagline }}</p>

      <div class="home-actions">
        <a
          v-for="(action, index) in home.hero?.actions ?? []"
          :key="action.link"
          class="home-action"
          :class="index === 0 ? 'home-action--primary' : 'home-action--secondary'"
          :href="getHref(action.link)"
        >
          {{ action.text }}
        </a>
      </div>

      <div class="home-install">
        <span class="home-install-prompt" aria-hidden="true">$</span>
        <code class="home-install-command">{{ installCommand }}</code>
        <button class="home-install-copy" type="button" :aria-label="text.copyInstall" @click="copyInstallCommand">
          {{ isInstallCopied ? text.copied : text.copy }}
        </button>
        <span class="visually-hidden" aria-live="polite">{{ isInstallCopied ? text.copied : "" }}</span>
      </div>
    </section>

    <figure class="home-shot">
      <button
        class="home-shot-trigger"
        type="button"
        :aria-label="heroShotCaption"
        @click="openHeroLightbox"
      >
        <img class="home-shot-img home-shot-img--light" :src="heroShotLight" :alt="isEn ? 'frp-panel console overview' : 'frp-panel 控制台概览'" />
        <img class="home-shot-img home-shot-img--dark" :src="heroShotDark" :alt="isEn ? 'frp-panel console overview' : 'frp-panel 控制台概览'" />
      </button>
      <figcaption class="home-shot-caption">{{ heroShotCaption }}</figcaption>
    </figure>

    <section v-for="(pillar, index) in pillars" :key="pillar.number" class="pillar" :class="{ 'pillar--flip': index % 2 === 1 }">
      <div class="pillar-text">
        <p class="pillar-number">{{ pillar.number }} —</p>
        <h2 class="pillar-title">{{ pillar.title }}</h2>
        <p class="pillar-details">{{ pillar.details }}</p>
        <a v-if="pillar.link" class="text-link pillar-link" :href="getHref(pillar.link)">{{ pillar.linkTitle }}</a>
      </div>
      <Scene class="pillar-figure" :name="pillar.sceneName" variant="pillar" />
    </section>

    <div class="prose home-content">
      <Content />
    </div>

    <ImageLightbox :image="lightboxImage" @close="lightboxImage = null" />
  </div>
</template>

<style scoped>
.home {
  max-width: var(--home-width);
  margin: 0 auto;
  padding: 0 var(--site-gutter);
}

.home-hero {
  padding: 96px 0 48px;
}

.home-title {
  max-width: 21ch;
  margin: 0;
  color: var(--ink);
  font-family: var(--font-display);
  font-size: clamp(2.5rem, 1.5rem + 3.4vw, 4.125rem);
  font-weight: 380;
  letter-spacing: -0.025em;
  line-height: 1.04;
}

.home-title-segment {
  display: inline-block;
}

/* 标题末尾的下划线光标，与 Logo 里的光标同形同步闪烁。 */
.home-title-caret {
  display: inline-block;
  width: 0.42em;
  height: 0.1em;
  margin-left: 0.12em;
  background: var(--signal);
  animation: caret-blink 1.6s steps(1, end) infinite;
}

.home-tagline {
  max-width: 36rem;
  margin: 24px 0 0;
  color: var(--ink-soft);
  font-size: 1.25rem;
  line-height: 1.55;
}

.home-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 12px;
  margin-top: 32px;
}

.home-action {
  display: inline-flex;
  align-items: center;
  height: 44px;
  padding: 0 20px;
  border-radius: 10px;
  font-size: 0.9375rem;
  font-weight: 500;
  text-decoration: none;
  transition: transform 160ms ease-out;
}

.home-action:active {
  transform: translateY(1px);
}

.home-action--primary {
  background: var(--ink);
  color: var(--paper);
}

.home-action--primary:hover {
  background: var(--ink-soft);
}

.home-action--secondary {
  border: 1px solid var(--rule-strong);
  color: var(--ink);
}

.home-action--secondary:hover {
  border-color: var(--ink-muted);
  background: var(--paper-raised);
}

.home-install {
  display: inline-flex;
  align-items: center;
  gap: 12px;
  max-width: 100%;
  margin-top: 20px;
  padding: 6px 6px 6px 16px;
  border: 1px solid var(--rule);
  border-radius: 12px;
  background: var(--paper-raised);
  font-family: var(--font-code);
  font-size: 0.8125rem;
}

.home-install-prompt {
  color: var(--ink-muted);
}

.home-install-command {
  min-width: 0;
  overflow-x: auto;
  color: var(--ink);
  white-space: nowrap;
  scrollbar-width: none;
}

.home-install-copy {
  flex: none;
  min-width: 64px;
  height: 30px;
  padding: 0 10px;
  border: 1px solid var(--rule);
  border-radius: 8px;
  background: var(--paper);
  color: var(--ink-soft);
  font-family: var(--font-code);
  font-size: 0.6875rem;
  letter-spacing: 0.08em;
  text-transform: uppercase;
  cursor: pointer;
}

.home-install-copy:hover {
  border-color: var(--rule-strong);
  color: var(--ink);
}

.home-shot {
  margin: 28px 0 0;
}

.home-shot-trigger {
  display: block;
  width: 100%;
  padding: 0;
  overflow: hidden;
  border: 1px solid var(--rule);
  border-radius: 16px;
  background: var(--paper-raised);
  cursor: zoom-in;
  transition: border-color 150ms ease-out, box-shadow 150ms ease-out;
}

.home-shot-trigger:hover,
.home-shot-trigger:focus-visible {
  border-color: var(--rule-strong);
  box-shadow: 0 12px 30px -16px color-mix(in srgb, var(--ink) 24%, transparent);
}

.home-shot img {
  display: block;
  width: 100%;
  height: auto;
}

.home-shot-caption {
  margin-top: 10px;
  color: var(--ink-muted);
  font-size: 0.875rem;
  line-height: 1.5;
}

.home-shot .home-shot-img--dark {
  display: none;
}

.home-shot-pending {
  display: grid;
  place-items: center;
  aspect-ratio: 16 / 9;
  background-image:
    linear-gradient(var(--rule) 1px, transparent 1px),
    linear-gradient(90deg, var(--rule) 1px, transparent 1px);
  background-position: -1px -1px;
  background-size: 48px 48px;
  color: var(--ink-muted);
  font-family: var(--font-code);
  font-size: 0.75rem;
  letter-spacing: 0.09em;
  text-transform: uppercase;
}

.home-shot-pending span {
  padding: 6px 12px;
  border: 1px solid var(--rule);
  border-radius: 8px;
  background: var(--paper-raised);
}

.pillar {
  display: grid;
  grid-template-columns: minmax(0, 5fr) minmax(0, 7fr);
  gap: 48px;
  align-items: center;
  margin-top: 88px;
  padding-top: 32px;
  border-top: 1px solid var(--rule);
}

.pillar--flip {
  grid-template-columns: minmax(0, 7fr) minmax(0, 5fr);
}

.pillar-text {
  min-width: 0;
}

.pillar--flip .pillar-text {
  order: 2;
}

.pillar-number {
  margin: 0 0 20px;
  color: var(--ink-muted);
  font-family: var(--font-code);
  font-size: 0.75rem;
  letter-spacing: 0.08em;
}

.pillar-title {
  margin: 0;
  color: var(--ink);
  font-family: var(--font-display);
  font-size: clamp(1.75rem, 1.3rem + 1.2vw, 2.25rem);
  font-weight: 400;
  letter-spacing: -0.015em;
  line-height: 1.15;
  text-wrap: balance;
}

.pillar-details {
  margin: 20px 0 0;
  color: var(--ink-soft);
  font-size: 1.0625rem;
  line-height: 1.65;
}

.pillar-link {
  display: inline-block;
  margin-top: 20px;
  font-size: 0.9375rem;
}

.pillar-figure {
  min-width: 0;
}

.home-content {
  max-width: 100%;
  margin-top: 88px;
  padding: 56px 0 96px;
  border-top: 1px solid var(--rule);
}

.home-content :deep(.home-reading-grid) {
  display: grid;
  grid-template-columns: minmax(0, 1.05fr) minmax(0, 1fr);
  gap: 48px;
  align-items: start;
}

.home-content :deep(.home-reading-col) {
  min-width: 0;
}

.home-content :deep(.home-reading-col > h2:first-child) {
  margin-top: 0;
}

.home-content:not(:has(> div > *)) {
  padding-bottom: 72px;
}

@media (max-width: 959px) {
  .home-hero {
    padding-top: 72px;
  }

  .pillar,
  .pillar--flip {
    grid-template-columns: minmax(0, 1fr);
    gap: 28px;
    margin-top: 56px;
  }

  .pillar--flip .pillar-text {
    order: 0;
  }

  .home-content {
    margin-top: 56px;
    padding: 40px 0 72px;
  }

  .home-content :deep(.home-reading-grid) {
    grid-template-columns: minmax(0, 1fr);
    gap: 32px;
  }
}

@media (max-width: 719px) {
  .home-hero {
    padding: 56px 0 40px;
  }

  .home-tagline {
    font-size: 1.125rem;
  }

  .home-install {
    display: flex;
  }

  .home-shot-trigger {
    border-radius: 12px;
  }
}
</style>

<style>
html.dark .home-shot .home-shot-img--light {
  display: none;
}

html.dark .home-shot .home-shot-img--dark {
  display: block;
}
</style>
