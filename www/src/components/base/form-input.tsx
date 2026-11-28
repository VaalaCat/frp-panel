import { useId, type ComponentProps, type ReactNode } from "react"
import { FieldTooltip } from "./field-tooltip"
import { Input } from "@/components/ui/input"
import { Field, FieldLabel, FieldDescription } from "@/components/ui/field"
export function FormInput({
  label,
  action,
  error,
  notice,
  className,
  description,
  ...props
}: ComponentProps<typeof Input> & {
  label: string
  action?: ReactNode
  error?: string
  notice?: string
  description?: ReactNode
}) {
  const descriptionId = useId()
  return (
    <Field
      className={className}
      data-disabled={props.disabled}
      data-invalid={!!error || props["aria-invalid"]}
    >
      <FieldLabel className="text-ui" htmlFor={props.id}>
        {label}
      </FieldLabel>
      <div className="flex min-w-0 items-center gap-2">
        <FieldTooltip
          message={error ?? notice}
          severity={error ? "error" : "notice"}
          focusOnly={!error}
        >
          <Input
            {...props}
            aria-describedby={
              [props["aria-describedby"], description && descriptionId]
                .filter(Boolean)
                .join(" ") || undefined
            }
          />
        </FieldTooltip>
        {action}
      </div>
      {description && (
        <FieldDescription className="text-ui" id={descriptionId}>
          {description}
        </FieldDescription>
      )}
    </Field>
  )
}
