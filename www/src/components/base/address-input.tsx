import {
  useEffect,
  useEffectEvent,
  useLayoutEffect,
  useRef,
  useState,
} from "react"
import { useTranslation } from "react-i18next"
import { Combobox as ComboboxPrimitive } from "@base-ui/react/combobox"
import { XIcon } from "lucide-react"
import {
  Combobox,
  ComboboxContent,
  ComboboxList,
  ComboboxItem,
  ComboboxEmpty,
  useComboboxAnchor,
} from "@/components/ui/combobox"
import { Field, FieldLabel } from "@/components/ui/field"
import {
  InputGroup,
  InputGroupInput,
  InputGroupAddon,
  InputGroupButton,
} from "@/components/ui/input-group"
import type { AddressValue, AddressSuggestion } from "@/lib/address"
import {
  parseAddress,
  readAddressSegment,
  replaceAddressSegment,
} from "@/lib/address"
import { FieldTooltip } from "./field-tooltip"
import { cn } from "@/lib/utils"

type AddressInputProps = {
  id: string
  label: string
  hideLabel?: boolean
  value: string
  onChange: (text: string, segment?: keyof AddressValue) => void
  error?: string
  controlledValue?: AddressValue
  schemes: readonly string[]
  hostSuggestions?: AddressSuggestion[]
  portSuggestions?: AddressSuggestion[]
  pathSuggestions?: AddressSuggestion[]
  showPath?: boolean
  readOnlyParts?: (keyof AddressValue)[]
  hostSuffix?: string
  disabled?: boolean
  readOnly?: boolean
  "aria-describedby"?: string
  "aria-required"?: boolean
}

function readAddressCaret(input: HTMLInputElement) {
  return (
    (input.selectionDirection === "backward"
      ? input.selectionStart
      : input.selectionEnd) ?? input.value.length
  )
}

