import { createInstance } from "i18next"
import { initReactI18next } from "react-i18next"
import zhCN from "./locales/zh-CN.json"
import zhTW from "./locales/zh-TW.json"
import en from "./locales/en.json"
import fr from "./locales/fr.json"

export type Locale = "zh-CN" | "zh-TW" | "en" | "fr"
export const supportedLanguages: readonly { value: Locale; label: string }[] = [
  { value: "zh-CN", label: "简体中文" },
  { value: "zh-TW", label: "繁體中文" },
  { value: "en", label: "English" },
  { value: "fr", label: "Français" },
]
export const i18n = createInstance().use(initReactI18next)
const preferenceKey = "frp-panel.language"

export function resolveLanguage(
  saved: string | null,
  browserLanguages: readonly string[]
): Locale {
  if (supportedLanguages.some(({ value }) => value === saved))
    return saved as Locale
  for (const language of browserLanguages) {
    const parts = language.toLowerCase().split("-")
    if (parts[0] === "zh")
      return parts.some((part) => ["hant", "tw", "hk", "mo"].includes(part))
        ? "zh-TW"
        : "zh-CN"
    if (parts[0] === "en" || parts[0] === "fr") return parts[0]
  }
  return "zh-CN"
}

i18n.on("languageChanged", (language) => {
  if (typeof document !== "undefined") document.documentElement.lang = language
  try {
    window.localStorage.setItem(preferenceKey, language)
  } catch {
    // 浏览器禁用存储时，语言切换仍在本次会话生效。
  }
})

export async function initializeI18n(): Promise<void> {
  let saved: string | null = null
  try {
    saved = window.localStorage.getItem(preferenceKey)
  } catch {
    // 无法读取偏好时，继续使用浏览器语言。
  }
  await i18n.init({
    resources: {
      "zh-CN": { translation: zhCN },
      "zh-TW": { translation: zhTW },
      en: { translation: en },
      fr: { translation: fr },
    },
    lng: resolveLanguage(
      saved,
      typeof navigator === "undefined" ? [] : navigator.languages
    ),
    supportedLngs: supportedLanguages.map(({ value }) => value),
    fallbackLng: "zh-CN",
    returnNull: false,
    interpolation: { escapeValue: false },
  })
}
export async function setLanguage(language: Locale): Promise<void> {
  await i18n.changeLanguage(language)
}
export function formatNumber(value: number | bigint, language: Locale): string {
  return new Intl.NumberFormat(language).format(value)
}
export function formatTimestamp(
  value: bigint,
  language: Locale
): string | undefined {
  if (value <= 0n || value > 8640000000000000n) return undefined
  return new Intl.DateTimeFormat(language, {
    dateStyle: "medium",
    timeStyle: "short",
  }).format(Number(value))
}
