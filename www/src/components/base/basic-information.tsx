import type { ReactNode } from "react"
import { cn } from "@/lib/utils"

export function InformationFields({ children }: { children: ReactNode }) {
  return (
    <div className="@container min-w-0">
      <dl className="grid min-w-0 gap-4 @min-[30rem]:grid-cols-2">
        {children}
      </dl>
    </div>
  )
}

export function InformationField({
  label,
  children,
  className,
}: {
  label: string
  children: ReactNode
  className?: string
}) {
  return (
    <div className={cn("flex min-w-0 flex-col gap-2", className)}>
      <dt className="text-ui color-muted">{label}</dt>
      <dd className="min-w-0 text-table wrap-anywhere [&>*]:align-top">
        {children}
      </dd>
    </div>
  )
}
