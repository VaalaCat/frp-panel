import { useId } from "react"
import { useTranslation } from "react-i18next"
import type { AddressValue, AddressSuggestion } from "@/lib/address"
import { parseAddress, formatAddress } from "@/lib/address"
import { AddressInput } from "@/components/base/address-input"
import { ConfigurationLayout } from "@/components/base/configuration-layout"
import { FieldLabel, FieldDescription } from "@/components/ui/field"
import { Switch } from "@/components/ui/switch"

export function ServiceAccess({
  value,
  generated,
  override,
  onOverrideChange,
  onChange,
  error,
  suggestions,
  schemes,
  disabled,
}: {
  value: string
  generated?: AddressValue
  override: boolean
  onOverrideChange: (enabled: boolean, url: string) => void
  onChange: (url: string) => void
  error?: string
  suggestions?: AddressSuggestion[]
  schemes: readonly string[]
  disabled: boolean
}) {
  const { t } = useTranslation()
  const id = useId()
  const address = override
    ? parseAddress(value)
    : (generated ?? parseAddress(""))
  return (
    <ConfigurationLayout
      title={t("service.publicAccess")}
      configured={!!address.host}
      actions={
        <>
          <FieldLabel className="text-ui" htmlFor={id}>
            {t("service.accessOverride")}
          </FieldLabel>
          <Switch
            id={id}
            checked={override}
            disabled={disabled}
            onCheckedChange={(enabled) =>
              onOverrideChange(
                enabled,
                enabled
                  ? value || (generated ? formatAddress(generated) : "")
                  : ""
              )
            }
          />
        </>
      }
    >
      <FieldDescription className="text-ui">
        {t(
          override
            ? "service.accessOverrideHint"
            : "service.accessGeneratedHint"
        )}
      </FieldDescription>
      <AddressInput
        id="service-access"
        label={t("service.publicURL")}
        hideLabel
        value={override ? value : generated ? formatAddress(generated) : ""}
        error={error}
        readOnly={!override}
        onChange={onChange}
        schemes={schemes}
        hostSuggestions={suggestions}
        portSuggestions={[{ value: "80" }, { value: "443" }]}
        pathSuggestions={[{ value: "/" }]}
        showPath={["http", "https"].includes(address.scheme)}
        disabled={disabled}
      />
    </ConfigurationLayout>
  )
}
