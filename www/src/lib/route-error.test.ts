import { test } from "node:test"
import assert from "node:assert/strict"
import { isModuleLoadError } from "./route-error"

test("only a failed dynamic import counts as a page module load error", () => {
  for (const message of [
    "Failed to fetch dynamically imported module: https://panel.example/assets/debug-1a2b.js",
    "error loading dynamically imported module: https://panel.example/assets/debug-1a2b.js",
    "Importing a module script failed.",
    "Unable to preload CSS for /assets/debug-1a2b.css",
  ])
    assert.equal(isModuleLoadError(new TypeError(message)), true, message)

  assert.equal(
    isModuleLoadError(new TypeError("Cannot read properties of undefined")),
    false
  )
  assert.equal(isModuleLoadError(new Error("Request failed")), false)
  // 抛出的不是 Error 时，没有可判断的消息。
  assert.equal(isModuleLoadError("dynamically imported module"), false)
  assert.equal(isModuleLoadError(undefined), false)
})
