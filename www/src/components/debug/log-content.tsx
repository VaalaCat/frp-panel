import AnsiModule from "ansi-to-react"
import { createElement } from "react"

const Ansi =
  (AnsiModule as typeof AnsiModule & { default?: typeof AnsiModule }).default ??
  AnsiModule

export function LogContent({
  raw,
  compact = false,
}: {
  raw: string
  compact?: boolean
}) {
  return createElement(Ansi, {
    className: "log-ansi",
    // ponytail: 含背景或扩展色时整行保留原色，需混合主题色时再按片段渲染。
    // eslint-disable-next-line no-control-regex -- 匹配 ANSI 扩展颜色序列。
    useClasses: !/\u001b\[(?:\d+;)*(?:38;|4[0-8](?:;|m)|10[0-7](?:;|m))/.test(raw),
    children: compact ? raw.replace(/\r\n|\r|\n/g, " ↵ ") : raw,
  })
}