// URL 和主机列表共用原生输入、键盘选项和 Tooltip；候选只替换光标所在片段。
function AddressCombobox({
  id,
  label,
  hideLabel = false,
  text,
  onChange,
  onClear,
  schemes = [],
  suggestions,
  hostOnly = false,
  disabled,
  readOnly = false,
  message,
  "aria-describedby": describedBy,
  "aria-required": required,
}: {
  id: string
  label: string
  hideLabel?: boolean
  text: string
  onChange: (text: string, segment?: keyof AddressValue) => void
  onClear?: () => void
  schemes?: readonly string[]
  suggestions: Partial<Record<keyof AddressValue, AddressSuggestion[]>>
  hostOnly?: boolean
  disabled?: boolean
  readOnly?: boolean
  message?: string
  "aria-describedby"?: string
  "aria-required"?: boolean
}) {
  const { t } = useTranslation()
  const anchor = useComboboxAnchor()
  const input = useRef<HTMLInputElement>(null)
  const restoreCaret = useRef<number | null>(null)
  const selectionRead = useRef({ frame: 0, reopen: false })
  const [composing, setComposing] = useState(false)
  const [selection, setSelection] = useState({
    text,
    caret: text.length,
    filtering: false,
  })
  const [open, setOpen] = useState(false)
  const [menuElement, setMenuElement] = useState<HTMLDivElement | null>(null)
  if (selection.text !== text)
    setSelection({
      text,
      caret: Math.min(selection.caret, text.length),
      filtering: false,
    })
  const segment = hostOnly
    ? { field: "host" as const, start: 0, end: text.length, value: text }
    : readAddressSegment(selection.text, selection.caret, schemes)
  const candidates = suggestions[segment.field] ?? []
  const query = segment.value.toLowerCase().replace(/^\[|\]$/g, "")
  const options = candidates.filter(
    (candidate) =>
      !selection.filtering || candidate.value.toLowerCase().includes(query)
  )
  const menuOpen = open && candidates.length > 0 && !composing && !readOnly
  const synchronizeSelection = useEffectEvent((reopen: boolean) => {
    const element = input.current
    if (
      !element ||
      readOnly ||
      element.ownerDocument.activeElement !== element ||
      composing
    )
      return
    const caret = readAddressCaret(element)
    if (
      selection.text === element.value &&
      selection.caret === caret &&
      !reopen
    )
      return
    setSelection({ text: element.value, caret, filtering: false })
    setOpen(true)
  })
  useEffect(() => {
    const element = input.current
    if (!element) return
    const pending = selectionRead.current
    const schedule = (event: Event) => {
      pending.reopen ||= ["focus", "click", "pointerup"].includes(event.type)
      cancelAnimationFrame(pending.frame)
      // selectionchange、keyup 和 pointerup 合并后，读取浏览器最终的光标位置。
      pending.frame = requestAnimationFrame(() => {
        synchronizeSelection(pending.reopen)
        pending.reopen = false
        pending.frame = 0
      })
    }
    element.ownerDocument.addEventListener("selectionchange", schedule)
    for (const event of ["focus", "click", "pointerup", "keyup"])
      element.addEventListener(event, schedule)
    return () => {
      cancelAnimationFrame(pending.frame)
      element.ownerDocument.removeEventListener("selectionchange", schedule)
      for (const event of ["focus", "click", "pointerup", "keyup"])
        element.removeEventListener(event, schedule)
    }
  }, [])
  useLayoutEffect(() => {
    if (restoreCaret.current === null || !input.current) return
    input.current.focus()
    input.current.setSelectionRange(restoreCaret.current, restoreCaret.current)
    restoreCaret.current = null
  }, [text])
  function cancelSelectionRead() {
    cancelAnimationFrame(selectionRead.current.frame)
    selectionRead.current.reopen = false
  }
  return (
    <Field data-invalid={!!message} data-disabled={disabled}>
      <FieldLabel
        className={cn("text-ui", hideLabel && "sr-only")}
        htmlFor={id}
      >
        {label}
        {required && <span aria-hidden="true">*</span>}
      </FieldLabel>
      <Combobox<string>
        items={options.map((option) => option.value)}
        filter={null}
        value={null}
        inputValue={text}
        open={menuOpen}
        onOpenChange={(next, details) => {
          if (
            ["input-press", "input-change", "input-clear"].includes(
              details.reason
            )
          )
            details.cancel()
          else {
            if (!next) cancelSelectionRead()
            setOpen(next)
          }
        }}
        onInputValueChange={(next, details) => {
          if (details.reason === "input-change") {
            if (readOnly) return
            setSelection({
              text: next,
              caret: input.current
                ? readAddressCaret(input.current)
                : next.length,
              filtering: true,
            })
            setOpen(true)
            onChange(next)
          } else details.cancel()
        }}
        onValueChange={(candidate, details) => {
          if (candidate === null || composing || readOnly) return
          cancelSelectionRead()
          const currentText = input.current?.value ?? text
          const currentCaret = input.current
            ? readAddressCaret(input.current)
            : selection.caret
          const currentSegment = hostOnly
            ? segment
            : readAddressSegment(currentText, currentCaret, schemes)
          if (currentSegment.field !== segment.field) {
            details.cancel()
            setSelection({
              text: currentText,
              caret: currentCaret,
              filtering: false,
            })
            setOpen(true)
            return
          }
          const replacement = hostOnly
            ? { text: candidate, caret: candidate.length }
            : replaceAddressSegment(currentText, currentSegment, candidate)
          restoreCaret.current = replacement.caret
          setSelection({
            text: replacement.text,
            caret: replacement.caret,
            filtering: false,
          })
          setOpen(false)
          onChange(replacement.text, currentSegment.field)
          // 选中同一候选也需要把光标放到该片段末尾。
          if (replacement.text === text && input.current) {
            input.current.focus()
            input.current.setSelectionRange(
              replacement.caret,
              replacement.caret
            )
            restoreCaret.current = null
          }
        }}
        disabled={disabled}
      >
        <InputGroup ref={anchor} className="address-input">
          <FieldTooltip
            message={message}
            menuOpen={menuOpen}
            menuElement={menuElement}
          >
            <ComboboxPrimitive.Input
              ref={input}
              id={id}
              data-slot="input-group-control"
              aria-label={label}
              aria-describedby={describedBy}
              aria-required={required}
              autoComplete="off"
              autoCapitalize="none"
              spellCheck={false}
              readOnly={readOnly}
              render={<InputGroupInput />}
              onPaste={(event) => {
                const pasted = event.clipboardData.getData("text")
                if (hostOnly && pasted.includes("://")) {
                  event.preventDefault()
                  onChange(parseAddress(pasted).host)
                }
              }}
              onCompositionStart={() => {
                cancelSelectionRead()
                setComposing(true)
                setOpen(false)
              }}
              onCompositionEnd={(event) => {
                setComposing(false)
                setSelection({
                  text: event.currentTarget.value,
                  caret: readAddressCaret(event.currentTarget),
                  filtering: true,
                })
                setOpen(true)
              }}
              onKeyDown={(event) => {
                if (composing || event.nativeEvent.isComposing) {
                  event.stopPropagation()
                  if (event.key === "Enter") event.preventDefault()
                }
              }}
            />
          </FieldTooltip>
          {!readOnly && (
            <InputGroupAddon align="inline-end">
              <InputGroupButton
                size="icon-xs"
                aria-label={t("common.selection.clear")}
                disabled={disabled || !text}
                onMouseDown={(event) => event.preventDefault()}
                onClick={() => {
                  cancelSelectionRead()
                  restoreCaret.current = 0
                  setOpen(false)
                  if (onClear) onClear()
                  else onChange("")
                  input.current?.focus()
                }}
              >
                <XIcon />
              </InputGroupButton>
            </InputGroupAddon>
          )}
        </InputGroup>
        <ComboboxContent
          ref={setMenuElement}
          anchor={anchor}
          sideOffset={4}
          className="data-closed:hidden"
        >
          <ComboboxEmpty>{t("common.selection.empty")}</ComboboxEmpty>
          <ComboboxList className="p-1">
            {(option: string) => (
              <ComboboxItem key={option} value={option} className="h-8 min-w-0">
                <span className="min-w-0 truncate">{option}</span>
                {options.find((candidate) => candidate.value === option)
                  ?.description && (
                  <span className="min-w-0 truncate text-muted-foreground">
                    {
                      options.find((candidate) => candidate.value === option)
                        ?.description
                    }
                  </span>
                )}
              </ComboboxItem>
            )}
          </ComboboxList>
        </ComboboxContent>
      </Combobox>
    </Field>
  )
}

