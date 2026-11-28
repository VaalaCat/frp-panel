import { useId } from "react"
import { useTranslation } from "react-i18next"
import {
  changeServicePluginField,
  readServicePlugin,
  servicePluginFields,
  servicePluginTypes,
  type servicePluginErrors,
} from "@/lib/service-plugin"
import { FormInput } from "@/components/base/form-input"
import { FieldTooltip } from "@/components/base/field-tooltip"
import {
  Field,
  FieldDescription,
  FieldGroup,
  FieldLabel,
} from "@/components/ui/field"
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"

export function ServicePluginFields({
  value,
  protocol,
  errors,
  disabled,
  onTypeChange,
  onChange,
}: {
  value: unknown
  protocol: string
  errors: ReturnType<typeof servicePluginErrors>
  disabled: boolean
  onTypeChange(type: string): void
  onChange(plugin: Record<string, unknown>): void
}) {
  const { t } = useTranslation()
  const id = useId()
  const plugin = readServicePlugin(value)
  if (!plugin) return null
  const type = String(plugin.type ?? "")
  const supported = (servicePluginTypes as readonly string[]).includes(type)
  const options = [
    ...servicePluginTypes.map((value) => ({
      value,
      label: t(`servicePlugin.types.${value}`),
    })),
    ...(!supported
      ? [{ value: type, label: t("servicePlugin.other", { type }) }]
      : []),
  ]
  return (
    <FieldGroup>
      {protocol === "udp" && (
        <FieldDescription className="text-ui">
          {t("servicePlugin.errors.udp")}
        </FieldDescription>
      )}
      <Field data-invalid={!!errors.type} data-disabled={disabled}>
        <FieldLabel className="text-ui" htmlFor={`${id}-type`}>
          {t("servicePlugin.type")}
        </FieldLabel>
        <Select
          value={type}
          items={options}
          disabled={disabled}
          onValueChange={(kind) => {
            if (kind) onTypeChange(kind)
          }}
        >
          <FieldTooltip message={errors.type ? t(errors.type) : undefined}>
            <SelectTrigger id={`${id}-type`} aria-invalid={!!errors.type}>
              <SelectValue />
            </SelectTrigger>
          </FieldTooltip>
          <SelectContent>
            <SelectGroup>
              {options.map((option) => (
                <SelectItem
                  key={option.value}
                  value={option.value}
                  disabled={protocol === "udp"}
                >
                  {option.label}
                </SelectItem>
              ))}
            </SelectGroup>
          </SelectContent>
        </Select>
      </Field>
      {supported && (
        <>
          <FieldDescription className="text-ui">
            {t("servicePlugin.nodePathsHint")}
          </FieldDescription>
          {servicePluginFields(type).map((field) => (
            <FormInput
              key={field}
              id={`${id}-${field}`}
              label={t(`servicePlugin.fields.${field}`)}
              value={String(plugin[field] ?? "")}
              type={/password/i.test(field) ? "password" : "text"}
              required={["localAddr", "localPath", "unixPath"].includes(field)}
              placeholder={field === "localAddr" ? "127.0.0.1:8080" : undefined}
              description={
                field === "localAddr"
                  ? t("servicePlugin.localAddrHint")
                  : field === "crtPath"
                    ? t("servicePlugin.certificateHint")
                    : undefined
              }
              error={errors[field] ? t(errors[field]) : undefined}
              aria-invalid={!!errors[field]}
              disabled={disabled}
              onChange={(event) =>
                onChange(
                  changeServicePluginField(plugin, field, event.target.value)
                )
              }
            />
          ))}
        </>
      )}
      {!supported && (
        <FieldDescription className="text-ui">
          {t("servicePlugin.rawHint")}
        </FieldDescription>
      )}
    </FieldGroup>
  )
}
