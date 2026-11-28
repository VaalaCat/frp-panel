import { Terminal } from "@xterm/xterm"
import { FitAddon } from "@xterm/addon-fit"
import { getAgentPTYURL } from "./api/agent"
import { $session } from "./api/session"
import type { DebugConnection } from "./debug-logs"
import { terminalControlKey } from "./debug-terminal-input"
import {
  $terminalAppearance,
  terminalFonts,
} from "./appearance/terminal-preferences"

export type AgentTerminalSnapshot = { connection: DebugConnection }

export class AgentTerminalSession {
  readonly terminal = new Terminal({
    cursorBlink: true,
    scrollback: 5000,
    disableStdin: true,
  })
  readonly fit = new FitAddon()
  private socket?: WebSocket
  private readonly listeners = new Set<() => void>()
  private snapshot: AgentTerminalSnapshot = { connection: "disconnected" }
  private ctrlPending = false
  readonly agentId: string
  constructor(agentId: string) {
    this.agentId = agentId
    this.terminal.loadAddon(this.fit)
    this.terminal.onData((data) => {
      const input = this.ctrlPending ? (terminalControlKey(data) ?? data) : data
      if (this.ctrlPending) {
        this.ctrlPending = false
        this.publish(this.snapshot.connection)
      }
      if (input !== undefined) this.send(input)
    })
  }
  attach(container: HTMLElement) {
    const terminal = this.terminal
    if (terminal.element) container.append(terminal.element)
    else terminal.open(container)
    const canvas = document.createElement("canvas")
    canvas.width = canvas.height = 1
    const context = canvas.getContext("2d")!
    function color(token: string) {
      const probe = document.createElement("span")
      probe.style.color = `var(${token})`
      container.append(probe)
      context.fillStyle = getComputedStyle(probe).color
      probe.remove()
      context.fillRect(0, 0, 1, 1)
      const [r, g, b] = context.getImageData(0, 0, 1, 1).data
      return `rgb(${r}, ${g}, ${b})`
    }
    function theme() {
      const prefs = $terminalAppearance.get()
      terminal.options.fontFamily = terminalFonts[prefs.font]
      terminal.options.fontSize = prefs.fontSize
      terminal.options.lineHeight = prefs.lineHeight
      terminal.options.theme = {
        background: color("--background"),
        foreground: color("--foreground"),
        cursor: color("--foreground"),
        selectionBackground: color("--muted"),
      }
    }
    let frame = 0
    const fit = () => {
      cancelAnimationFrame(frame)
      frame = requestAnimationFrame(() => {
        if (
          !container.isConnected ||
          container.clientWidth <= 0 ||
          container.clientHeight <= 0
        )
          return
        const size = this.fit.proposeDimensions()
        if (
          size &&
          (size.cols !== terminal.cols || size.rows !== terminal.rows)
        ) {
          this.fit.fit()
          this.resize()
        }
      })
    }
    theme()
    fit()
    const stopAppearance = $terminalAppearance.listen(() => {
      theme()
      fit()
    })
    void document.fonts.ready.then(() => {
      if (container.isConnected) fit()
    })
    const observer = new ResizeObserver(fit)
    observer.observe(container)
    const appearance = new MutationObserver(() => {
      theme()
      fit()
    })
    appearance.observe(document.documentElement, {
      attributes: true,
      attributeFilter: ["class", "style"],
    })
    return () => {
      observer.disconnect()
      appearance.disconnect()
      stopAppearance()
      cancelAnimationFrame(frame)
    }
  }
  getSnapshot = () => this.snapshot
  subscribe = (listener: () => void) => {
    this.listeners.add(listener)
    return () => {
      this.listeners.delete(listener)
    }
  }
  get controlPending() {
    return this.ctrlPending
  }
  setControlPending = (pending: boolean) => {
    this.ctrlPending = pending
    this.publish(this.snapshot.connection)
  }
  private publish(connection: DebugConnection) {
    this.snapshot = { connection }
    this.terminal.options.disableStdin = connection !== "connected"
    for (const listener of this.listeners) listener()
  }
  connect = () => {
    this.disconnect()
    this.publish("connecting")
    const socket = (this.socket = new WebSocket(
      getAgentPTYURL(this.agentId, {
        token: $session.get().token,
        width: this.terminal.cols,
        height: this.terminal.rows,
      })
    ))
    socket.binaryType = "arraybuffer"
    socket.onmessage = (event: MessageEvent<ArrayBuffer | string>) => {
      if (this.socket !== socket) return
      if (this.snapshot.connection !== "connected") {
        this.publish("connected")
        this.resize()
      }
      this.terminal.write(
        typeof event.data === "string" ? event.data : new Uint8Array(event.data)
      )
    }
    socket.onerror = () => {
      if (this.socket === socket) this.publish("error")
    }
    socket.onclose = () => {
      if (this.socket !== socket) return
      this.socket = undefined
      this.ctrlPending = false
      this.publish(
        this.snapshot.connection === "connecting" ||
          this.snapshot.connection === "error"
          ? "error"
          : "disconnected"
      )
    }
  }
  send = (data: string) => {
    if (
      this.socket?.readyState === WebSocket.OPEN &&
      this.snapshot.connection === "connected"
    )
      this.socket.send(JSON.stringify({ data }))
  }
  sendKey = (data: string) => {
    this.setControlPending(false)
    this.send(data)
    this.terminal.focus()
  }
  resize = () => {
    if (
      this.socket?.readyState === WebSocket.OPEN &&
      this.snapshot.connection === "connected"
    )
      this.socket.send(
        JSON.stringify({
          height: this.terminal.rows,
          width: this.terminal.cols,
        })
      )
  }
  disconnect = () => {
    const socket = this.socket
    this.socket = undefined
    socket?.close()
    this.ctrlPending = false
    this.publish("disconnected")
  }
  dispose() {
    this.disconnect()
    this.terminal.dispose()
    this.listeners.clear()
  }
}