// 原文由调用方持有；组件只管理候选、光标和输入法交互。
export function AddressInput({
  value,
  onChange,
  error,
  controlledValue,
  schemes,
  hostSuggestions = [],
  portSuggestions = [],
  pathSuggestions = [],
  showPath = false,
  readOnly = false,
  readOnlyParts = [],
  hostSuffix,
  ...props
}: AddressInputProps) {
  const parsed = parseAddress(value)
  const controlled = controlledValue ?? parsed
  return (
    <AddressCombobox
      {...props}
      readOnly={readOnly}
      text={value}
      onChange={onChange}
      onClear={() => onChange("")}
      schemes={schemes}
      message={error}
      suggestions={{
        scheme: schemes.map((scheme) => ({ value: scheme })),
        host: readOnlyParts.includes("host")
          ? [{ value: controlled.host }]
          : hostSuggestions.map((candidate) => ({
              ...candidate,
              value:
                hostSuffix &&
                !candidate.value
                  .toLowerCase()
                  .endsWith(`.${hostSuffix.toLowerCase()}`)
                  ? `${candidate.value}.${hostSuffix}`
                  : candidate.value,
            })),
        port: readOnlyParts.includes("port")
          ? [{ value: controlled.port }]
          : portSuggestions,
        path: showPath ? pathSuggestions : [],
      }}
    />
  )
}

export function AddressHostInput({
  value,
  onChange,
  suggestions = [],
  error,
  ...props
}: {
  id: string
  label: string
  hideLabel?: boolean
  value: string
  onChange(value: string): void
  disabled?: boolean
  suggestions?: AddressSuggestion[]
  error?: string
}) {
  return (
    <AddressCombobox
      {...props}
      text={value}
      onChange={onChange}
      suggestions={{ host: suggestions }}
      hostOnly
      message={error}
    />
  )
}
