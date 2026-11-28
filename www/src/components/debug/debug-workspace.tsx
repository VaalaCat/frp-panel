import { useEffect, useLayoutEffect, useRef, useState } from "react"
import { useStore } from "@nanostores/react"
import { useQuery, useQueryClient } from "@tanstack/react-query"
import { useTranslation } from "react-i18next"
import { useSearchParams } from "react-router"
import { Actions, DockLocation, type TabNode } from "flexlayout-react"
import {
  MaximizeIcon,
  MinimizeIcon,
  PanelsTopLeftIcon,
  PlusIcon,
  SquareIcon,
} from "lucide-react"
import { entityIcons } from "@/lib/entity-icons"
import { PageLayout } from "@/components/base/page-layout"
import { RequestError } from "@/components/base/request-error"
import { AgentCombobox } from "@/components/agent/agent-combobox"
import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { agentNameOptions } from "@/lib/query/agent"
import {
  debugTabSets,
  narrowDebugWidth,
  stackSplitForNarrow,
} from "@/lib/debug-layout"
import { debugWorkspace } from "@/lib/debug-workspace"
import { cn } from "@/lib/utils"
import { AgentLogs } from "./agent-logs"
import { AgentTerminal } from "./agent-terminal"
import { $session, isSessionCurrent } from "@/lib/api/session"
import { DebugDockLayout, type SplitDirection } from "./debug-dock-layout"

