import type { ReactNode } from "react"
import { useTranslation } from "react-i18next"
import { cn } from "@/lib/utils"
import type { ResourceStatus } from "@/lib/resource-status"
import { Button } from "@/components/ui/button"
import {
  Popover,
  PopoverTrigger,
  PopoverContent,
  PopoverTitle,
} from "@/components/ui/popover"

export function WorkerResourceIndicators({
  title,
  icon,
  entries,
  emptyLabel,
  onOpenChange,
}: {
  title: string
  onOpenChange?: (open: boolean) => void
  icon: ReactNode
  emptyLabel: string
  entries: {
    id: string
    status: ResourceStatus
    description: ReactNode
  }[]
}) {
  const { t } = useTranslation()
  if (entries.length === 0)
    return <span className="text-ui color-muted">{emptyLabel}</span>
  return (
    <Popover onOpenChange={onOpenChange}>
      <PopoverTrigger
        openOnHover
        delay={200}
        aria-label={t("worker.resourceDetails", {
          title,
          count: entries.length,
        })}
        render={
          <Button variant="outline" size="sm" className="h-6 gap-1.5 px-2" />
        }
      >
        <span className="flex items-center gap-1" aria-hidden="true">
          {entries.slice(0, 3).map((entry) => (
            <i
              key={entry.id}
              data-status-tone={entry.status.tone}
              data-status-confirmed={entry.status.confirmed}
              className={cn(
                "size-2 border border-current",
                entry.status.confirmed && "bg-current"
              )}
            />
          ))}
        </span>
        {icon}
        {entries.length > 3 && (
          <span className="text-ui color-muted">+{entries.length - 3}</span>
        )}
      </PopoverTrigger>
      <PopoverContent
        align="start"
        className="max-h-80 w-96 max-w-[calc(100vw-2rem)] gap-3 overflow-y-auto p-3 text-table"
      >
        <PopoverTitle className="text-section">{title}</PopoverTitle>
        <ul className="flex min-w-0 flex-col gap-3 divide-y">
          {entries.map((entry) => (
            <li
              key={entry.id}
              className="flex min-w-0 flex-col gap-1 pt-3 first:pt-0"
            >
              {entry.description}
            </li>
          ))}
        </ul>
      </PopoverContent>
    </Popover>
  )
}
