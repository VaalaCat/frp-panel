import { atom } from "nanostores"
import { initializeTerminalAppearance } from "./terminal-preferences"

export type AppearancePreferences = {
  mode: "light" | "dark" | "system"
  theme: "stone" | "blue"
  bodyFont: "noto-serif" | "jetbrains-mono" | "system"
  headingFont: "noto-serif" | "jetbrains-mono" | "system"
  radius: "default" | "small" | "large"
}

export const defaultAppearance: AppearancePreferences = {
  mode: "system",
  theme: "stone",
  bodyFont: "noto-serif",
  headingFont: "jetbrains-mono",
  radius: "default",
}
const choices = {
  mode: ["light", "dark", "system"],
  theme: ["stone", "blue"],
  bodyFont: ["noto-serif", "jetbrains-mono", "system"],
  headingFont: ["noto-serif", "jetbrains-mono", "system"],
  radius: ["default", "small", "large"],
}
const storageKey = "frp-panel.appearance"
export const $appearance = atom<AppearancePreferences>({ ...defaultAppearance })
let media: MediaQueryList | undefined

export function parseAppearance(value: unknown): AppearancePreferences {
  const prefs = { ...defaultAppearance }
  if (!value || typeof value !== "object") return prefs
  for (const key of Object.keys(prefs) as (keyof AppearancePreferences)[]) {
    const candidate = (value as Record<string, unknown>)[key]
    if (typeof candidate === "string" && choices[key].includes(candidate)) {
      Object.assign(prefs, { [key]: candidate })
    }
  }
  return prefs
}

function applyAppearance() {
  const appearance = $appearance.get()
  const root = document.documentElement
  root.classList.toggle(
    "dark",
    appearance.mode === "dark" ||
      (appearance.mode === "system" && !!media?.matches)
  )
  root.dataset.theme = appearance.theme
  root.dataset.bodyFont = appearance.bodyFont
  root.dataset.headingFont = appearance.headingFont
  root.dataset.radius = appearance.radius
}

export function initializeAppearance(): void {
  initializeTerminalAppearance()
  try {
    $appearance.set(
      parseAppearance(
        JSON.parse(window.localStorage.getItem(storageKey) || "null")
      )
    )
  } catch {
    $appearance.set({ ...defaultAppearance })
  }
  if (!media) {
    media = window.matchMedia("(prefers-color-scheme: dark)")
    media.addEventListener("change", applyAppearance)
  }
  applyAppearance()
}

export function setAppearance(prefs: AppearancePreferences): void {
  const appearance = parseAppearance(prefs)
  $appearance.set(appearance)
  try {
    window.localStorage.setItem(storageKey, JSON.stringify(appearance))
  } catch {
    /* 存储被禁用时，本次会话仍可设置外观。 */
  }
  applyAppearance()
}
