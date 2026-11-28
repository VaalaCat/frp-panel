import assert from "node:assert/strict"
import { test } from "node:test"
import {
  formatNumber,
  formatTimestamp,
  i18n,
  initializeI18n,
  resolveLanguage,
  setLanguage,
  supportedLanguages,
} from "./index"

test("language preference wins over browser languages with a Chinese regional fallback", () => {
  assert.equal(resolveLanguage("fr", ["en-US"]), "fr")
  assert.equal(resolveLanguage("invalid", ["zh-Hant-HK"]), "zh-TW")
  assert.equal(resolveLanguage(null, ["zh-HK"]), "zh-TW")
  assert.equal(resolveLanguage(null, ["zh-Hans-CN"]), "zh-CN")
  assert.equal(resolveLanguage(null, ["en-GB"]), "en")
  assert.equal(resolveLanguage(null, ["de-DE", "fr-CA"]), "fr")
  assert.equal(resolveLanguage(null, ["de-DE"]), "zh-CN")
})

test("language changes update real translations and document language even without browser storage", async () => {
  let saved = "fr"
  const root = { lang: "" }
  Object.assign(globalThis, {
    document: { documentElement: root },
    window: {
      localStorage: {
        getItem: () => saved,
        setItem: (_key: string, value: string) => {
          saved = value
        },
      },
    },
  })
  await initializeI18n()
  assert.equal(i18n.resolvedLanguage, "fr")
  assert.equal(root.lang, "fr")
  assert.equal(i18n.t("common.actions.refresh"), "Actualiser")
  for (const { value } of supportedLanguages) {
    await setLanguage(value)
    assert.equal(root.lang, value)
    assert.equal(saved, value)
    for (const key of [
      "common.actions.refresh",
      "auth.login.title",
      "agent.title",
    ] as const) {
      assert.ok(i18n.exists(key))
      assert.notEqual(i18n.t(key), key)
    }
  }
  window.localStorage.getItem = () => {
    throw new Error("storage denied")
  }
  window.localStorage.setItem = () => {
    throw new Error("storage denied")
  }
  await initializeI18n()
  await setLanguage("en")
  assert.equal(root.lang, "en")
  assert.equal(i18n.t("common.actions.refresh"), "Refresh")
})

test("localized counts retain bigint precision and missing timestamps never become 1970", () => {
  assert.equal(formatNumber(9007199254740993n, "en"), "9,007,199,254,740,993")
  assert.equal(formatTimestamp(0n, "zh-CN"), undefined)
  assert.equal(formatTimestamp(9007199254740993n, "en"), undefined)
  assert.ok(formatTimestamp(1780000000000n, "fr")?.includes("2026"))
})
