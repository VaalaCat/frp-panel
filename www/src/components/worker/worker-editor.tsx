import { useTranslation } from "react-i18next"
import {
  lazy,
  Suspense,
  useEffect,
  useLayoutEffect,
  useId,
  useRef,
  useState,
} from "react"
import type { editor } from "monaco-editor"
import { MaximizeIcon, MinimizeIcon } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogTitle } from "@/components/ui/dialog"
import { WorkerPlainEditor } from "./worker-plain-editor"
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group"
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@/components/ui/tooltip"

const WorkerMonacoEditor = lazy(() => import("./worker-monaco-editor"))

export function WorkerEditor({
  value,
  language,
  label,
  name = label,
  onChange,
  disabled = false,
  fillViewport = false,
}: {
  value: string
  disabled?: boolean
  fillViewport?: boolean
  language: "javascript" | "capnp"
  label: string
  name?: string
  onChange: (value: string) => void
}) {
  const { t } = useTranslation()
  const editorId = useId()
  const [editorMode, setEditorMode] = useState(() =>
    window.matchMedia("(max-width: 767px)").matches ? "plain" : "monaco"
  )
  const [fullscreen, setFullscreen] = useState(false)
  const frameRef = useRef<HTMLDivElement>(null)
  const fullscreenRef = useRef<HTMLDivElement>(null)
  const fullscreenButtonRef = useRef<HTMLButtonElement>(null)
  const modelRef = useRef<editor.ITextModel | null>(null)

  useEffect(() => () => modelRef.current?.dispose(), [])

  useLayoutEffect(() => {
    if (!fillViewport) return
    const frame = frameRef.current!
    const viewport = window.visualViewport
    const resize = () => {
      if (!frame.getClientRects().length) return
      const top = frame.getBoundingClientRect().top + window.scrollY
      frame.style.height =
        Math.max(120, (viewport?.height ?? innerHeight) - top - 16) + "px"
    }
    resize()
    const observer = new ResizeObserver(resize)
    observer.observe(frame)
    observer.observe(frame.closest("section")!)
    viewport?.addEventListener("resize", resize)
    window.addEventListener("resize", resize)
    return () => {
      observer.disconnect()
      viewport?.removeEventListener("resize", resize)
      window.removeEventListener("resize", resize)
    }
  }, [fillViewport])

  useEffect(() => {
    if (!fullscreen) return
    const viewport = window.visualViewport
    const update = () => {
      const popup = fullscreenRef.current
      if (!popup) return
      Object.assign(popup.style, {
        top: `${viewport?.offsetTop ?? 0}px`,
        left: `${viewport?.offsetLeft ?? 0}px`,
        width: `${viewport?.width ?? window.innerWidth}px`,
        height: `${viewport?.height ?? window.innerHeight}px`,
      })
    }
    update()
    viewport?.addEventListener("resize", update)
    viewport?.addEventListener("scroll", update)
    window.addEventListener("resize", update)
    return () => {
      viewport?.removeEventListener("resize", update)
      viewport?.removeEventListener("scroll", update)
      window.removeEventListener("resize", update)
    }
  }, [fullscreen])

  const surface = (
    <div className="flex h-full min-h-0 min-w-0 flex-col bg-background">
      <div className="worker-editor-toolbar flex shrink-0 items-center gap-1 p-1">
        <span className="min-w-0 flex-1 truncate px-1 text-ui">{name}</span>
        <ToggleGroup
          aria-label={t("worker.editorLabel", { label })}
          value={[editorMode]}
          spacing={1}
          onValueChange={(modes) => {
            if (modes.length) setEditorMode(modes[0])
          }}
        >
          <ToggleGroupItem value="plain" className="text-ui">
            {t("worker.plainEditor")}
          </ToggleGroupItem>
          <ToggleGroupItem value="monaco" className="text-ui">
            Monaco
          </ToggleGroupItem>
        </ToggleGroup>
        <Tooltip>
          <TooltipTrigger
            render={
              <Button
                ref={fullscreen ? undefined : fullscreenButtonRef}
                variant="ghost"
                size="icon"
                aria-label={t(
                  fullscreen ? "worker.exitFullscreen" : "worker.fullscreen"
                )}
                onClick={() => setFullscreen(!fullscreen)}
              />
            }
          >
            {fullscreen ? <MinimizeIcon /> : <MaximizeIcon />}
          </TooltipTrigger>
          <TooltipContent className="text-ui">
            {t(fullscreen ? "worker.exitFullscreenHint" : "worker.fullscreen")}
          </TooltipContent>
        </Tooltip>
      </div>
      <div className="min-h-0 flex-1 overflow-hidden">
        {editorMode === "plain" ? (
          <WorkerPlainEditor
            disabled={disabled}
            label={label}
            language={language}
            value={value}
            onChange={onChange}
          />
        ) : (
          <Suspense
            fallback={
              <span className="p-3 text-ui color-muted">
                {t("worker.loadingEditor")}
              </span>
            }
          >
            <WorkerMonacoEditor
              disabled={disabled}
              path={`worker/${editorId}/${language}`}
              value={value}
              language={language}
              label={label}
              onChange={onChange}
              onModel={(model) => {
                modelRef.current = model
              }}
            />
          </Suspense>
        )}
      </div>
    </div>
  )

  return (
    <Dialog open={fullscreen} onOpenChange={setFullscreen}>
      <div
        ref={frameRef}
        data-language={language}
        className="worker-editor min-w-0 border focus-within:border-ring focus-within:ring-1 focus-within:ring-ring/50"
      >
        {!fullscreen && surface}
      </div>
      <DialogContent
        ref={fullscreenRef}
        showCloseButton={false}
        finalFocus={fullscreenButtonRef}
        onKeyDownCapture={(event) => {
          if (event.key === "Escape" && !event.nativeEvent.isComposing) {
            event.stopPropagation()
            setFullscreen(false)
          }
        }}
        className="worker-editor-fullscreen text-body"
      >
        <DialogTitle className="sr-only text-section">{label}</DialogTitle>
        {fullscreen && surface}
      </DialogContent>
    </Dialog>
  )
}
