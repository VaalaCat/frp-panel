import { useTranslation } from "react-i18next"
import { Link, useLocation } from "react-router"
import { useId, useState } from "react"
import type { ReactNode } from "react"
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import {
  Field,
  FieldLabel,
  FieldDescription,
  FieldError,
} from "@/components/ui/field"
import { EntityCombobox } from "@/components/base/entity-combobox"
import { memberName, memberURL } from "@/lib/wireguard-connections"
import type { WireGuardConfig } from "@/lib/pb/types_wg"
import { updateOverflowTitle } from "@/lib/utils"

export function WGSelect<T extends string | number>({
  label,
  value,
  items,
  description,
  error,
  disabled,
  onChange,
}: {
  label: string
  value: T
  items: { value: T; label: string }[]
  description?: ReactNode
  error?: string
  disabled?: boolean
  onChange(value: T): void
}) {
  const descriptionId = useId()
  return (
    <Field data-invalid={!!error}>
      <FieldLabel className="text-ui">{label}</FieldLabel>
      <Select
        items={items}
        value={value}
        disabled={disabled}
        onValueChange={(value) => {
          if (value !== null) onChange(value)
        }}
      >
        <SelectTrigger
          aria-label={label}
          aria-invalid={!!error}
          aria-describedby={description ? descriptionId : undefined}
          className="w-full"
        >
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          <SelectGroup>
            {items.map((item) => (
              <SelectItem key={item.value} value={item.value}>
                {item.label}
              </SelectItem>
            ))}
          </SelectGroup>
        </SelectContent>
      </Select>
      {description && (
        <FieldDescription id={descriptionId} className="text-ui">
          {description}
        </FieldDescription>
      )}
      {error && <FieldError className="text-ui">{error}</FieldError>}
    </Field>
  )
}
export function InterfacePicker({
  label,
  value,
  members,
  error,
  disabled,
  onChange,
}: {
  label: string
  value: number
  members: readonly WireGuardConfig[]
  error?: string
  disabled?: boolean
  onChange(id: number): void
}) {
  const { t } = useTranslation()
  const [keyword, setKeyword] = useState("")
  const options = members.map((member) => ({
    id: String(member.id),
    label: memberName(member),
    description: member.localAddress,
    disabled: false,
  }))
  return (
    <EntityCombobox
      label={label}
      placeholder={t("wg.interfaces")}
      value={value ? String(value) : ""}
      fieldError={error}
      disabled={disabled}
      onChange={(id) => onChange(Number(id))}
      options={options.filter((option) =>
        (option.label + " " + option.description)
          .toLowerCase()
          .includes(keyword.toLowerCase())
      )}
      selectedOptions={options.filter((option) => Number(option.id) === value)}
      loading={false}
      error={null}
      hasMore={false}
      onMore={() => {}}
      onRetry={() => {}}
      onSearch={setKeyword}
      onOpenChange={() => {}}
    />
  )
}
export function InterfaceName({
  config,
  address = true,
}: {
  config?: WireGuardConfig
  id?: number
  address?: boolean
}) {
  const location = useLocation()
  const returnTo = encodeURIComponent(location.pathname + location.search)
  return (
    <div className="flex min-w-0 flex-col text-table">
      {config?.uuid ? (
        <Link
          className="w-fit max-w-48 truncate text-link"
          to={memberURL(config.uuid) + `&returnTo=${returnTo}`}
          onMouseEnter={updateOverflowTitle}
          onFocus={updateOverflowTitle}
        >
          {memberName(config)}
        </Link>
      ) : (
        <span>{memberName(config)}</span>
      )}
      {address && (
        <span className="text-ui color-muted">
          {config?.localAddress || "—"}
        </span>
      )}
    </div>
  )
}
