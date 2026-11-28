import { useId, useState } from "react"
import { useTranslation } from "react-i18next"
import { Button } from "@/components/ui/button"
import { XIcon } from "lucide-react"
import { Field, FieldLabel } from "@/components/ui/field"
import {
  Combobox,
  ComboboxChips,
  ComboboxChip,
  ComboboxChipsInput,
  ComboboxValue,
} from "@/components/ui/combobox"

export function TagPicker({
  label,
  value,
  disabled,
  onChange,
}: {
  label: string
  value: string[]
  disabled?: boolean
  onChange(value: string[]): void
}) {
  const { t } = useTranslation()
  const id = useId()
  const [input, setInput] = useState("")
  return (
    <Field data-disabled={disabled}>
      <FieldLabel className="text-ui" htmlFor={id}>
        {label}
      </FieldLabel>
      <Combobox
        multiple
        items={value}
        open={false}
        value={value}
        disabled={disabled}
        inputValue={input}
        onInputValueChange={setInput}
        onValueChange={(next) => {
          onChange(next)
          setInput("")
        }}
      >
        <ComboboxChips className="text-ui">
          <ComboboxValue>
            {(selected: string[]) =>
              selected.map((tag) => (
                <ComboboxChip
                  key={tag}
                  className="pr-0 text-ui"
                  showRemove={false}
                >
                  <span className="max-w-48 truncate">{tag}</span>
                  <Button
                    type="button"
                    variant="ghost"
                    size="icon-xs"
                    aria-label={t("common.removeTag", { tag })}
                    title={t("common.removeTag", { tag })}
                    disabled={disabled}
                    onClick={() =>
                      onChange(value.filter((selected) => selected !== tag))
                    }
                  >
                    <XIcon />
                  </Button>
                </ComboboxChip>
              ))
            }
          </ComboboxValue>
          <ComboboxChipsInput
            id={id}
            placeholder={t("common.addTag")}
            className="text-ui"
            onKeyDown={(event) => {
              if (event.key === "Enter" && !event.nativeEvent.isComposing) {
                event.preventDefault()
                const tag = input.trim()
                if (tag) {
                  onChange([...new Set([...value, tag])])
                  setInput("")
                }
              }
            }}
          />
        </ComboboxChips>
      </Combobox>
    </Field>
  )
}
