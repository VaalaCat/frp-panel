import { useId, useState, type ReactNode } from "react"
import { useTranslation } from "react-i18next"
import { EyeIcon, EyeOffIcon } from "lucide-react"
import { Field, FieldLabel, FieldDescription } from "@/components/ui/field"
import {
  InputGroup,
  InputGroupInput,
  InputGroupAddon,
  InputGroupButton,
} from "@/components/ui/input-group"

export function SecretInput({
  id,
  label,
  value,
  disabled,
  description,
  onChange,
}: {
  id: string
  label: string
  value: string
  disabled?: boolean
  description?: ReactNode
  onChange: (value: string) => void
}) {
  const { t } = useTranslation()
  const descriptionId = useId()
  const [revealed, setRevealed] = useState(false)
  return (
    <Field data-disabled={disabled}>
      <FieldLabel className="text-ui" htmlFor={id}>
        {label}
      </FieldLabel>
      <InputGroup>
        <InputGroupInput
          id={id}
          type={revealed ? "text" : "password"}
          autoComplete="new-password"
          aria-describedby={description ? descriptionId : undefined}
          value={value}
          disabled={disabled}
          onChange={(event) => onChange(event.target.value)}
        />
        <InputGroupAddon align="inline-end">
          <InputGroupButton
            size="icon-xs"
            disabled={disabled}
            aria-label={t(
              revealed ? "common.actions.hide" : "common.actions.reveal"
            )}
            aria-pressed={revealed}
            onClick={() => setRevealed(!revealed)}
          >
            {revealed ? <EyeOffIcon /> : <EyeIcon />}
          </InputGroupButton>
        </InputGroupAddon>
      </InputGroup>
      {description && (
        <FieldDescription className="text-ui" id={descriptionId}>
          {description}
        </FieldDescription>
      )}
    </Field>
  )
}