export function DebugWorkspace() {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [params] = useSearchParams()
  const model = useStore(debugWorkspace.$layout)
  const tabs = useStore(debugWorkspace.$tabs)
  const [full, setFull] = useState(false)
  const [newGroup, setNewGroup] = useState<string | null>(null)
  const [agentId, setAgentId] = useState("")
  const [kind, setKind] = useState<"terminal" | "logs">("terminal")
  const [adding, setAdding] = useState(false)
  const [addError, setAddError] = useState<unknown>()
  const frame = useRef<HTMLDivElement>(null)
  const mounted = useRef(true)
  const deepLink = params.get("agentId") ?? ""
  const deepKind = params.get("type") === "logs" ? "logs" : "terminal"
  const nodeName = useQuery({
    ...agentNameOptions(deepLink),
    enabled: !!deepLink,
  })
  const active = () => model.getActiveTabset() ?? debugTabSets(model)[0]
  useEffect(() => {
    if (!deepLink) return
    let current = true
    const origin = $session.get()
    void queryClient
      .fetchQuery(agentNameOptions(deepLink))
      .then((node) => {
        if (!current || !isSessionCurrent(origin)) return
        debugWorkspace.openLink(
          node.agentId,
          node.name,
          deepKind,
          t(
            deepKind === "terminal"
              ? "debug.terminal.title"
              : "debug.logs.title"
          )
        )
      })
      .catch(() => {
        /* The same query's error is rendered below. */
      })
    return () => {
      current = false
    }
  }, [deepLink, deepKind, queryClient, t])
  useEffect(() => {
    mounted.current = true
    return () => {
      mounted.current = false
    }
  }, [])
  useEffect(() => {
    if (!full) return
    const previousFocus = document.activeElement
    const background = new Map<HTMLElement, boolean>()
    let branch = frame.current?.closest<HTMLElement>(".debug-workspace")
    while (branch?.parentElement) {
      for (const sibling of branch.parentElement.children)
        if (sibling !== branch && sibling instanceof HTMLElement) {
          background.set(sibling, sibling.inert)
          sibling.inert = true
        }
      branch = branch.parentElement
    }
    const initialFocus =
      frame.current?.querySelector<HTMLElement>(
        '[role="tab"][aria-selected="true"]'
      ) ?? frame.current?.querySelector<HTMLButtonElement>("button")
    initialFocus?.focus()
    const escape = (event: KeyboardEvent) => {
      if (event.key === "Escape") setFull(false)
    }
    const previousOverflow = document.body.style.overflow
    document.body.style.overflow = "hidden"
    addEventListener("keydown", escape)
    return () => {
      removeEventListener("keydown", escape)
      document.body.style.overflow = previousOverflow
      for (const [element, inert] of background) element.inert = inert
      if (previousFocus instanceof HTMLElement && previousFocus.isConnected)
        previousFocus.focus({ preventScroll: true })
    }
  }, [full])
  useLayoutEffect(() => {
    const workspace = frame.current!
    const resize = () => {
      if (
        innerWidth < narrowDebugWidth &&
        stackSplitForNarrow(debugWorkspace.$layout.get())
      )
        debugWorkspace.sync()
      const viewport = window.visualViewport
      workspace.style.height =
        Math.max(
          120,
          (viewport?.height ?? innerHeight) +
            (viewport?.offsetTop ?? 0) -
            workspace.getBoundingClientRect().top -
            (full ? 0 : 16)
        ) + "px"
    }
    resize()
    const observer = new ResizeObserver(resize)
    observer.observe(workspace.parentElement!)
    window.visualViewport?.addEventListener("resize", resize)
    addEventListener("resize", resize)
    return () => {
      observer.disconnect()
      window.visualViewport?.removeEventListener("resize", resize)
      removeEventListener("resize", resize)
    }
  }, [full])
  function split(groupId: string, direction: SplitDirection) {
    model.doAction(
      Actions.addTab(
        {
          type: "tab",
          id: debugWorkspace.nextId("empty"),
          name: t("debug.newArea"),
          component: "empty",
        },
        groupId,
        DockLocation[direction],
        -1,
        true
      )
    )
    if (innerWidth < narrowDebugWidth) stackSplitForNarrow(model)
    debugWorkspace.sync()
  }
  function normal() {
    const target = active()
    if (!target) return
    const maximized = model.getMaximizedTabset()
    if (maximized) model.doAction(Actions.maximizeToggle(maximized.getId()))
    for (const group of debugTabSets(model))
      if (group !== target)
        for (const tab of [...group.getChildren()])
          model.doAction(
            Actions.moveNode(
              tab.getId(),
              target.getId(),
              DockLocation.CENTER,
              -1,
              false
            )
          )
    const placeholders = target
      .getChildren()
      .filter((tab) => (tab as TabNode).getComponent() === "empty")
    for (const tab of placeholders.slice(Object.keys(tabs).length ? 0 : 1))
      model.doAction(Actions.deleteTab(tab.getId()))
    debugWorkspace.sync()
  }
  async function create() {
    if (adding || !agentId || !newGroup) return
    setAdding(true)
    setAddError(undefined)
    const origin = $session.get()
    try {
      const node = await queryClient.fetchQuery(agentNameOptions(agentId))
      if (!mounted.current || !isSessionCurrent(origin)) return
      debugWorkspace.open(
        newGroup,
        node.agentId,
        node.name,
        kind,
        t(kind === "terminal" ? "debug.terminal.title" : "debug.logs.title")
      )
      setNewGroup(null)
    } catch (error) {
      if (mounted.current && isSessionCurrent(origin)) setAddError(error)
    } finally {
      if (mounted.current && isSessionCurrent(origin)) setAdding(false)
    }
  }
  function factory(node: TabNode) {
    const tab = tabs[node.getId()]
    if (tab?.terminal)
      return <AgentTerminal session={tab.terminal} name={tab.name} />
    if (tab?.logs) return <AgentLogs stream={tab.logs} name={tab.name} />
    return (
      <div className="flex size-full flex-col items-center justify-center gap-3 p-4 text-center">
        <p className="text-ui color-muted">{t("debug.emptyArea")}</p>
        <Button onClick={() => setNewGroup(node.getParent()!.getId())}>
          <PlusIcon data-icon="inline-start" />
          {t("debug.newSession")}
        </Button>
      </div>
    )
  }
  return (
    <div
      className={cn(
        "debug-workspace min-w-0",
        full && "fixed inset-0 z-40 overflow-hidden bg-background"
      )}
      data-fullscreen={full}
      role={full ? "dialog" : undefined}
      aria-modal={full || undefined}
      aria-label={full ? t("debug.title") : undefined}
    >
      <PageLayout
        title={t("debug.title")}
        titleExtra={
          <span className="text-ui color-muted">
            {`${t("debug.tabCount", { count: Object.keys(tabs).length })} · ${t("debug.areaCount", { count: debugTabSets(model).length })}`}
          </span>
        }
        actions={
          <>
            <div className="flex">
              <Button
                variant="outline"
                aria-pressed={debugTabSets(model).length === 1}
                onClick={normal}
              >
                <SquareIcon data-icon="inline-start" />
                {t("debug.normal")}
              </Button>
              <Button
                variant="outline"
                className="border-l-0"
                aria-pressed={debugTabSets(model).length > 1}
                onClick={() => {
                  const group = active()
                  if (group)
                    split(
                      group.getId(),
                      innerWidth < narrowDebugWidth ? "BOTTOM" : "RIGHT"
                    )
                }}
              >
                <PanelsTopLeftIcon data-icon="inline-start" />
                {t("debug.splitMode")}
              </Button>
            </div>
            <Button variant="outline" onClick={() => setFull(!full)}>
              {full ? (
                <MinimizeIcon data-icon="inline-start" />
              ) : (
                <MaximizeIcon data-icon="inline-start" />
              )}
              {t(full ? "debug.exitFullscreen" : "debug.fullscreen")}
            </Button>
            <Button onClick={() => setNewGroup(active()?.getId() ?? null)}>
              <PlusIcon data-icon="inline-start" />
              {t("debug.newSession")}
            </Button>
          </>
        }
      >
        {!full && nodeName.error && <RequestError error={nodeName.error} />}
        <div
          ref={frame}
          className="relative min-h-0 min-w-0 text-ui"
          role="group"
          aria-label={t("debug.title")}
        >
          <DebugDockLayout
            model={model}
            factory={factory}
            onChange={debugWorkspace.sync}
            onNew={setNewGroup}
            onSplit={split}
            onExitFullscreen={full ? () => setFull(false) : undefined}
          />
        </div>
      </PageLayout>
      <Dialog
        open={newGroup !== null}
        onOpenChange={(open) => {
          if (!open && !adding) setNewGroup(null)
        }}
      >
        <DialogContent className="text-body">
          <DialogHeader>
            <DialogTitle className="text-section">
              {t("debug.newSession")}
            </DialogTitle>
            <DialogDescription className="text-ui">
              {t("debug.sessionDescription")}
            </DialogDescription>
          </DialogHeader>
          <AgentCombobox
            value={agentId}
            onChange={setAgentId}
            disabled={adding}
          />
          <div
            className="flex gap-2"
            role="group"
            aria-label={t("debug.sessionType")}
          >
            <Button
              variant={kind === "terminal" ? "secondary" : "outline"}
              aria-pressed={kind === "terminal"}
              onClick={() => setKind("terminal")}
              disabled={adding}
            >
              <entityIcons.terminal data-icon="inline-start" />
              {t("debug.terminal.title")}
            </Button>
            <Button
              variant={kind === "logs" ? "secondary" : "outline"}
              aria-pressed={kind === "logs"}
              onClick={() => setKind("logs")}
              disabled={adding}
            >
              <entityIcons.logs data-icon="inline-start" />
              {t("debug.logs.title")}
            </Button>
          </div>
          <p className="text-ui color-muted">
            {t(
              kind === "terminal"
                ? "debug.terminal.description"
                : "debug.logs.description"
            )}
          </p>
          {!!addError && <RequestError error={addError} />}
          <DialogFooter>
            <Button
              variant="outline"
              disabled={adding}
              onClick={() => setNewGroup(null)}
            >
              {t("common.actions.cancel")}
            </Button>
            <Button disabled={!agentId || adding} onClick={() => void create()}>
              {t("debug.open")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  )
}
