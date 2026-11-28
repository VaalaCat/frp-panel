import { readFileSync } from "node:fs"
import { resolve } from "node:path"
import type MarkdownIt from "markdown-it"
import { defineConfigWithTheme } from "vitepress"
import { codeThemeDark, codeThemeLight } from "./code-themes"
import { tokenizeSearchText } from "./theme/search-tokenize"
import { sceneNames, type SceneName } from "./theme/scenes/scene-names"
import type { SidebarGroup, SidebarItem, ThemeConfig } from "./theme/types"

const docsDir = resolve(__dirname, "..")
const allowedScenes = new Set<string>(sceneNames)

const v2SidebarSpec = [
  {
    text: { zh: "开始使用", en: "Getting Started" },
    pages: ["getting-started/overview", "getting-started/install", "getting-started/quickstart"],
  },
  {
    text: { zh: "内网穿透（frp）", en: "Tunneling (frp)" },
    pages: ["guides/services", "guides/ports", "guides/private-access"],
  },
  {
    text: { zh: "设备组网（WireGuard）", en: "Device Networking (WireGuard)" },
    pages: ["guides/wireguard", "guides/wireguard-clients", "guides/subnets"],
  },
  {
    text: { zh: "Worker 函数", en: "Worker Functions" },
    pages: ["guides/workers"],
  },
  {
    text: { zh: "管理与参考", en: "Management & Reference" },
    pages: [
      "guides/console", "guides/operations", "configuration/overview", "configuration/master",
      "configuration/agent", "reference/cli", "reference/architecture", "getting-started/migration",
    ],
  },
]

