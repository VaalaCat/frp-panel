import { useId } from "react"
import { useTranslation } from "react-i18next"
import {
  readFRPClientCommon,
  patchFRPClientCommon,
} from "@/lib/frp-client-config"
import { FormInput } from "@/components/base/form-input"
import { ConfigurationLayout } from "@/components/base/configuration-layout"
import { ConfigurationFormatButton } from "@/components/base/configuration-format-button"
import { Textarea } from "@/components/ui/textarea"
import {
  Field,
  FieldLabel,
  FieldDescription,
  FieldGroup,
} from "@/components/ui/field"
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group"

export function FRPClientCommonForm({
  text,
  onChange,
  disabled,
  bound,
}: {
  text: string
  onChange(text: string): void
  disabled: boolean
  bound: boolean
}) {
  const { t } = useTranslation()
  const id = useId()
  let config: Record<string, unknown> | undefined
  try {
    config = readFRPClientCommon(text)
  } catch {
    /* JSON 草稿保留在编辑器中，修正后恢复表单。 */
  }
  const auth = config?.auth as { token?: string } | undefined
  const transport = config?.transport as { protocol?: string } | undefined
  function patch(fields: Record<string, unknown>) {
    onChange(patchFRPClientCommon(text, fields))
  }
  return (
    <FieldGroup>
      {config && !bound && (
        <>
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <FormInput
              id={`${id}-address`}
              label="serverAddr"
              value={String(config.serverAddr ?? "")}
              disabled={disabled}
              onChange={(event) => patch({ serverAddr: event.target.value })}
            />
            <FormInput
              id={`${id}-port`}
              label="serverPort"
              type="number"
              min={1}
              max={65535}
              value={Number(config.serverPort ?? 7000)}
              disabled={disabled}
              onChange={(event) =>
                patch({ serverPort: Number(event.target.value) })
              }
            />
          </div>
          <Field>
            <FieldLabel className="text-ui">
              {t("address.tunnelProtocol")}
            </FieldLabel>
            <ToggleGroup
              aria-label={t("address.tunnelProtocol")}
              className="flex-wrap"
              value={[transport?.protocol || "tcp"]}
              disabled={disabled}
              onValueChange={(protocols) => {
                if (protocols[0])
                  patch({ transport: { protocol: protocols[0] } })
              }}
            >
              {["tcp", "websocket", "wss", "kcp", "quic"].map((protocol) => (
                <ToggleGroupItem key={protocol} value={protocol}>
                  {protocol.toUpperCase()}
                </ToggleGroupItem>
              ))}
            </ToggleGroup>
          </Field>
          <FormInput
            id={`${id}-token`}
            label="Token"
            type="password"
            autoComplete="new-password"
            value={auth?.token ?? ""}
            disabled={disabled}
            onChange={(event) =>
              patch({
                auth: { method: "token", token: event.target.value },
              })
            }
          />
        </>
      )}
      <ConfigurationLayout
        title={t("connector.commonJSON")}
        defaultOpen={false}
        open={!config ? true : undefined}
        configured={!!config}
        summary="JSON"
        footer={
          <ConfigurationFormatButton
            text={text}
            format="json"
            disabled={disabled || !config}
            onTextChange={onChange}
          />
        }
      >
        <FieldDescription className="text-ui">
          {t("connector.commonHint")}
        </FieldDescription>
        <Textarea
          aria-label={t("connector.commonJSON")}
          value={text}
          disabled={disabled}
          spellCheck={false}
          className="min-h-56 font-mono"
          aria-invalid={!config || undefined}
          onChange={(event) => onChange(event.target.value)}
        />
        {!config && (
          <p role="alert" className="text-ui text-destructive">
            {t("connector.invalidCommon")}
          </p>
        )}
      </ConfigurationLayout>
    </FieldGroup>
  )
}
