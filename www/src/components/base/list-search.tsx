import { useState } from "react"
import type { ComponentProps } from "react"
import { useTranslation } from "react-i18next"
import { SearchIcon, XIcon } from "lucide-react"
import {
  InputGroup,
  InputGroupAddon,
  InputGroupButton,
  InputGroupInput,
} from "@/components/ui/input-group"

export function ListSearch({
  keyword,
  searchDisabled,
  onClear,
  ...props
}: Omit<
  ComponentProps<typeof InputGroupInput>,
  "value" | "defaultValue" | "onChange"
> & {
  keyword: string
  searchDisabled?: boolean
  onClear?: () => void
}) {
  const { t } = useTranslation()
  const [draft, setDraft] = useState({ keyword, value: keyword })
  if (draft.keyword !== keyword) setDraft({ keyword, value: keyword })
  return (
    <InputGroup>
      <InputGroupInput
        name="keyword"
        {...props}
        value={draft.value}
        onChange={(event) => setDraft({ keyword, value: event.target.value })}
      />
      <InputGroupAddon align="inline-end">
        {keyword && onClear && (
          <InputGroupButton
            type="button"
            size="icon-sm"
            aria-label={t("common.actions.clearSearch")}
            title={t("common.actions.clearSearch")}
            onClick={onClear}
          >
            <XIcon />
          </InputGroupButton>
        )}
        <InputGroupButton
          type="submit"
          size="icon-sm"
          disabled={searchDisabled}
          focusableWhenDisabled
          aria-label={t("common.actions.search")}
          title={t("common.actions.search")}
        >
          <SearchIcon />
        </InputGroupButton>
      </InputGroupAddon>
    </InputGroup>
  )
}
