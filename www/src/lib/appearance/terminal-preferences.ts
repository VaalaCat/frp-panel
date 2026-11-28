import { atom, onMount } from "nanostores"

export type TerminalAppearance = {
  font: "jetbrains-mono" | "system"
  fontSize: number
  lineHeight: number
}
export const terminalFonts = {
  "jetbrains-mono": '"JetBrains Mono Variable", monospace',
  system: "ui-monospace, SFMono-Regular, Menlo, Consolas, monospace",
}
export const terminalLineHeights = [1, 1.1, 1.2, 1.4, 1.6]
export const defaultTerminalAppearance: TerminalAppearance = {
  font: "jetbrains-mono",
  fontSize: 12,
  lineHeight: 1,
}
const storageKey = "frp-panel.terminal-appearance"
export const $terminalAppearance = atom<TerminalAppearance>(
  defaultTerminalAppearance
)

onMount($terminalAppearance, () => {
  initializeTerminalAppearance()
  // 在另一浏览器标签页调整外观时，已打开的终端同步应用设置。
  const update = (event: StorageEvent) => {
    if (
      event.storageArea === window.localStorage &&
      (event.key === storageKey || event.key === null)
    )
      initializeTerminalAppearance()
  }
  window.addEventListener("storage", update)
  return () => window.removeEventListener("storage", update)
})

export function parseTerminalAppearance(value: unknown): TerminalAppearance {
  const prefs = { ...defaultTerminalAppearance }
  if (!value || typeof value !== "object") return prefs
  const candidate = value as Record<string, unknown>
  if (candidate.font === "system" || candidate.font === "jetbrains-mono")
    prefs.font = candidate.font
  if (
    typeof candidate.fontSize === "number" &&
    Number.isFinite(candidate.fontSize) &&
    candidate.fontSize > 0
  )
    prefs.fontSize = candidate.fontSize
  if (
    typeof candidate.lineHeight === "number" &&
    terminalLineHeights.includes(candidate.lineHeight)
  )
    prefs.lineHeight = candidate.lineHeight
  return prefs
}
export function initializeTerminalAppearance() {
  try {
    $terminalAppearance.set(
      parseTerminalAppearance(
        JSON.parse(window.localStorage.getItem(storageKey) || "null")
      )
    )
  } catch {
    $terminalAppearance.set({ ...defaultTerminalAppearance })
  }
}
export function setTerminalAppearance(prefs: TerminalAppearance) {
  const appearance = parseTerminalAppearance(prefs)
  $terminalAppearance.set(appearance)
  try {
    window.localStorage.setItem(storageKey, JSON.stringify(appearance))
  } catch {
    /* 存储被禁用时，终端仍应用本次设置。 */
  }
}
