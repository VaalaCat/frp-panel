import { useLayoutEffect, useRef, useSyncExternalStore } from "react"
import { useTranslation } from "react-i18next"
import { RefreshCwIcon, EraserIcon, UnplugIcon } from "lucide-react"
import { Button } from "@/components/ui/button"
import { AgentTerminalSession } from "@/lib/debug-terminal"
import {
  terminalKeySequence,
  type TerminalKey,
} from "@/lib/debug-terminal-input"
import { DebugPanel, DebugPanelAction } from "./debug-panel"
import "@xterm/xterm/css/xterm.css"

const keys: { key: TerminalKey | "ctrl"; label: string }[] = [
  { key: "esc", label: "Esc" },
  { key: "tab", label: "Tab" },
  { key: "ctrl", label: "Ctrl" },
  { key: "up", label: "↑" },
  { key: "down", label: "↓" },
  { key: "left", label: "←" },
  { key: "right", label: "→" },
  { key: "enter", label: "Enter" },
  { key: "ctrl-c", label: "Ctrl+C" },
  { key: "ctrl-d", label: "Ctrl+D" },
  { key: "ctrl-z", label: "Ctrl+Z" },
  { key: "home", label: "Home" },
  { key: "end", label: "End" },
]

function TerminalKeys({ session }: { session: AgentTerminalSession }) {
  const { t } = useTranslation()
  const snapshot = useSyncExternalStore(session.subscribe, session.getSnapshot)
  return (
    <div
      className="debug-terminal-keys"
      role="toolbar"
      aria-label={t("debug.terminal.keys")}
    >
      {keys.map(({ key, label }) => (
        <Button
          key={key}
          variant="outline"
          className="min-w-10 shrink-0 font-mono"
          disabled={snapshot.connection !== "connected"}
          aria-label={t(`debug.terminal.key.${key}`, { defaultValue: label })}
          aria-pressed={key === "ctrl" ? session.controlPending : undefined}
          onPointerDown={(event) => {
            event.preventDefault()
          }}
          onClick={() => {
            session.terminal.focus()
            if (key === "ctrl")
              session.setControlPending(!session.controlPending)
            else
              session.sendKey(
                terminalKeySequence(
                  key,
                  session.terminal.modes.applicationCursorKeysMode
                )
              )
          }}
        >
          {label}
        </Button>
      ))}
    </div>
  )
}

export function AgentTerminal({
  session,
  name,
}: {
  session: AgentTerminalSession
  name: string
}) {
  const { t } = useTranslation()
  const host = useRef<HTMLDivElement>(null)
  const snapshot = useSyncExternalStore(session.subscribe, session.getSnapshot)
  useLayoutEffect(() => session.attach(host.current!), [session])
  return (
    <div className="flex h-full min-h-0 flex-col">
      <DebugPanel
        name={`${name} · ${t("debug.terminal.title")}`}
        connection={snapshot.connection}
        actions={
          <>
            <DebugPanelAction
              label={t("debug.clear")}
              onClick={() => session.terminal.clear()}
            >
              <EraserIcon />
            </DebugPanelAction>
            <DebugPanelAction
              label={t("debug.reconnect")}
              onClick={session.connect}
            >
              <RefreshCwIcon />
            </DebugPanelAction>
            <DebugPanelAction
              label={t("debug.disconnect")}
              onClick={session.disconnect}
              disabled={snapshot.connection === "disconnected"}
              disabledReason={t("debug.terminal.alreadyDisconnected")}
            >
              <UnplugIcon />
            </DebugPanelAction>
          </>
        }
        message={
          snapshot.connection === "error" && (
            <p
              role="alert"
              className="border-b px-2 py-1 text-ui color-destructive"
            >
              {t("debug.terminal.failed")}
            </p>
          )
        }
        footer={
          <>
            <span className="min-w-0 truncate">{name}</span>
            <span>
              {session.controlPending
                ? t("debug.terminal.ctrlPending")
                : `${session.terminal.cols} × ${session.terminal.rows} · UTF-8`}
            </span>
          </>
        }
      >
        <div
          ref={host}
          className="debug-terminal-viewport min-h-0 flex-1 overflow-hidden p-2 text-terminal"
        />
      </DebugPanel>
      <TerminalKeys session={session} />
    </div>
  )
}
