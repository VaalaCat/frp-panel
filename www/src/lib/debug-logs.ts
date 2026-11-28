import { getAgentLogURL } from "./api/agent"
import { $session } from "./api/session"
import { downloadBlob } from "./utils"

export type DebugConnection =
  "connecting" | "connected" | "disconnected" | "error"
export type LogRecord = {
  id: string
  raw: string
  package: string
  timestamp: number
  level: string
}
export type AgentLogEntry = LogRecord & { bytes: number }
export type AgentLogSnapshot = {
  connection: DebugConnection
  entries: readonly AgentLogEntry[]
  lastId: string
  before: string
  hasMore: boolean
  loadingHistory: boolean
  historyFull: boolean
  truncated: boolean
  error?: Error
}

type LogFrame = {
  type: "history" | "log"
  entries: LogRecord[]
  before?: string
  hasMore?: boolean
  truncated?: boolean
}
export function parseAgentLogFrame(text: string): LogFrame {
  if (new TextEncoder().encode(text).length > 8 * 1024 * 1024)
    throw new Error("Log frame exceeds size limit")
  const frame = JSON.parse(text)
  if (frame.type === "error")
    throw new Error(
      typeof frame.message === "string" ? frame.message : "Log request failed"
    )
  if (
    !["history", "log"].includes(frame.type) ||
    !Array.isArray(frame.entries) ||
    frame.entries.length > 200
  )
    throw new Error("Invalid log frame")
  for (const record of frame.entries)
    if (
      typeof record.id !== "string" ||
      !/^\d{20}:\d{20}$/.test(record.id) ||
      typeof record.raw !== "string" ||
      typeof record.package !== "string" ||
      typeof record.level !== "string" ||
      !Number.isFinite(record.timestamp)
    )
      throw new Error("Invalid log record")
  if (
    frame.type === "history" &&
    (typeof frame.before !== "string" ||
      !/^\d{20}:\d{20}$/.test(frame.before) ||
      typeof frame.hasMore !== "boolean")
  )
    throw new Error("Invalid history frame")
  return frame
}

