import { useId, useRef, useState, type ReactNode } from "react"
import { useTranslation } from "react-i18next"
import { ArrowUpIcon, CheckIcon, PlusIcon, XIcon } from "lucide-react"
import { Button } from "@/components/ui/button"
import { FieldDescription } from "@/components/ui/field"
import { AddressInput, AddressHostInput } from "./address-input"
import { FieldTooltip } from "./field-tooltip"
import { ConfigurationLayout } from "./configuration-layout"
import { isEmptyAddress, parseAddress, validateAddress } from "@/lib/address"

export function AddressList({
  id,
  label,
  value,
  onChange,
  schemes,
  disabled,
  errors,
  error,
  hostSuggestions,
  defaultOpen,
  children,
  required = false,
  description,
}: {
  id: string
  label: string
  value: string[]
  onChange: (value: string[]) => void
  schemes?: readonly string[]
  disabled?: boolean
  children?: ReactNode
  defaultOpen?: boolean
  error?: string
  errors?: (string | undefined)[]
  hostSuggestions?: import("@/lib/address").AddressSuggestion[]
  required?: boolean
  description?: ReactNode
}) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(defaultOpen ?? true)
  // 校验失败的列表必须展开，否则提交被拦住却看不到原因；错误清除后保持展开，避免用户改字段时列表在手下收起。
  if ((error || errors?.some(Boolean)) && !open) setOpen(true)
  const prefix = useId()
  const serial = useRef(0)
  // 必填空行只参与展示；用户输入后再更新草稿，打开页面不会产生未提交状态。
  const rows = required && !value.length ? [""] : value
  const filled = value.filter((text) => !isEmptyAddress(text)).length
  const descriptionId = `${prefix}-description`
  const [keys, setKeys] = useState(() => rows.map((_, i) => `${prefix}-${i}`))
  const rowKeys = rows.map(
    (_, index) => keys[index] ?? `${prefix}-loaded-${index}`
  )
  // 输入过的地址格式不对时，行上直接给出原因；没动过的新行不提示。
  function addressIssue(address: string, schemes: readonly string[]) {
    const issue = isEmptyAddress(address)
      ? undefined
      : validateAddress(parseAddress(address), schemes, false)
    return issue && t(issue)
  }
  function remove(index: number) {
    setKeys(rowKeys.filter((_, i) => i !== index))
    onChange(rows.filter((_, i) => i !== index))
  }
  return (
    <ConfigurationLayout
      title={label}
      open={open}
      onOpenChange={setOpen}
      summary={t("configuration.addressCount", { count: filled })}
      configured={filled > 0}
      actions={
        <FieldTooltip message={error && !rows.length ? error : undefined}>
          <Button
            type="button"
            variant="outline"
            size="sm"
            disabled={disabled}
            onClick={() => {
              setOpen(true)
              setKeys([...rowKeys, `${prefix}-new-${serial.current++}`])
              onChange([...rows, schemes ? `${schemes[0]}://` : ""])
            }}
          >
            <PlusIcon data-icon="inline-start" />
            {t("address.add")}
          </Button>
        </FieldTooltip>
      }
    >
      {description && (
        <FieldDescription className="text-ui" id={descriptionId}>
          {description}
        </FieldDescription>
      )}
      {rows.map((address, index) => (
        <div
          key={keys[index] ?? `${prefix}-loaded-${index}`}
          className="flex min-w-0 items-end gap-2"
        >
          <div className="min-w-0 flex-1">
            {schemes ? (
              <AddressInput
                id={`${id}-${keys[index] ?? index}`}
                label={
                  index === 0 ? t("address.default") : `${label} ${index + 1}`
                }
                value={address}
                aria-required={required && index === 0 ? true : undefined}
                aria-describedby={description ? descriptionId : undefined}
                onChange={(next) =>
                  onChange(
                    rows.map((current, i) => (i === index ? next : current))
                  )
                }
                schemes={schemes}
                error={
                  errors?.[index] ||
                  (required && index === 0 ? error : undefined) ||
                  addressIssue(address, schemes)
                }
                disabled={disabled}
              />
            ) : (
              <AddressHostInput
                id={`${id}-${keys[index] ?? index}`}
                label={rows.length === 1 ? label : `${label} ${index + 1}`}
                hideLabel={rows.length === 1}
                suggestions={hostSuggestions}
                error={errors?.[index]}
                value={address}
                onChange={(host) =>
                  onChange(
                    rows.map((current, i) => (i === index ? host : current))
                  )
                }
                disabled={disabled}
              />
            )}
          </div>
          {rows.length > 1 && (
            <Button
              type="button"
              variant="ghost"
              size="icon"
              aria-label={t(
                index === 0 ? "address.default" : "address.setDefault"
              )}
              disabled={disabled || index === 0}
              onClick={() => {
                setKeys([
                  rowKeys[index],
                  ...rowKeys.filter((_, i) => i !== index),
                ])
                onChange([address, ...rows.filter((_, i) => i !== index)])
              }}
            >
              {index === 0 ? <CheckIcon /> : <ArrowUpIcon />}
            </Button>
          )}
          <Button
            type="button"
            variant="ghost"
            size="icon"
            aria-label={t("address.remove")}
            disabled={disabled || (required && rows.length === 1)}
            onClick={() => remove(index)}
          >
            <XIcon />
          </Button>
        </div>
      ))}
      {children}
    </ConfigurationLayout>
  )
}
