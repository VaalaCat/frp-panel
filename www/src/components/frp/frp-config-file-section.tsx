import { useEffect, useId, useRef, useState, type ReactNode } from "react"
import { useTranslation } from "react-i18next"
import { FRPConfigFormat } from "@/lib/pb/types_frp"
import { decodeConfigText, frpConfigTextFormat } from "@/lib/api/frp/config"
import { ConfigurationLayout } from "@/components/base/configuration-layout"
import { ConfigurationFormatButton } from "@/components/base/configuration-format-button"
import { FieldTooltip } from "@/components/base/field-tooltip"
import { CopyButton } from "@/components/base/copy-button"
import { Button } from "@/components/ui/button"
import { Textarea } from "@/components/ui/textarea"
import { Switch } from "@/components/ui/switch"
import { Field, FieldLabel } from "@/components/ui/field"
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group"

export type FRPConfigFileSectionProps = {
  text: string
  format: FRPConfigFormat
  manual: boolean
  pending: boolean
  error?: string
  notice?: ReactNode
  onTextChange(text: string): void
  onFormatChange(format: FRPConfigFormat): void
  onManualChange(manual: boolean): void
  allowModeChange?: boolean
}
export function FRPConfigFileSection({
  text,
  format,
  manual,
  pending,
  error,
  notice,
  onTextChange,
  onFormatChange,
  onManualChange,
  allowModeChange = true,
}: FRPConfigFileSectionProps) {
  const { t } = useTranslation()
  const id = useId()
  const file = useRef<HTMLInputElement>(null)
  const revision = useRef(0)
  // 页面离开、模式切换或草稿变化后，旧文件读取不再覆盖当前编辑。
  useEffect(
    () => () => {
      revision.current++
    },
    [text, manual, format]
  )
  const [expanded, setExpanded] = useState(manual)
  const [previousManual, setPreviousManual] = useState(manual)
  const [importError, setImportError] = useState<string>()
  if (previousManual !== manual) {
    setPreviousManual(manual)
    setExpanded(manual)
  }
  return (
    <ConfigurationLayout
      title={t("configuration.file")}
      open={expanded || !!error}
      onOpenChange={setExpanded}
      configured={!!text.trim()}
      summary={
        manual
          ? FRPConfigFormat[format].replace("FRP_CONFIG_FORMAT_", "")
          : t("configuration.generated")
      }
      actions={
        allowModeChange ? (
          <Field orientation="horizontal" className="w-auto">
            <FieldLabel className="text-ui" htmlFor={id}>
              {t("configuration.manual")}
            </FieldLabel>
            <FieldTooltip message={error}>
              <span className="inline-flex">
                <Switch
                  id={id}
                  checked={manual}
                  disabled={pending}
                  aria-invalid={!!error || undefined}
                  aria-describedby={error ? `${id}-manual-error` : undefined}
                  onCheckedChange={onManualChange}
                />
              </span>
            </FieldTooltip>
            <span id={`${id}-manual-error`} className="sr-only">
              {error}
            </span>
          </Field>
        ) : undefined
      }
      footer={
        manual && (
          <ConfigurationFormatButton
            text={text}
            format={frpConfigTextFormat(format)}
            disabled={pending}
            onTextChange={onTextChange}
          />
        )
      }
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <ToggleGroup
          value={[String(format)]}
          disabled={!manual || pending}
          onValueChange={(values) => {
            if (values[0]) onFormatChange(Number(values[0]))
          }}
        >
          {[
            FRPConfigFormat.FRP_CONFIG_FORMAT_TOML,
            FRPConfigFormat.FRP_CONFIG_FORMAT_YAML,
            FRPConfigFormat.FRP_CONFIG_FORMAT_JSON,
          ].map((value) => (
            <ToggleGroupItem key={value} value={String(value)}>
              {FRPConfigFormat[value].replace("FRP_CONFIG_FORMAT_", "")}
            </ToggleGroupItem>
          ))}
        </ToggleGroup>
        <div className="flex items-center gap-2">
          {manual && (
            <Button
              type="button"
              variant="outline"
              size="sm"
              disabled={pending}
              onClick={() => file.current?.click()}
            >
              {t("ingress.importFile")}
            </Button>
          )}
          <CopyButton value={text} />
        </div>
      </div>
      <input
        ref={file}
        type="file"
        hidden
        accept=".toml,.yaml,.yml,.json,text/*"
        onChange={async (event) => {
          const selected = event.target.files?.[0]
          event.target.value = ""
          if (!selected) return
          const reading = ++revision.current
          try {
            const imported = decodeConfigText(
              new Uint8Array(await selected.arrayBuffer())
            )
            if (reading !== revision.current) return
            onTextChange(imported)
            setImportError(undefined)
          } catch (failure) {
            if (reading !== revision.current) return
            setImportError(
              failure instanceof Error ? failure.message : String(failure)
            )
          }
        }}
      />
      <FieldTooltip message={error ?? importError}>
        <Textarea
          aria-label={t("configuration.file")}
          value={text}
          readOnly={!manual}
          disabled={pending}
          spellCheck={false}
          className="min-h-64 font-mono whitespace-pre"
          onChange={(event) => onTextChange(event.target.value)}
        />
      </FieldTooltip>
      {manual && (
        <p className="text-ui color-muted">{t("configuration.manualHint")}</p>
      )}
      {notice}
    </ConfigurationLayout>
  )
}
