import assert from "node:assert/strict"
import { test } from "node:test"
import { createElement } from "react"
import { renderToStaticMarkup } from "react-dom/server"
import { LogContent } from "./log-content"

test("log views render terminal colors and literal text without control characters", () => {
  const raw =
    "[\u001b[33mwarning\u001b[0m] [\u001b[90mcommon/pty.go:66\u001b[0m] <script>alert(1)</script>\n\u001b[1;32m在线\u001b[0m"
  const expanded = renderToStaticMarkup(createElement(LogContent, { raw }))
  assert.ok(expanded.includes('class="ansi-yellow-fg"'))
  assert.ok(expanded.includes('class="ansi-bright-black-fg"'))
  assert.ok(expanded.includes("ansi-green-fg ansi-bold"))
  assert.ok(expanded.includes("&lt;script&gt;alert(1)&lt;/script&gt;\n"))
  assert.ok(!expanded.includes("\u001b") && !expanded.includes("[33m"))
  const compact = renderToStaticMarkup(
    createElement(LogContent, { raw, compact: true })
  )
  assert.ok(compact.includes(" ↵ ") && !compact.includes("\n"))
  const extended = renderToStaticMarkup(
    createElement(LogContent, {
      raw: "\u001b[38;2;12;34;56mtrue color\u001b[0m \u001b[38;5;196mindexed color\u001b[0m",
    })
  )
  assert.ok(extended.includes("color:rgb(12, 34, 56)"))
  assert.ok(extended.includes("color:rgb(255, 0, 0)"))
  const background = renderToStaticMarkup(createElement(LogContent, {
    raw: "\u001b[30;43mblack on yellow\u001b[0m",
  }))
  assert.ok(background.includes("color:rgb(0, 0, 0)"))
  assert.ok(background.includes("background-color:rgb(187, 187, 0)"))
})