export function stripLogANSI(raw: string): string {
  // 包名检索和日志搜索忽略 ANSI 格式；渲染和下载继续使用原文。
  // eslint-disable-next-line no-control-regex -- ANSI escape sequences are the intended match.
  return raw.replace(/\x1b\[[0-?]*[ -/]*[@-~]/g, "")
}

export class LogBuffer {
  entries: AgentLogEntry[] = []
  bytes = 0
  lastId = ""
  private readonly ids = new Set<string>()
  append(records: readonly LogRecord[], older = false): boolean {
    const incoming = records
      .filter((record) => !this.ids.has(record.id))
      .map((record) => ({
        ...record,
        bytes: new TextEncoder().encode(JSON.stringify(record)).length,
      }))
      .sort((a, b) => (a.id < b.id ? -1 : a.id > b.id ? 1 : 0))
    const addedBytes = incoming.reduce((total, entry) => total + entry.bytes, 0)
    if (
      older &&
      (this.entries.length + incoming.length > 4096 ||
        this.bytes + addedBytes > 8 * 1024 * 1024)
    )
      return false
    for (const entry of incoming) {
      this.ids.add(entry.id)
      this.lastId = this.lastId > entry.id ? this.lastId : entry.id
    }
    if (
      incoming.length &&
      this.entries.length &&
      incoming[0].id <= this.entries.at(-1)!.id
    )
      this.entries = [...this.entries, ...incoming].sort((a, b) =>
        a.id < b.id ? -1 : a.id > b.id ? 1 : 0
      )
    else this.entries.push(...incoming)
    this.bytes += addedBytes
    let drop = 0
    while (this.entries.length - drop > 4096 || this.bytes > 8 * 1024 * 1024) {
      const entry = this.entries[drop++]
      this.bytes -= entry.bytes
      this.ids.delete(entry.id)
    }
    if (drop) this.entries = this.entries.slice(drop)
    return true
  }
}

// 会话属于标签；视图重挂载沿用 WS，历史查询使用独立短连接。
export class AgentLogStream {
  private readonly buffer = new LogBuffer()
  private readonly listeners = new Set<() => void>()
  private snapshot: AgentLogSnapshot = {
    connection: "disconnected",
    entries: [],
    lastId: "",
    before: "",
    hasMore: false,
    loadingHistory: false,
    historyFull: false,
    truncated: false,
  }
  // 重连后最新一页与断开前的缓存之间有缺口时，记下断开前的游标，补齐后换回。
  private gap?: {
    floor: string
    before: string
    hasMore: boolean
    truncated: boolean
  }
  private socket?: WebSocket
  private historySocket?: WebSocket
  private viewers = 0
  private disposed = false
  readonly agentId: string
  constructor(agentId: string) {
    this.agentId = agentId
  }
  getSnapshot = () => this.snapshot
  subscribe = (listener: () => void) => {
    this.listeners.add(listener)
    return () => {
      this.listeners.delete(listener)
    }
  }
  private publish(change: Partial<AgentLogSnapshot>) {
    this.snapshot = {
      ...this.snapshot,
      ...change,
      entries: [...this.buffer.entries],
      lastId: this.buffer.lastId,
    }
    for (const listener of this.listeners) listener()
  }
  retain() {
    if (this.disposed) throw new Error("Log subscription is closed")
    if (++this.viewers === 1) this.reconnect()
    let released = false
    return () => {
      if (released || this.disposed) return
      released = true
      if (--this.viewers === 0) this.disconnect()
    }
  }
  reconnect = () => {
    if (this.disposed || !this.viewers) return
    this.disconnect()
    this.publish({ connection: "connecting", error: undefined })
    // 每条实时连接只有第一个 history 帧（最新一页），和断开前缓存里最新的记录比较。
    const floor = this.buffer.lastId
    let awaitingHistory = true
    const socket = (this.socket = new WebSocket(
      getAgentLogURL(this.agentId, { token: $session.get().token })
    ))
    socket.onmessage = (event: MessageEvent<string>) => {
      if (this.socket !== socket) return
      try {
        const frame = parseAgentLogFrame(event.data)
        this.buffer.append(frame.entries)
        const latestPage = awaitingHistory && frame.type === "history"
        if (latestPage) awaitingHistory = false
        this.publish({
          connection: "connected",
          ...(latestPage ? this.recordGapAndAdoptCursor(frame, floor) : {}),
        })
      } catch (error) {
        this.publish({
          connection: "error",
          error:
            error instanceof Error ? error : new Error("Log connection failed"),
        })
        socket.close()
      }
    }
    socket.onerror = () => {
      if (this.socket === socket)
        this.publish({
          connection: "error",
          error: new Error("Log connection failed"),
        })
    }
    socket.onclose = () => {
      if (this.socket !== socket) return
      this.socket = undefined
      this.publish({
        connection:
          this.snapshot.connection === "connecting" ||
          this.snapshot.connection === "error"
            ? "error"
            : "disconnected",
      })
    }
  }
  // 日志 id 是「分段号:文件偏移」，看不出两条记录是否相邻：游标不比 floor 新，才说明这一页接上了旧缓存，
  // 此时什么都不改；缓存为空就直接用这一页的游标；否则记下缺口，改用这一页的游标。
  // 缺口补齐前再次重连，保留最早的那个：补齐后要回到最早断开时的游标。
  private recordGapAndAdoptCursor(
    frame: LogFrame,
    floor: string
  ): Partial<AgentLogSnapshot> {
    if (floor && frame.before! <= floor) return {}
    if (floor)
      this.gap ??= {
        floor,
        before: this.snapshot.before,
        hasMore: this.snapshot.hasMore,
        truncated: this.snapshot.truncated,
      }
    return {
      before: frame.before,
      hasMore: frame.hasMore,
      truncated: !!frame.truncated,
    }
  }
  loadOlder = () => {
    if (
      this.disposed ||
      !this.viewers ||
      this.snapshot.loadingHistory ||
      !this.snapshot.hasMore ||
      this.snapshot.historyFull
    )
      return
    this.publish({ loadingHistory: true, error: undefined })
    const socket = (this.historySocket = new WebSocket(
      getAgentLogURL(this.agentId, {
        token: $session.get().token,
        before: this.snapshot.before,
        follow: false,
      })
    ))
    socket.onmessage = (event: MessageEvent<string>) => {
      if (this.historySocket !== socket) return
      try {
        const frame = parseAgentLogFrame(event.data)
        if (frame.type !== "history")
          throw new Error("Invalid history response")
        const retained = this.buffer.append(frame.entries, true)
        let before = retained ? frame.before! : this.snapshot.before
        let hasMore = !!frame.hasMore
        let truncated = !!frame.truncated
        if (retained && this.gap) {
          if (frame.before! <= this.gap.floor) {
            // 缺口补齐，接着从断开前的游标往前翻。
            before = this.gap.before
            hasMore = this.gap.hasMore
            truncated = this.gap.truncated
            this.gap = undefined
          } else if (!hasMore) this.gap = undefined
        }
        this.publish({
          loadingHistory: false,
          before,
          hasMore,
          historyFull: !retained,
          truncated,
        })
      } catch (error) {
        this.publish({
          loadingHistory: false,
          error:
            error instanceof Error
              ? error
              : new Error("History request failed"),
        })
      }
      this.historySocket = undefined
      socket.close()
    }
    socket.onerror = () => {
      if (this.historySocket === socket)
        this.publish({
          loadingHistory: false,
          error: new Error("History request failed"),
        })
    }
    socket.onclose = () => {
      if (this.historySocket !== socket) return
      this.historySocket = undefined
      this.publish({
        loadingHistory: false,
        error: this.snapshot.error ?? new Error("History request failed"),
      })
    }
  }
  disconnect = () => {
    const socket = this.socket,
      history = this.historySocket
    this.socket = this.historySocket = undefined
    socket?.close()
    history?.close()
    this.publish({ connection: "disconnected", loadingHistory: false })
  }
  dispose() {
    this.disposed = true
    this.disconnect()
    this.listeners.clear()
  }
}

export function downloadAgentLogs(
  agentName: string,
  entries: readonly AgentLogEntry[]
) {
  const blob = new Blob(
    [
      entries
        .map((entry) =>
          entry.raw.endsWith("\n") ? entry.raw : entry.raw + "\n"
        )
        .join(""),
    ],
    {
      type: "text/plain;charset=utf-8",
    }
  )
  downloadBlob(
    blob,
    `${agentName.replace(/[\\/:*?"<>|]/g, "_")}-logs-${new Date().toISOString().replace(/[:.]/g, "-")}.log`
  )
}
