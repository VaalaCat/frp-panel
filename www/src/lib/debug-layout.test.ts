import { test } from "node:test"
import assert from "node:assert/strict"
import {
  Actions,
  DockLocation,
  Orientation,
  type Model,
  type Node,
} from "flexlayout-react"
import {
  createDebugLayout,
  debugTabSets,
  stackSplitForNarrow,
} from "./debug-layout"

const tab = (id: string) =>
  ({ type: "tab", id, name: id, component: "empty" }) as const

function sideBySideRows(model: Model) {
  const rows: Node[] = []
  model.visitNodes((node) => {
    if (
      node.getType() === "row" &&
      node.getOrientation() === Orientation.HORZ &&
      node.getChildren().length >= 2
    )
      rows.push(node)
  })
  return rows
}

function firstTabSetId(model: Model) {
  return debugTabSets(model)[0].getId()
}

function tabIds(model: Model) {
  return debugTabSets(model).map((set) =>
    set.getChildren().map((child) => child.getId())
  )
}

test("narrow screens stack side-by-side areas top to bottom and keep every tab", () => {
  const model = createDebugLayout()
  const first = firstTabSetId(model)
  model.doAction(Actions.addTab(tab("a"), first, DockLocation.CENTER, -1))
  model.doAction(Actions.addTab(tab("b"), first, DockLocation.RIGHT, -1))
  const second = model.getNodeById("b")!.getParent()!.getId()
  model.doAction(Actions.addTab(tab("c"), second, DockLocation.RIGHT, -1))
  model.doAction(Actions.setActiveTabset(second))
  assert.deepEqual(
    sideBySideRows(model).map((row) => row.getChildren().length),
    [3]
  )
  assert.equal(stackSplitForNarrow(model), true)
  assert.equal(sideBySideRows(model).length, 0)
  assert.deepEqual(tabIds(model), [["a"], ["b"], ["c"]])
  assert.equal(model.getActiveTabset()?.getId(), second)
  assert.equal(stackSplitForNarrow(model), false)
})

test("layouts that are already stacked are left unchanged", () => {
  const model = createDebugLayout()
  const first = firstTabSetId(model)
  model.doAction(Actions.addTab(tab("a"), first, DockLocation.CENTER, -1))
  model.doAction(Actions.addTab(tab("b"), first, DockLocation.BOTTOM, -1))
  const before = JSON.stringify(model.toJson())
  assert.equal(stackSplitForNarrow(model), false)
  assert.equal(JSON.stringify(model.toJson()), before)
})
