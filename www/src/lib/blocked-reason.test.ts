import assert from "node:assert/strict"
import { test } from "node:test"
import type { TFunction } from "i18next"
import { getBlockedReason } from "./blocked-reason"

const t = ((key: string) => key) as TFunction

test("a failed refresh is the reason before unsaved edits", () => {
  assert.equal(
    getBlockedReason(t, { error: new Error("x"), dirty: true }),
    "edit.refreshFailedBlocked"
  )
  assert.equal(
    getBlockedReason(t, { error: new Error("x"), dirty: false }),
    "edit.refreshFailedBlocked"
  )
})

test("unsaved edits in another tab are the reason when the refresh worked", () => {
  assert.equal(
    getBlockedReason(t, { error: null, dirty: true }),
    "ingress.dirtyActions"
  )
})

test("there is no reason when nothing blocks the action", () => {
  assert.equal(getBlockedReason(t, { error: null, dirty: false }), undefined)
})
