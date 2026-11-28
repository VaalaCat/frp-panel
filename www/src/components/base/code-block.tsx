import { CopyButton } from "@/components/base/copy-button"

export function CodeBlock({
  value,
  displayValue,
  label,
  description,
  copyLabel,
}: {
  value: string
  displayValue?: string
  label: string
  description?: string
  copyLabel: string
}) {
  return (
    <div className="flex min-w-0 flex-col gap-2 rounded-md border p-4">
      <div className="flex items-center justify-between gap-2">
        <div className="flex min-w-0 flex-wrap items-center gap-x-2 text-ui color-muted">
          <span>{label}</span>
          {description && <span>{description}</span>}
        </div>
        <CopyButton value={value} label={copyLabel} />
      </div>
      <pre
        className="min-w-0 overflow-x-auto text-ui wrap-anywhere whitespace-pre-wrap"
        aria-label={label}
      >
        <code>{displayValue ?? value}</code>
      </pre>
    </div>
  )
}
