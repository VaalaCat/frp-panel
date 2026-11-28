import {
  useCallback,
  useEffect,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
} from "react"
import { createHighlighterCore, type HighlighterCore } from "shiki/core"
import { createJavaScriptRegexEngine } from "shiki/engine/javascript"
import javascript from "shiki/langs/javascript.mjs"
import { Textarea } from "@/components/ui/textarea"

const highlighterPromise = createHighlighterCore({
  engine: createJavaScriptRegexEngine(),
  langs: [
    javascript,
    {
      name: "capnp",
      scopeName: "source.capnp",
      repository: {},
      patterns: [
        { name: "variable.template", match: "\\{\\{.*?\\}\\}" },
        { name: "comment.line", match: "#.*$" },
        {
          name: "string.quoted.double",
          begin: '"',
          end: '"',
          patterns: [{ name: "constant.character.escape", match: "\\\\." }],
        },
        {
          name: "keyword.control",
          match: "\\b(using|import|const|embed|struct|enum|interface)\\b",
        },
        { name: "constant.numeric", match: "\\b\\d+\\b" },
      ],
    },
  ],
  themes: [
    {
      name: "worker-console",
      fg: "var(--foreground)",
      bg: "var(--background)",
      settings: [
        {
          scope: "comment",
          settings: { foreground: "var(--muted-foreground)" },
        },
        { scope: "string", settings: { foreground: "var(--success)" } },
        {
          scope: ["constant.numeric", "variable.template"],
          settings: { foreground: "var(--warning)" },
        },
      ],
    },
  ],
})

export function WorkerPlainEditor({
  disabled = false,
  value,
  language,
  label,
  onChange,
}: {
  disabled?: boolean
  value: string
  language: "javascript" | "capnp"
  label: string
  onChange: (value: string) => void
}) {
  const [highlighter, setHighlighter] = useState<HighlighterCore>()
  const [composing, setComposing] = useState(false)
  const highlightRef = useRef<HTMLPreElement>(null)
  const textareaRef = useRef<HTMLTextAreaElement>(null)

  useEffect(() => {
    let disposed = false
    void highlighterPromise
      .then((loaded) => {
        if (!disposed) setHighlighter(loaded)
      })
      .catch(() => {
        // 高亮加载失败时仍保留原生编辑和草稿。
      })
    return () => {
      disposed = true
    }
  }, [])

  const tokens = useMemo(
    () =>
      highlighter?.codeToTokensBase(value, {
        lang: language,
        theme: "worker-console",
      }),
    [highlighter, value, language]
  )

  const syncScroll = useCallback(() => {
    if (!highlightRef.current || !textareaRef.current) return
    highlightRef.current.style.width = `${textareaRef.current.clientWidth}px`
    highlightRef.current.scrollTop = textareaRef.current.scrollTop
    highlightRef.current.scrollLeft = textareaRef.current.scrollLeft
  }, [])
  useLayoutEffect(syncScroll, [syncScroll, tokens, value])
  useEffect(() => {
    const observer = new ResizeObserver(syncScroll)
    observer.observe(textareaRef.current!)
    return () => observer.disconnect()
  }, [syncScroll])

  return (
    <div
      className="worker-editor-plain relative h-full min-h-0"
      data-highlighted={!!tokens}
      data-composing={composing}
    >
      <pre
        ref={highlightRef}
        aria-hidden="true"
        className="worker-editor-highlight absolute inset-0 m-0 overflow-hidden border-0 p-3"
      >
        {tokens
          ? tokens.map((line, lineIndex) => (
              <span key={lineIndex}>
                {line.map((token, tokenIndex) => (
                  <span key={tokenIndex} style={{ color: token.color }}>
                    {token.content}
                  </span>
                ))}
                {lineIndex < tokens.length - 1 ? "\n" : ""}
              </span>
            ))
          : value}
        {"\n"}
      </pre>
      <Textarea
        readOnly={disabled}
        ref={textareaRef}
        aria-label={label}
        className="worker-editor-input relative h-full min-h-0 resize-none border-0 bg-transparent p-3 shadow-none focus-visible:ring-0 dark:bg-transparent"
        value={value}
        onChange={(event) => onChange(event.target.value)}
        onScroll={syncScroll}
        onCompositionStart={() => setComposing(true)}
        onCompositionEnd={() => setComposing(false)}
        spellCheck={false}
        autoCapitalize="none"
        autoCorrect="off"
        wrap="soft"
      />
    </div>
  )
}
