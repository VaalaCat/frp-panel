import { atom, map } from "nanostores"
import {
  Actions,
  DockLocation,
  type TabNode,
  type TabSetNode,
} from "flexlayout-react"
import { $session } from "./api/session"
import { createDebugLayout } from "./debug-layout"
import { AgentLogStream } from "./debug-logs"
import { AgentTerminalSession } from "./debug-terminal"

export type DebugTab = {
  agentId: string
  name: string
  kind: "terminal" | "logs"
  number: number
  terminal?: AgentTerminalSession
  logs?: AgentLogStream
  release?: () => void
}

// 工作区拥有会话；路由页面卸载只解除视图订阅，关闭标签或切换身份才释放连接。
export class DebugWorkspaceSession {
  readonly $tabs = map<Record<string, DebugTab>>({})
  readonly $layout = atom(createDebugLayout())
  private readonly numbers = new Map<string, number>()
  private sequence = 0

  nextId(prefix = "debug") {
    return prefix + "-" + ++this.sequence
  }

  open(
    targetId: string,
    agentId: string,
    name: string,
    kind: DebugTab["kind"],
    title: string
  ) {
    const model = this.$layout.get()
    const target = model.getNodeById(targetId) as TabSetNode | undefined
    if (!target) return
    const numberKey = agentId + ":" + kind
    const number = (this.numbers.get(numberKey) ?? 0) + 1
    this.numbers.set(numberKey, number)
    const tabId = this.nextId()
    const tab: DebugTab = { agentId, name, kind, number }
    if (kind === "terminal") {
      tab.terminal = new AgentTerminalSession(agentId)
      tab.terminal.connect()
    } else {
      tab.logs = new AgentLogStream(agentId)
      tab.release = tab.logs.retain()
    }
    this.$tabs.setKey(tabId, tab)
    model.doAction(
      Actions.addTab(
        {
          type: "tab",
          id: tabId,
          name: `${name} · ${title} ${number}`,
          helpText: `${name} · ${title} ${number}`,
          config: { label: `${name} · ${number}` },
          component: kind,
        },
        targetId,
        DockLocation.CENTER,
        -1,
        true
      )
    )
    for (const child of [...target.getChildren()])
      if (
        child.getType() === "tab" &&
        (child as TabNode).getComponent() === "empty"
      )
        model.doAction(Actions.deleteTab(child.getId()))
    this.sync()
  }

  openLink(
    agentId: string,
    name: string,
    kind: DebugTab["kind"],
    title: string
  ) {
    const model = this.$layout.get()
    const existing = Object.entries(this.$tabs.get()).find(
      ([, tab]) => tab.agentId === agentId && tab.kind === kind
    )
    if (existing) {
      model.doAction(Actions.selectTab(existing[0]))
      this.sync()
      return
    }
    let target = model.getActiveTabset()
    if (!target)
      model.visitNodes((node) => {
        if (!target && node.getType() === "tabset") target = node as TabSetNode
      })
    if (target) this.open(target.getId(), agentId, name, kind, title)
  }

  closeTab(id: string) {
    const model = this.$layout.get()
    if (model.getNodeById(id)) model.doAction(Actions.deleteTab(id))
    this.sync()
  }

  sync = () => {
    const model = this.$layout.get()
    const tabs = { ...this.$tabs.get() }
    for (const [id, tab] of Object.entries(tabs))
      if (!model.getNodeById(id)) {
        tab.terminal?.dispose()
        tab.release?.()
        delete tabs[id]
        tab.logs?.dispose()
      }
    this.$tabs.set(tabs)
  }

  reset() {
    for (const tab of Object.values(this.$tabs.get())) {
      tab.terminal?.dispose()
      tab.release?.()
      tab.logs?.dispose()
    }
    this.numbers.clear()
    this.sequence = 0
    this.$tabs.set({})
    this.$layout.set(createDebugLayout())
  }

  bindSession() {
    const identity = () => {
      const user = $session.get().user
      return user ? `${user.tenantID}:${user.userID}` : undefined
    }
    let previousIdentity = identity()
    $session.listen(() => {
      const nextIdentity = identity()
      if (nextIdentity === previousIdentity) return
      previousIdentity = nextIdentity
      this.reset()
    })
  }
}

export const debugWorkspace = new DebugWorkspaceSession()
// 模块只在调试页第一次加载时求值；单例存活期间会话监听一直有效，切换身份即释放连接。
debugWorkspace.bindSession()
