import {
  Actions,
  DockLocation,
  Model,
  Orientation,
  type TabSetNode,
} from "flexlayout-react"

export const narrowDebugWidth = 768

export function createDebugLayout() {
  return Model.fromJson({
    global: {
      tabSetMinWidth: 220,
      tabSetMinHeight: 140,
      tabSetEnableDeleteWhenEmpty: true,
      tabEnableRenderOnDemand: false,
      tabEnableRename: false,
      tabEnableFloat: false,
      tabEnablePopout: false,
    },
    layout: {
      type: "row",
      children: [{ type: "tabset", children: [] }],
    },
  })
}

export function debugTabSets(model: Model) {
  const groups: TabSetNode[] = []
  model.visitNodes((node) => {
    if (node.getType() === "tabset") groups.push(node as TabSetNode)
  })
  return groups
}

// 窄屏容不下并排的区域：整块区域依次移到前一个区域下方，标签对象和会话都不动。
export function stackSplitForNarrow(model: Model) {
  let sideBySide = false
  model.visitNodes((node) => {
    if (
      node.getType() === "row" &&
      node.getOrientation() === Orientation.HORZ &&
      node.getChildren().length >= 2
    )
      sideBySide = true
  })
  if (!sideBySide) return false
  // 每次移动都会把被移动的区域设为活动区域，最后还原用户正在用的那个。
  const active = model.getActiveTabset()?.getId()
  const groups = debugTabSets(model)
  for (let index = 1; index < groups.length; index++)
    model.doAction(
      Actions.moveNode(
        groups[index].getId(),
        groups[index - 1].getId(),
        DockLocation.BOTTOM,
        -1
      )
    )
  model.doAction(Actions.setActiveTabset(active))
  return true
}
