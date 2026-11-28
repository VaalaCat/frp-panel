import assert from "node:assert/strict"
import { test } from "node:test"
import {
  parseTerminalAppearance,
  defaultTerminalAppearance,
  $terminalAppearance,
  initializeTerminalAppearance,
  setTerminalAppearance,
} from "./terminal-preferences"

test("terminal text preferences persist separately and reject invalid values", () => {
  const stored = new Map<string, string>([
    ["frp-panel.appearance", '{"bodyFont":"system"}'],
  ])
  const events = new EventTarget()
  Object.assign(globalThis, {
    window: {
      addEventListener: events.addEventListener.bind(events),
      removeEventListener: events.removeEventListener.bind(events),
      localStorage: {
        getItem: (key: string) => stored.get(key),
        setItem: (key: string, value: string) => stored.set(key, value),
      },
    },
  })
  assert.deepEqual(
    parseTerminalAppearance({ font: "serif", fontSize: 0, lineHeight: 0 }),
    defaultTerminalAppearance
  )
  initializeTerminalAppearance()
  assert.equal($terminalAppearance.get().fontSize, 12)
  setTerminalAppearance({ font: "system", fontSize: 64.5, lineHeight: 1.2 })
  initializeTerminalAppearance()
  assert.deepEqual($terminalAppearance.get(), {
    font: "system",
    fontSize: 64.5,
    lineHeight: 1.2,
  })
  assert.equal(stored.get("frp-panel.appearance"), '{"bodyFont":"system"}')
  stored.set(
    "frp-panel.terminal-appearance",
    JSON.stringify({ font: "jetbrains-mono", fontSize: 16, lineHeight: 1.1 })
  )
  events.dispatchEvent(
    Object.assign(new Event("storage"), {
      key: "frp-panel.terminal-appearance",
      storageArea: window.localStorage,
    })
  )
  assert.equal($terminalAppearance.get().fontSize, 16)
})