function readMarkdownHeading(filePath: string, fallback: string): string {
  try {
    const raw = readFileSync(filePath, "utf8")
    const stripped = raw.replace(/^---\r?\n[\s\S]*?\r?\n---\r?\n?/, "")
    const match = stripped.match(/^#\s+(.+)$/m)
    return match ? match[1].replace(/`([^`]+)`/g, "$1").trim() : fallback
  } catch {
    return fallback
  }
}

function getV2Sidebar(locale: "zh" | "en"): SidebarGroup[] {
  const prefix = locale === "en" ? "en/v2" : "v2"
  return v2SidebarSpec.map((group) => ({
    text: group.text[locale],
    items: group.pages.map((page): SidebarItem => {
      const file = resolve(docsDir, prefix, `${page}.md`)
      return {
        text: readMarkdownHeading(file, page.split("/").pop()!),
        link: `/${prefix}/${page}`,
      }
    }),
  }))
}

function getV1Sidebar(locale: "zh" | "en"): SidebarGroup[] {
  if (locale === "en") {
    return [
      {
        text: "v1 Quick Start",
        items: [
          { text: "Quick Start", link: "/en/quick-start" },
          { text: "Master Deployment", link: "/en/deploy-master" },
          { text: "Server Deployment", link: "/en/deploy-server" },
          { text: "Client Deployment", link: "/en/deploy-client" },
        ],
      },
      {
        text: "v1 Networking & Config",
        items: [
          { text: "WireGuard Multi-Hop", link: "/en/wireguard" },
          { text: "All Configurations", link: "/en/all-configs" },
        ],
      },
      {
        text: "v1 Appendix",
        items: [
          { text: "Screenshots", link: "/en/screenshots" },
          { text: "FAQ", link: "/en/faq" },
          { text: "Contribution Guide", link: "/en/contribute" },
        ],
      },
    ]
  }
  return [
    {
      text: "v1 快速开始",
      items: [
        { text: "快速开始", link: "/quick-start" },
        { text: "Master 部署", link: "/deploy-master" },
        { text: "Server 部署", link: "/deploy-server" },
        { text: "Client 部署", link: "/deploy-client" },
      ],
    },
    {
      text: "v1 组网与配置",
      items: [
        { text: "WireGuard 多跳智能组网", link: "/wireguard" },
        { text: "完整配置参数", link: "/all-configs" },
      ],
    },
    {
      text: "v1 附录",
      items: [
        { text: "截图展示", link: "/screenshots" },
        { text: "常见问题", link: "/faq" },
        { text: "贡献指南", link: "/contribute" },
      ],
    },
  ]
}

// On layout: home pages, hide everything above <!-- site-home-body --> so hero/pillars render from frontmatter cleanly.
function applyHomeBodyRule(md: MarkdownIt) {
  md.core.ruler.push("site_home_body", (state) => {
    const env = state.env as { frontmatter?: { layout?: string } } | undefined
    if (env?.frontmatter?.layout !== "home") return
    const markerIndex = state.tokens.findIndex(
      (token) => token.type === "html_block" && /<!--\s*site-home-body\s*-->/.test(token.content),
    )
    if (markerIndex >= 0) {
      state.tokens.splice(0, markerIndex + 1)
    }
  })
}

function escapeAttr(value: string): string {
  return value.replace(/&/g, "&amp;").replace(/"/g, "&quot;").replace(/</g, "&lt;").replace(/>/g, "&gt;")
}

// Replace <!-- scene: <name> | <caption> --> plus optional following fence with <Scene ... /> while keeping ASCII description for screen readers.
function applySceneRule(md: MarkdownIt) {
  md.core.ruler.push("inline_scene", (state) => {
    const tokens = state.tokens
    for (let i = 0; i < tokens.length; i++) {
      const token = tokens[i]
      if (token.type !== "html_block") continue
      const match = token.content.trim().match(/^<!--\s*scene:\s*([a-z0-9-]+)(?:\s*\|\s*([\s\S]*?))?\s*-->$/)
      if (!match) continue
      const name = match[1] as SceneName
      if (!allowedScenes.has(name)) continue
      const caption = (match[2] ?? "").trim()

      let description = ""
      let removeCount = 1
      const next = tokens[i + 1]
      if (next && next.type === "fence" && (next.info.trim() === "" || next.info.trim() === "text")) {
        description = next.content.trim()
        removeCount = 2
      }

      const sceneToken = new state.Token("html_block", "", 0)
      const captionAttr = caption ? ` caption="${escapeAttr(caption)}"` : ""
      const descAttr = description ? ` description="${escapeAttr(description)}"` : ""
      sceneToken.content = `<Scene name="${name}"${captionAttr}${descAttr} />\n`
      tokens.splice(i, removeCount, sceneToken)
    }
  })
}

const zhAlertTitles: Record<string, string> = {
  NOTE: "说明",
  TIP: "提示",
  IMPORTANT: "重要",
  WARNING: "警告",
  CAUTION: "注意",
}

function applyAlertTitleRule(md: MarkdownIt) {
  md.core.ruler.after("github-alerts", "frpp_zh_alert_titles", (state) => {
    const env = state.env as { relativePath?: string } | undefined
    if (String(env?.relativePath ?? "").startsWith("en/")) return
    for (const token of state.tokens) {
      if (token.type !== "github_alert_open") continue
      const title = zhAlertTitles[token.meta?.title]
      if (title) token.meta.title = title
    }
  })
}

export default defineConfigWithTheme<ThemeConfig>({
  title: "frp-panel",
  base: "/frp-panel/",
  cleanUrls: true,
  lastUpdated: true,
  srcExclude: ["superpowers/**", ".vitepress/**"],
  head: [["link", { rel: "icon", type: "image/svg+xml", href: "/frp-panel/favicon.svg" }]],
  markdown: {
    theme: { light: codeThemeLight, dark: codeThemeDark },
    config(md) {
      applyHomeBodyRule(md)
      applySceneRule(md)
      applyAlertTitleRule(md)

      // VitePress publishes public/ at the site root. Keep the v1 Markdown unchanged.
      const renderLink = md.renderer.rules.link_open!
      md.renderer.rules.link_open = (tokens, index, options, env, renderer) => {
        const link = tokens[index]
        const href = link.attrGet("href")
        if (href === "public/images/frp-panel-demo.mp4" || href === "../public/images/frp-panel-demo.mp4") {
          link.attrSet("href", "/images/frp-panel-demo.mp4")
        }
        return renderLink(tokens, index, options, env, renderer)
      }
    },
  },
  locales: {
    root: {
      label: "简体中文",
      lang: "zh-CN",
      title: "frp-panel",
      description: "在一个 Web 控制台中管理内网穿透（frp）、WireGuard 设备组网与节点上的 JavaScript Worker 函数。",
      themeConfig: {
        sidebar: getV2Sidebar("zh"),
        v1Sidebar: getV1Sidebar("zh"),
      },
    },
    en: {
      label: "English",
      lang: "en-US",
      title: "frp-panel",
      description: "Manage frp port forwarding, WireGuard device mesh networks, and edge JavaScript Workers from one web console.",
      themeConfig: {
        sidebar: getV2Sidebar("en"),
        v1Sidebar: getV1Sidebar("en"),
      },
    },
  },
  themeConfig: {
    repository: "https://github.com/VaalaCat/frp-panel",
    sidebar: [],
    search: {
      provider: "local",
      options: {
        miniSearch: {
          options: { tokenize: tokenizeSearchText, storeFields: ["title", "titles", "text"] },
          searchOptions: {
            tokenize: tokenizeSearchText,
            combineWith: "AND",
            prefix: true,
            fuzzy: 0.2,
            boost: { title: 4, text: 2, titles: 1 },
          },
        },
      },
    },
  },
  vite: {
    optimizeDeps: {
      exclude: ["sql.js"],
    },
    server: {
      port: 4187,
      allowedHosts: true,
      fs: {
        allow: [".."],
      },
    },
  },
})
