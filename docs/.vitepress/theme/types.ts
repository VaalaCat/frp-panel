import type { DefaultTheme } from "vitepress"

export interface ThemeConfig {
  repository: string
  sidebar: SidebarGroup[]
  v1Sidebar?: SidebarGroup[]
  search: { provider: "local"; options: DefaultTheme.LocalSearchOptions }
}

export interface SidebarGroup {
  text: string
  items: SidebarItem[]
}

export interface SidebarItem {
  text: string
  link: string
}

export interface OutlineHeading {
  id: string
  text: string
  level: 2 | 3
}

export interface HomeFrontmatter {
  layout: "home"
  hero?: {
    title?: string
    tagline?: string
    actions?: HomeAction[]
    installCommand?: string
  }
  features?: HomeFeature[]
}

export interface HomeAction {
  text: string
  link: string
}

export interface HomeFeature {
  title: string
  details: string
  link?: string
}
