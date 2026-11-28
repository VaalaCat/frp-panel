import assert from "node:assert/strict"
import { test } from "node:test"
import {
  adoptLatestSaved,
  createDraftBaseline,
  isDraftDirty,
  isDraftStale,
  replaceBaseline,
  type DraftBaselineRules,
} from "./draft-baseline"

type Saved = { version: number; name: string }
type Draft = { name: string }

const rules: DraftBaselineRules<Saved, Draft> = {
  readDraft: (saved) => ({ name: saved.name }),
  isSameSaved: (a, b) => a.version === b.version,
  isSameDraft: (a, b) => a.name === b.name,
}

test("clean draft adopts a newer saved snapshot", () => {
  const state = createDraftBaseline({ version: 1, name: "a" }, rules)
  const next = adoptLatestSaved(state, { version: 2, name: "b" }, false, rules)

  assert.notEqual(next, state)
  assert.equal(next.baseline.version, 2)
  assert.equal(next.draft.name, "b")
  assert.equal(next.revision, state.revision + 1)
})

test("edited draft keeps its baseline and becomes stale when saved changes", () => {
  const state = {
    ...createDraftBaseline({ version: 1, name: "a" }, rules),
    draft: { name: "x" },
  }
  const latest = { version: 2, name: "b" }

  assert.equal(adoptLatestSaved(state, latest, false, rules), state)
  assert.equal(
    isDraftStale(state, latest, isDraftDirty(state, rules), false, rules),
    true
  )
  assert.equal(isDraftDirty(state, rules), true)
})

test("edited draft is not stale while its save is pending", () => {
  const state = {
    ...createDraftBaseline({ version: 1, name: "a" }, rules),
    draft: { name: "x" },
  }

  assert.equal(
    isDraftStale(state, { version: 2, name: "x" }, true, true, rules),
    false
  )
})

test("pending save never adopts", () => {
  const state = createDraftBaseline({ version: 1, name: "a" }, rules)

  assert.equal(
    adoptLatestSaved(state, { version: 2, name: "b" }, true, rules),
    state
  )
})

test("unchanged saved returns the same object", () => {
  const state = createDraftBaseline({ version: 1, name: "a" }, rules)

  assert.equal(
    adoptLatestSaved(state, { version: 1, name: "a" }, false, rules),
    state
  )
})

test("replaceBaseline clears dirty and bumps revision", () => {
  const state = {
    ...createDraftBaseline({ version: 1, name: "a" }, rules),
    draft: { name: "x" },
  }
  const next = replaceBaseline(state, { version: 3, name: "x" }, rules)

  assert.equal(isDraftDirty(next, rules), false)
  assert.equal(next.revision, state.revision + 1)
})

test("content-compared rules adopt edits made elsewhere", () => {
  const contentRules: DraftBaselineRules<Saved, Draft> = {
    ...rules,
    isSameSaved: (a, b) => a.name === b.name,
  }
  const state = createDraftBaseline({ version: 1, name: "net-a" }, contentRules)
  const next = adoptLatestSaved(
    state,
    { version: 1, name: "net-b" },
    false,
    contentRules
  )

  assert.equal(next.draft.name, "net-b")
})
