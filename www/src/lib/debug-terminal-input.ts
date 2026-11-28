export function terminalControlKey(value: string): string | undefined {
  if (value.length !== 1) return undefined
  const upper = value.toUpperCase()
  if (upper === " ") return "\0"
  if (upper === "?") return "\x7f"
  const code = upper.charCodeAt(0)
  return code >= 64 && code <= 95 ? String.fromCharCode(code & 31) : undefined
}

export type TerminalKey =
  | "esc"
  | "tab"
  | "up"
  | "down"
  | "left"
  | "right"
  | "enter"
  | "ctrl-c"
  | "ctrl-d"
  | "ctrl-z"
  | "home"
  | "end"
export function terminalKeySequence(
  key: TerminalKey,
  applicationCursor: boolean
): string {
  const cursors: Partial<Record<TerminalKey, string>> = {
    up: "A",
    down: "B",
    right: "C",
    left: "D",
    home: "H",
    end: "F",
  }
  const cursor = cursors[key]
  if (cursor) return "\x1b" + (applicationCursor ? "O" : "[") + cursor
  const controls: Partial<Record<TerminalKey, string>> = {
    esc: "\x1b",
    tab: "\t",
    enter: "\r",
    "ctrl-c": "\x03",
    "ctrl-d": "\x04",
    "ctrl-z": "\x1a",
  }
  return controls[key]!
}
