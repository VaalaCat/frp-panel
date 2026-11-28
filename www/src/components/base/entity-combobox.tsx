import { useEffect, useId, useRef, useState } from "react"
import type { ReactNode } from "react"
import { useTranslation } from "react-i18next"
import { ChevronDownIcon, Loader2Icon, XIcon } from "lucide-react"
import {
  Combobox,
  ComboboxContent,
  ComboboxEmpty,
  ComboboxInput,
  ComboboxItem,
  ComboboxList,
  ComboboxTrigger,
  ComboboxValue,
  useComboboxAnchor,
} from "@/components/ui/combobox"
import { Button } from "@/components/ui/button"
import {
  InputGroup,
  InputGroupAddon,
  InputGroupButton,
} from "@/components/ui/input-group"
import { Field, FieldLabel } from "@/components/ui/field"
import { FieldTooltip } from "./field-tooltip"
import { RequestError } from "./request-error"
import { updateOverflowTitle } from "@/lib/utils"

export type EntityOption = {
  id: string
  label: string
  description?: string
  disabled?: boolean
}
export type EntitySelection =
  | { multiple?: false; value: string; onChange: (value: string) => void }
  | { multiple: true; value: string[]; onChange: (value: string[]) => void }

export function EntityCombobox(
  props: EntitySelection & {
    label: string
    placeholder: string
    options: EntityOption[]
    selectedOptions: EntityOption[]
    selectedDescription?: string
    emptyText?: string // 没有搜索词且结果为空时显示，没传时显示「无匹配结果」
    emptyAction?: ReactNode // 跟在 emptyText 下面，通常是前置资源的链接
    fieldError?: string
    disabled?: boolean
    loading: boolean
    error: unknown
    hasMore: boolean
    onMore: () => void
    onRetry: () => void
    onSearch: (keyword: string) => void
    onOpenChange: (open: boolean) => void
  }
) {
  const { t } = useTranslation()
  const id = useId()
  const anchor = useComboboxAnchor()
  const [menuElement, setMenuElement] = useState<HTMLDivElement | null>(null)
  const trigger = useRef<HTMLButtonElement>(null)
  const input = useRef<HTMLInputElement>(null)
  const [keyword, setKeyword] = useState("")
  const [open, setOpen] = useState(false)
  const { onSearch } = props
  useEffect(() => {
    const timer = setTimeout(() => onSearch(keyword.trim()), 250)
    return () => clearTimeout(timer)
  }, [keyword, onSearch])
  const selected = props.multiple
    ? props.value
    : props.value
      ? [props.value]
      : []
  const known = new Map(
    [...props.selectedOptions, ...props.options].map((option) => [
      option.id,
      option,
    ])
  )
  const labels = selected.map((value) => known.get(value)?.label ?? value)
  function change(value: string | string[] | null) {
    if (props.multiple) props.onChange(Array.isArray(value) ? value : [])
    else props.onChange(typeof value === "string" ? value : "")
  }
  return (
    <Field data-disabled={props.disabled} data-invalid={!!props.fieldError}>
      <FieldLabel className="text-ui" htmlFor={id}>
        {props.label}
      </FieldLabel>
      <Combobox<string, boolean>
        multiple={!!props.multiple}
        value={props.multiple ? props.value : props.value || null}
        onValueChange={change}
        items={[...known.keys()]}
        filteredItems={props.options.map((option) => option.id)}
        filter={null}
        itemToStringLabel={(value) => known.get(value)?.label ?? value}
        disabled={props.disabled}
        inputValue={keyword}
        onInputValueChange={(value, details) => {
          if (
            details.reason === "input-change" ||
            details.reason === "input-clear"
          )
            setKeyword(value)
          else if (props.multiple && details.isItemPress) details.cancel()
        }}
        open={open}
        onOpenChange={(next, details) => {
          if (!next && props.multiple && details.reason === "item-press") {
            details.cancel()
            return
          }
          setOpen(next)
          props.onOpenChange(next)
          if (!next) setKeyword("")
        }}
      >
        <InputGroup ref={anchor}>
          <FieldTooltip
            message={props.fieldError}
            menuOpen={open}
            menuElement={menuElement}
          >
            <ComboboxTrigger
              id={id}
              ref={trigger}
              className="[&>svg]:hidden"
              render={
                <Button
                  variant="ghost"
                  className="h-full min-w-0 flex-1 justify-between border-0"
                />
              }
            >
              <ComboboxValue>
                <span
                  className="min-w-0 flex-1 truncate text-left"
                  onMouseEnter={updateOverflowTitle}
                  onFocus={updateOverflowTitle}
                >
                  {labels[0] ?? props.placeholder}
                  {!props.multiple && props.selectedDescription && (
                    <span className="text-muted-foreground">
                      {" "}
                      · {props.selectedDescription}
                    </span>
                  )}
                </span>
                {labels.length > 1 && (
                  <span aria-label={labels.slice(1).join(", ")}>
                    … +{labels.length - 1}
                  </span>
                )}
              </ComboboxValue>
            </ComboboxTrigger>
          </FieldTooltip>
          <InputGroupAddon align="inline-end">
            <InputGroupButton
              size="icon-xs"
              disabled={props.disabled}
              tabIndex={selected.length > 0 ? 0 : -1}
              aria-label={
                selected.length > 0 ? t("common.selection.clear") : props.label
              }
              onMouseDown={(event) => event.preventDefault()}
              onClick={() => {
                if (selected.length > 0) {
                  change(null)
                  setKeyword("")
                  setOpen(false)
                  props.onOpenChange(false)
                  trigger.current?.focus()
                } else trigger.current?.click()
              }}
            >
              {selected.length > 0 ? <XIcon /> : <ChevronDownIcon />}
            </InputGroupButton>
          </InputGroupAddon>
        </InputGroup>
        <ComboboxContent
          ref={setMenuElement}
          anchor={anchor}
          sideOffset={4}
          className="flex flex-col *:data-[slot=input-group]:shrink-0"
        >
          <ComboboxInput
            ref={input}
            showTrigger={false}
            aria-label={t("common.actions.search")}
            placeholder={t("common.actions.search")}
            showClear={false}
            className="[&_input]:pr-8"
          >
            {props.loading && (
              <Loader2Icon
                data-slot="spinner"
                role="status"
                className="absolute right-2 size-4 animate-spin"
                aria-label={t("common.loading")}
              />
            )}
          </ComboboxInput>
          {!!props.error && (
            <RequestError error={props.error} onRetry={props.onRetry} />
          )}
          {!props.loading && !props.error && (
            <ComboboxEmpty>
              {keyword.trim() || !props.emptyText ? (
                t("common.selection.empty")
              ) : (
                <div className="flex flex-col items-center gap-1 text-ui">
                  <span>{props.emptyText}</span>
                  {props.emptyAction}
                </div>
              )}
            </ComboboxEmpty>
          )}
          <ComboboxList className="min-h-0 p-1">
            {(value: string) => (
              <ComboboxItem
                key={value}
                value={value}
                disabled={known.get(value)?.disabled}
                className="min-h-8 min-w-0"
              >
                <span className="min-w-0 wrap-anywhere">
                  {known.get(value)?.label ?? value}
                </span>
                {known.get(value)?.description && (
                  <span className="min-w-0 text-ui wrap-anywhere color-muted">
                    {known.get(value)?.description}
                  </span>
                )}
              </ComboboxItem>
            )}
          </ComboboxList>
          {props.hasMore && (
            <div className="flex shrink-0 justify-end border-t p-1">
              <Button
                variant="ghost"
                size="sm"
                disabled={props.loading}
                focusableWhenDisabled
                onClick={props.onMore}
              >
                {t("common.selection.more")}
              </Button>
            </div>
          )}
        </ComboboxContent>
      </Combobox>
    </Field>
  )
}
