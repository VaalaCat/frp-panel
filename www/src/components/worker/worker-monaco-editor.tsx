import { useTranslation } from "react-i18next"
import { useEffect, useRef } from "react"
import { useIsMobile } from "@/hooks/use-mobile"
import Editor, { loader } from "@monaco-editor/react"
import * as monaco from "monaco-editor/editor/editor.api.js"
import EditorWorker from "monaco-editor/editor/editor.worker?worker"
import TypeScriptWorker from "monaco-editor/language/typescript/ts.worker?worker"
// 语言 worker 会延迟加载这些扩展，需在首次初始化服务前完成注册。
import "monaco-editor/features/register.all.js"
import "monaco-editor/languages/definitions/javascript/register.js"
import "monaco-editor/language/typescript/monaco.contribution.js"

self.MonacoEnvironment = {
  getWorker: (_moduleId: string, label: string) =>
    label === "typescript" || label === "javascript"
      ? new TypeScriptWorker()
      : new EditorWorker(),
}
loader.config({ monaco })

monaco.languages.register({ id: "capnp" })
monaco.languages.setMonarchTokensProvider("capnp", {
  tokenizer: {
    root: [
      [/\{\{.*?\}\}/, "variable"],
      [/#.*$/, "comment"],
      [/"[^"\n]*"/, "string"],
      [/\b(using|import|const|embed|struct|enum|interface)\b/, "keyword"],
      [/\b\d+\b/, "number"],
    ],
  },
})

function applyEditorTheme() {
  const root = document.documentElement
  const styles = getComputedStyle(root)
  const context = document.createElement("canvas").getContext("2d")!
  const color = (name: string) => {
    context.clearRect(0, 0, 1, 1)
    context.fillStyle = styles.getPropertyValue(name).trim()
    context.fillRect(0, 0, 1, 1)
    return (
      "#" +
      [...context.getImageData(0, 0, 1, 1).data]
        .slice(0, 3)
        .map((v) => v.toString(16).padStart(2, "0"))
        .join("")
    )
  }
  const foreground = color("--foreground")
  const background = color("--background")
  monaco.editor.defineTheme("worker-console", {
    base: root.classList.contains("dark") ? "vs-dark" : "vs",
    inherit: true,
    rules: [
      { token: "", foreground: foreground.slice(1) },
      { token: "keyword", foreground: foreground.slice(1) },
      { token: "comment", foreground: color("--muted-foreground").slice(1) },
      { token: "string", foreground: color("--success").slice(1) },
      { token: "number", foreground: color("--warning").slice(1) },
      { token: "variable", foreground: color("--warning").slice(1) },
    ],
    colors: {
      "editor.background": background,
      "editor.foreground": foreground,
      "editorGutter.background": background,
      "editorLineNumber.foreground": color("--muted-foreground"),
      "editorLineNumber.activeForeground": foreground,
      "editorCursor.foreground": foreground,
      "editor.selectionBackground": color("--accent"),
      "editor.lineHighlightBackground": color("--muted") + "66",
      "editorWidget.background": background,
      "editorWidget.border": color("--border"),
      "input.background": background,
      "input.foreground": foreground,
      focusBorder: color("--ring"),
    },
  })
  monaco.editor.setTheme("worker-console")
}

export default function WorkerMonacoEditor({
  disabled = false,
  value,
  language,
  label,
  onChange,
  path,
  onModel,
}: {
  disabled?: boolean
  value: string
  language: "javascript" | "capnp"
  label: string
  onChange: (value: string) => void
  path: string
  onModel: (model: monaco.editor.ITextModel | null) => void
}) {
  const { t } = useTranslation()
  const mobile = useIsMobile()
  const editorRef = useRef<monaco.editor.IStandaloneCodeEditor | null>(null)
  useEffect(() => {
    const update = () => {
      applyEditorTheme()
      editorRef.current?.layout()
    }
    update()
    const observer = new MutationObserver(update)
    observer.observe(document.documentElement, {
      attributes: true,
      attributeFilter: ["class", "data-theme", "data-body-font"],
    })
    return () => observer.disconnect()
  }, [])
  return (
    <div className="h-full min-w-0">
      <Editor
        height="100%"
        path={path}
        keepCurrentModel
        saveViewState
        language={language}
        value={value}
        theme="worker-console"
        loading={
          <span className="text-ui color-muted">
            {t("worker.loadingEditor")}
          </span>
        }
        onChange={(content) => onChange(content ?? "")}
        onMount={(editor) => {
          editorRef.current = editor
          const model = editor.getModel()
          if (model && model.getValue() !== value) model.setValue(value)
          onModel(model)
          applyEditorTheme()
        }}
        options={{
          readOnly: disabled,
          ariaLabel: label,
          automaticLayout: true,
          fontFamily: '"JetBrains Mono Variable", monospace',
          fontSize: 12,
          lineHeight: 20,
          minimap: { enabled: false },
          scrollBeyondLastLine: false,
          scrollbar: { alwaysConsumeMouseWheel: false },
          padding: { top: 12, bottom: 12 },
          lineNumbersMinChars: 3,
          tabSize: 2,
          folding: true,
          wordWrap: mobile ? "on" : "off",
          renderLineHighlight: "line",
          overviewRulerLanes: 0,
        }}
      />
    </div>
  )
}
