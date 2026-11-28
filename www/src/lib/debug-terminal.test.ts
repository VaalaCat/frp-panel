import { test } from "node:test"
import assert from "node:assert/strict"
import { terminalControlKey, terminalKeySequence } from "./debug-terminal-input"

test("mobile Ctrl produces terminal control bytes rather than literal text", () => {
  assert.equal(terminalControlKey("c"), "\x03")
  assert.equal(terminalControlKey("D"), "\x04")
  assert.equal(terminalControlKey("z"), "\x1a")
  assert.equal(terminalControlKey("["), "\x1b")
  assert.equal(terminalControlKey(" "), "\0")
  assert.equal(terminalControlKey("?"), "\x7f")
  assert.equal(terminalControlKey("中文"), undefined)
  assert.equal(terminalControlKey("paste"), undefined)
})

test("mobile arrows respect terminal application cursor mode", () => {
  assert.equal(terminalKeySequence("up", false), "\x1b[A")
  assert.equal(terminalKeySequence("up", true), "\x1bOA")
  assert.equal(terminalKeySequence("left", true), "\x1bOD")
  assert.equal(terminalKeySequence("home", false), "\x1b[H")
  assert.equal(terminalKeySequence("ctrl-c", false), "\x03")
})
