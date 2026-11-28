import { useLayoutEffect, useRef, useState } from "react"
import { useTranslation } from "react-i18next"
import { BracesIcon } from "lucide-react"
import {
  formatConfigurationText,
  type ConfigTextFormat,
} from "@/lib/configuration-format"
import { Button } from "@/components/ui/button"
import { Spinner } from "@/components/ui/spinner"

export function ConfigurationFormatButton({
  text,
  format,
  disabled,
  onTextChange,
}: {
  text: string
  format: ConfigTextFormat
  disabled: boolean
  onTextChange(text: string): void
}) {
  const { t } = useTranslation()
  const revision = useRef(0)
  const busy = useRef(false)
  const changeText = useRef(onTextChange)
  const [formatting, setFormatting] = useState(false)
  const [failure, setFailure] = useState<{
    text: string
    format: ConfigTextFormat
    message: string
  }>()
  useLayoutEffect(() => {
    changeText.current = onTextChange
  }, [onTextChange])
  // 按需加载期间发生编辑、切换或离开时，旧结果不能覆盖当前草稿。
  useLayoutEffect(
    () => () => {
      revision.current++
    },
    [text, format, disabled]
  )
  async function formatText() {
    if (disabled || busy.current) return
    const generation = revision.current
    busy.current = true
    setFormatting(true)
    setFailure(undefined)
    try {
      const formatted = await formatConfigurationText(text, format)
      if (generation === revision.current && formatted !== text)
        changeText.current(formatted)
    } catch (error) {
      if (generation === revision.current)
        setFailure({
          text,
          format,
          message: error instanceof Error ? error.message : String(error),
        })
    } finally {
      busy.current = false
      setFormatting(false)
    }
  }
  return (
    <div className="flex min-w-0 flex-col items-end gap-2">
      <Button
        type="button"
        variant="outline"
        disabled={disabled || formatting || !text.trim()}
        onClick={() => void formatText()}
      >
        {formatting ? (
          <Spinner data-icon="inline-start" />
        ) : (
          <BracesIcon data-icon="inline-start" />
        )}
        {t("configuration.format", { format: format.toUpperCase() })}
      </Button>
      {failure?.text === text && failure.format === format && (
        <p
          role="alert"
          className="max-w-full text-ui wrap-anywhere text-destructive"
        >
          {t("configuration.formatError", { message: failure.message })}
        </p>
      )}
    </div>
  )
}
