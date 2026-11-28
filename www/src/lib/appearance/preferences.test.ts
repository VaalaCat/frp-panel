import assert from "node:assert/strict"
import { test } from "node:test"
import {
  initializeAppearance,
  $appearance,
  parseAppearance,
  setAppearance,
} from "./preferences"

const defaults = {
  mode: "system",
  theme: "stone",
  bodyFont: "noto-serif",
  headingFont: "jetbrains-mono",
  radius: "default",
} as const

test("invalid preferences use preset defaults", () => {
  assert.deepEqual(parseAppearance(null), defaults)
  assert.deepEqual(
    parseAppearance({ theme: "unknown", mode: "invalid" }),
    defaults
  )
})

test("appearance persists and follows system mode only when selected", () => {
  let stored = "{broken"
  let dark = false
  let mediaChanged = () => {}
  const classes = new Set<string>()
  const dataset: Record<string, string> = {}
  Object.assign(globalThis, {
    document: {
      documentElement: {
        dataset,
        classList: {
          toggle: (name: string, on: boolean) =>
            on ? classes.add(name) : classes.delete(name),
        },
      },
    },
    window: {
      localStorage: {
        getItem: () => stored,
        setItem: (_key: string, value: string) => {
          stored = value
        },
      },
      matchMedia: () => ({
        get matches() {
          return dark
        },
        addEventListener: (_name: string, callback: () => void) => {
          mediaChanged = callback
        },
      }),
    },
  })
  initializeAppearance()
  assert.deepEqual($appearance.get(), defaults)
  let changes = 0
  const unsubscribe = $appearance.listen(() => {
    changes++
  })
  setAppearance({ ...defaults, theme: "blue", mode: "light" })
  assert.equal(JSON.parse(stored).theme, "blue")
  dark = true
  mediaChanged()
  assert.equal(classes.has("dark"), false)
  setAppearance({ ...$appearance.get(), mode: "system" })
  assert.equal(classes.has("dark"), true)
  assert.equal(dataset.theme, "blue")
  unsubscribe()
  const previous = changes
  setAppearance(defaults)
  assert.equal(changes, previous)
  Object.assign(window, {
    localStorage: {
      getItem: () => {
        throw new Error("denied")
      },
      setItem: () => {
        throw new Error("denied")
      },
    },
  })
  initializeAppearance()
  assert.deepEqual($appearance.get(), defaults)
  assert.doesNotThrow(() => setAppearance(defaults))
})
