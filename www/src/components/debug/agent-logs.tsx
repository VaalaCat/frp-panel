import { useLayoutEffect, useRef, useState, useSyncExternalStore } from "react"
import { useTranslation } from "react-i18next"
import {
  ChevronRightIcon,
  DownloadIcon,
  EraserIcon,
  PauseIcon,
  PlayIcon,
  RefreshCwIcon,
  HistoryIcon,
  LoaderCircleIcon,
} from "lucide-react"
import { Input } from "@/components/ui/input"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { getRequestErrorMessage } from "@/lib/api/request"
import {
  AgentLogStream,
  downloadAgentLogs,
  stripLogANSI,
} from "@/lib/debug-logs"
import { DebugPanel, DebugPanelAction } from "./debug-panel"
import { LogContent } from "./log-content"

export function AgentLogs({
  stream,
  name,
}: {
  stream: AgentLogStream
  name: string
}) {
  const { t } = useTranslation()
  const snapshot = useSyncExternalStore(stream.subscribe, stream.getSnapshot)
  const [query, setQuery] = useState("")
  const [pkg, setPackage] = useState("all")
  const [paused, setPaused] = useState(false)
  const [clearAfter, setClearAfter] = useState("")
  const container = useRef<HTMLDivElement>(null)
  const historyAnchor = useRef<{ id: string; top: number } | undefined>(
    undefined
  )
  const packages = [
    ...new Set(snapshot.entries.map((entry) => entry.package).filter(Boolean)),
  ]
  const rows = snapshot.entries.filter(
    (entry) =>
      entry.id > clearAfter &&
      (pkg === "all" || entry.package === pkg) &&
      stripLogANSI(entry.raw)
        .toLocaleLowerCase()
        .includes(query.toLocaleLowerCase())
  )
  useLayoutEffect(() => {
    if (!container.current) return
    if (historyAnchor.current && !snapshot.loadingHistory) {
      const anchor = historyAnchor.current
      const row = Array.from(
        container.current.querySelectorAll<HTMLElement>("[data-log-id]")
      ).find((row) => row.dataset.logId === anchor.id)
      if (row)
        container.current.scrollTop +=
          row.getBoundingClientRect().top - anchor.top
      historyAnchor.current = undefined
    } else if (!paused && !historyAnchor.current)
      container.current.scrollTop = container.current.scrollHeight
  }, [snapshot.entries, paused, snapshot.loadingHistory])
  const message = snapshot.error
    ? getRequestErrorMessage(snapshot.error, t)
    : snapshot.historyFull
      ? t("debug.logs.historyFull")
      : snapshot.truncated
        ? t("debug.logs.truncated")
        : undefined
  function loadOlder() {
    const host = container.current
    const row =
      host &&
      Array.from(host.querySelectorAll<HTMLElement>("[data-log-id]")).find(
        (row) =>
          row.getBoundingClientRect().bottom >= host.getBoundingClientRect().top
      )
    if (row)
      historyAnchor.current = {
        id: row.dataset.logId!,
        top: row.getBoundingClientRect().top,
      }
    setPaused(true)
    setClearAfter("")
    stream.loadOlder()
  }
  return (
    <DebugPanel
      name={`${name} · ${t("debug.logs.title")}`}
      connection={snapshot.connection}
      filters={
        <>
          <Select
            value={pkg}
            onValueChange={(value) => setPackage(value ?? "all")}
            items={[
              { value: "all", label: t("debug.logs.allPackages") },
              ...packages.map((value) => ({ value, label: value })),
            ]}
          >
            <SelectTrigger
              className="max-w-32"
              aria-label={t("debug.logs.package")}
            >
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="all">{t("debug.logs.allPackages")}</SelectItem>
              {packages.map((value) => (
                <SelectItem key={value} value={value}>
                  {value}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          <Input
            className="w-28"
            value={query}
            onChange={(event) => setQuery(event.target.value)}
            placeholder={t("debug.logs.search")}
            aria-label={t("debug.logs.search")}
          />
        </>
      }
      actions={
        <>
          <DebugPanelAction
            label={t("debug.logs.loadOlder")}
            disabledReason={
              snapshot.loadingHistory
                ? t("common.loading")
                : snapshot.historyFull
                  ? t("debug.logs.historyFull")
                  : !snapshot.hasMore
                    ? t(
                        !snapshot.before && snapshot.connection !== "connected"
                          ? "debug.logs.historyUnavailable"
                          : snapshot.truncated
                            ? "debug.logs.truncated"
                            : "debug.logs.noEarlierLogs"
                      )
                    : undefined
            }
            disabled={
              !snapshot.hasMore ||
              snapshot.loadingHistory ||
              snapshot.historyFull
            }
            onClick={loadOlder}
          >
            {snapshot.loadingHistory ? (
              <LoaderCircleIcon className="animate-spin" />
            ) : (
              <HistoryIcon />
            )}
          </DebugPanelAction>
          <DebugPanelAction
            label={t(paused ? "debug.logs.follow" : "debug.logs.pause")}
            aria-pressed={paused}
            onClick={() => setPaused(!paused)}
          >
            {paused ? <PlayIcon /> : <PauseIcon />}
          </DebugPanelAction>
          <DebugPanelAction
            label={t("debug.clear")}
            onClick={() => setClearAfter(snapshot.lastId)}
          >
            <EraserIcon />
          </DebugPanelAction>
          <DebugPanelAction
            label={t("debug.reconnect")}
            onClick={stream.reconnect}
          >
            <RefreshCwIcon />
          </DebugPanelAction>
          <DebugPanelAction
            label={t("debug.logs.downloadBuffer")}
            disabled={!snapshot.entries.length}
            disabledReason={t("debug.logs.emptyBuffer")}
            onClick={() => downloadAgentLogs(name, snapshot.entries)}
          >
            <DownloadIcon />
          </DebugPanelAction>
        </>
      }
      message={
        message && (
          <p
            role={snapshot.error ? "alert" : "status"}
            className={
              "border-b px-2 py-1 text-ui wrap-anywhere " +
              (snapshot.error ? "color-destructive" : "color-muted")
            }
          >
            {message}
          </p>
        )
      }
      footer={
        <>
          <span className="min-w-0 truncate">
            {name} ·{" "}
            {t("debug.logs.count", {
              visible: rows.length,
              total: snapshot.entries.length,
            })}
          </span>
          <span className="shrink-0">
            {t(paused ? "debug.logs.paused" : "debug.logs.following")}
          </span>
        </>
      }
    >
      <div
        ref={container}
        className="debug-log-scroll min-h-0 flex-1 overflow-auto px-2 text-table font-mono"
      >
        <div className="debug-log-list">
          {rows.map((entry) => (
            <details
              key={entry.id}
              data-log-id={entry.id}
              className="debug-log-entry"
              onToggle={(event) => {
                if (event.currentTarget.open) setPaused(true)
              }}
            >
              <summary className="debug-log-row">
                <ChevronRightIcon aria-hidden="true" />
                <LogContent raw={entry.raw} compact />
              </summary>
              <pre className="debug-log-original">
                <LogContent raw={entry.raw} />
              </pre>
            </details>
          ))}
        </div>
        {!rows.length && (
          <p className="text-ui color-muted">
            {t(
              snapshot.entries.length
                ? "debug.logs.noMatches"
                : "debug.logs.waiting"
            )}
          </p>
        )}
      </div>
    </DebugPanel>
  )
}
