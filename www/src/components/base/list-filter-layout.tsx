import type { ReactNode } from "react"

export function ListFilterLayout({
  children,
  actions,
}: {
  children: ReactNode
  actions?: ReactNode
}) {
  return (
    <div className="flex w-full min-w-0 flex-wrap items-end gap-3">
      <div className="flex w-full min-w-0 flex-wrap items-end gap-3 sm:w-auto sm:flex-1 [&_[data-slot=field-label]]:sr-only [&>*]:w-full [&>*]:min-w-0 sm:[&>*]:w-64">
        {children}
      </div>
      {actions && (
        <div className="ml-auto flex flex-wrap items-center gap-2">
          {actions}
        </div>
      )}
    </div>
  )
}
