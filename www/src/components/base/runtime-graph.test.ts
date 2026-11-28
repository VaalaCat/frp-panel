import test from "node:test"
import assert from "node:assert/strict"
import { readFileSync } from "node:fs"
import * as React from "react"
import { renderToStaticMarkup } from "react-dom/server"
import { I18nextProvider } from "react-i18next"
import { createInstance } from "i18next"
import { MemoryRouter } from "react-router"

// tsx 读不到 tsconfig.app.json 里的 jsx: react-jsx，按经典转换编译组件，需要全局 React
Object.assign(globalThis, { React })
const { RuntimeGraphCoverage } = await import("./runtime-graph")
const { createElement } = React

async function render(language: string, props: { to?: string }) {
  const translation = JSON.parse(
    readFileSync(
      new URL(`../../i18n/locales/${language}.json`, import.meta.url),
      "utf8"
    )
  )
  const i18n = createInstance()
  await i18n.init({
    lng: language,
    resources: { [language]: { translation } },
    interpolation: { escapeValue: false },
  })
  return renderToStaticMarkup(
    createElement(
      I18nextProvider,
      { i18n },
      createElement(
        MemoryRouter,
        null,
        createElement(RuntimeGraphCoverage, {
          shown: 6,
          total: 12n,
          label: "label",
          ...props,
        })
      )
    )
  )
}

test("the coverage hint's view-all text is a link to the full list in every language", async () => {
  for (const language of ["zh-CN", "zh-TW", "en", "fr"]) {
    const html = await render(language, { to: "/services?serverId=g1" })
    const anchor =
      /<a [^>]*href="\/services\?serverId=g1"[^>]*>([^<]+)<\/a>/.exec(html)
    assert.ok(anchor, `${language}: ${html}`)
    assert.ok(anchor[1].includes("12"), `${language}: ${anchor[1]}`)
    assert.ok(html.includes("label · "), `${language}: ${html}`)
    assert.ok(html.includes("6"), `${language}: ${html}`)
  }
})

test("a coverage hint without a full list is plain text", async () => {
  const html = await render("en", {})
  assert.equal(html.includes("<a "), false)
  assert.ok(html.includes("Showing 6 of 12 related resources."), html)
})
