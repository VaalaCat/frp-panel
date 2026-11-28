import { computed, onMounted, ref, watchEffect } from "vue"
import { useData } from "vitepress"
import type { SidebarGroup, SidebarItem, ThemeConfig } from "./types"

export type AppearanceMode = "auto" | "light" | "dark"

const THEME_STORAGE_KEY = "frpp-docs-theme"
const APPEARANCE_MODES = new Set<AppearanceMode>(["auto", "light", "dark"])

function getStoredMode(): AppearanceMode {
  if (typeof localStorage === "undefined") return "auto"
  const stored = localStorage.getItem(THEME_STORAGE_KEY)
  return stored && APPEARANCE_MODES.has(stored as AppearanceMode) ? (stored as AppearanceMode) : "auto"
}

const mode = ref<AppearanceMode>("auto")
let isAppearanceInitialized = false

export function useAppearanceMode() {
  onMounted(() => {
    if (isAppearanceInitialized) return
    isAppearanceInitialized = true
    mode.value = getStoredMode()

    const mediaQuery = window.matchMedia("(prefers-color-scheme: dark)")
    const apply = () => {
      const isDark = mode.value === "dark" || (mode.value === "auto" && mediaQuery.matches)
      document.documentElement.classList.toggle("dark", isDark)
    }

    mediaQuery.addEventListener("change", apply)
    watchEffect(apply)
  })

  function setMode(nextMode: AppearanceMode) {
    mode.value = nextMode
    if (typeof localStorage !== "undefined") {
      if (nextMode === "auto") localStorage.removeItem(THEME_STORAGE_KEY)
      else localStorage.setItem(THEME_STORAGE_KEY, nextMode)
    }
  }

  return { mode, setMode }
}

const siteText = {
  zh: {
    skipToContent: "跳到正文",
    menu: "导航",
    closeMenu: "关闭导航",
    docsNavigation: "文档导航",
    search: "搜索",
    searchLabel: "搜索文档",
    searchPlaceholder: "搜索文档…",
    searchEmptyQuery: "输入关键词搜索文档，支持中文分词与英文前缀。",
    searchNoResults: "没有找到",
    searchNavigate: "选择",
    searchOpen: "打开",
    searchClose: "关闭",
    closeSearch: "关闭搜索",
    github: "GitHub 仓库",
    copy: "复制",
    copied: "已复制",
    copyInstall: "复制启动命令",
    onThisPage: "本页目录",
    previous: "上一篇",
    next: "下一篇",
    v2Docs: "当前文档",
    v1Archive: "旧版文档（v1）",
    v1Notice: "你正在查看早期 v1（client / server 分离架构）的历史文档。",
    v1NoticeLink: "前往当前文档",
    v1SwitchHint: "需要查找旧版 v0.1 部署说明？查看",
    notFoundTitle: "页面不存在",
    notFoundBody: "这个地址没有对应的文档页面，可能已移动或归档。",
    notFoundAction: "回到首页",
    footer: "frp-panel · 基于 Apache-2.0 协议开源",
    themeLabel: { auto: "主题：跟随系统", light: "主题：浅色", dark: "主题：深色" },
    themeNext: "点击切换",
  },
  en: {
    skipToContent: "Skip to content",
    menu: "Navigation",
    closeMenu: "Close navigation",
    docsNavigation: "Documentation",
    search: "Search",
    searchLabel: "Search documentation",
    searchPlaceholder: "Search documentation…",
    searchEmptyQuery: "Type to search the documentation.",
    searchNoResults: "No results for",
    searchNavigate: "navigate",
    searchOpen: "open",
    searchClose: "close",
    closeSearch: "Close search",
    github: "GitHub repository",
    copy: "Copy",
    copied: "Copied",
    copyInstall: "Copy start command",
    onThisPage: "On this page",
    previous: "Previous",
    next: "Next",
    v2Docs: "Current docs",
    v1Archive: "Legacy v1 Docs",
    v1Notice: "You are reading documentation for legacy v1 (separate client and server deployments).",
    v1NoticeLink: "Go to current docs",
    v1SwitchHint: "Need legacy v0.1 setup docs? Open",
    notFoundTitle: "Page not found",
    notFoundBody: "No documentation page lives at this address.",
    notFoundAction: "Return home",
    footer: "frp-panel · Open source under Apache-2.0",
    themeLabel: { auto: "Theme: auto", light: "Theme: light", dark: "Theme: dark" },
    themeNext: "click to switch",
  },
} as const

export function useSiteText() {
  const { localeIndex } = useData()
  return computed(() => (localeIndex.value === "en" ? siteText.en : siteText.zh))
}

export function normalizeDocPath(relativePath: string): string {
  const withoutExt = relativePath.replace(/\.md$/, "")
  if (withoutExt === "index" || withoutExt === "") return "/"
  if (withoutExt === "en/index") return "/en/"
  const withoutIndex = withoutExt.replace(/\/index$/, "/")
  return withoutIndex.startsWith("/") ? withoutIndex : `/${withoutIndex}`
}

export function useIsV1Doc() {
  const { page, frontmatter } = useData()
  return computed(
    () =>
      !page.value.isNotFound &&
      frontmatter.value.layout !== "home" &&
      !/^((en\/)?v2\/|(en\/)?index\.md$)/.test(page.value.relativePath),
  )
}

export function useActiveSidebar() {
  const { theme } = useData<ThemeConfig>()
  const isV1Doc = useIsV1Doc()
  return computed<SidebarGroup[]>(() => {
    if (isV1Doc.value && theme.value.v1Sidebar && theme.value.v1Sidebar.length > 0) {
      return theme.value.v1Sidebar
    }
    return theme.value.sidebar ?? []
  })
}

export function useAlternateLocaleLink() {
  const { page, localeIndex } = useData()
  return computed(() => {
    const rel = page.value.relativePath
    if (localeIndex.value === "en") {
      const targetRel = rel.replace(/^en\/?/, "") || "index.md"
      return normalizeDocPath(targetRel)
    }
    const targetRel = rel === "index.md" ? "en/index.md" : `en/${rel}`
    return normalizeDocPath(targetRel)
  })
}

export function usePagePosition() {
  const { page } = useData()
  const sidebar = useActiveSidebar()

  return computed(() => {
    const currentLink = normalizeDocPath(page.value.relativePath)
    const groups = sidebar.value
    const orderedItems: { group: SidebarGroup; item: SidebarItem }[] = []

    for (const group of groups) {
      for (const item of group.items) {
        orderedItems.push({ group, item })
      }
    }

    const index = orderedItems.findIndex((entry) => entry.item.link === currentLink)
    return {
      currentLink,
      group: index >= 0 ? orderedItems[index].group : undefined,
      previous: index > 0 ? orderedItems[index - 1].item : undefined,
      next: index >= 0 && index < orderedItems.length - 1 ? orderedItems[index + 1].item : undefined,
    }
  })
}
