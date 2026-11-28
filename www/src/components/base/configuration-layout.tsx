import { Children, useState, type ReactNode } from "react"
import { useTranslation } from "react-i18next"
import { ChevronRightIcon, CircleIcon } from "lucide-react"
import {
  Collapsible,
  CollapsibleTrigger,
  CollapsibleContent,
} from "@/components/ui/collapsible"
import { FieldSet, FieldLegend, FieldGroup } from "@/components/ui/field"
import { Separator } from "@/components/ui/separator"
import { Button } from "@/components/ui/button"
import { cn } from "@/lib/utils"

export function ConfigurationLayout({
  title,
  actions,
  children,
  footer,
  summary,
  configured,
  defaultOpen = true,
  open,
  onOpenChange,
}: {
  title: ReactNode
  actions?: ReactNode
  children?: ReactNode
  footer?: ReactNode
  summary?: ReactNode
  configured?: boolean
  defaultOpen?: boolean
  open?: boolean
  onOpenChange?: (open: boolean) => void
}) {
  const { t } = useTranslation()
  const [localOpen, setLocalOpen] = useState(defaultOpen)
  const expanded = open ?? localOpen
  const hasBody = Children.toArray(children).length > 0 || !!footer
  return (
    <Collapsible
      open={expanded}
      onOpenChange={(next) => {
        setLocalOpen(next)
        onOpenChange?.(next)
      }}
      className="configuration-section min-w-0 border"
    >
      <FieldSet className="min-w-0 gap-0">
        <FieldLegend className="sr-only">{title}</FieldLegend>
        <div className="flex w-full items-center gap-2 p-3">
          {hasBody ? (
            <CollapsibleTrigger
              render={
                <Button
                  type="button"
                  variant="ghost"
                  size="sm"
                  className="configuration-trigger h-auto min-w-0 justify-start p-0 text-ui font-medium"
                />
              }
            >
              <ChevronRightIcon
                className={cn(
                  "shrink-0 transition-transform",
                  expanded && "rotate-90"
                )}
              />
              <span className="truncate">{title}</span>
            </CollapsibleTrigger>
          ) : (
            <span className="min-w-0 truncate text-ui font-medium">
              {title}
            </span>
          )}
          <div className="ml-auto flex min-w-0 items-center gap-2">
            {actions && (
              <div className="flex shrink-0 items-center gap-2">{actions}</div>
            )}
            {summary && (
              <span className="truncate text-ui color-muted">{summary}</span>
            )}
            {configured !== undefined && (
              <CircleIcon
                data-configured={configured}
                role="img"
                aria-label={t(
                  configured
                    ? "configuration.configured"
                    : "configuration.empty"
                )}
                className={cn(
                  "size-2 shrink-0 text-muted-foreground",
                  configured && "fill-foreground text-foreground"
                )}
              />
            )}
          </div>
        </div>
        {hasBody && (
          <CollapsibleContent
            keepMounted
            className="min-w-0 [&[hidden]]:hidden"
          >
            <Separator />
            <FieldGroup className="gap-3 p-3 [&_[data-slot=field-group]]:gap-3 [&_[data-slot=field]]:gap-1.5">
              {children}
              {footer && (
                <div className="flex flex-wrap justify-end gap-2">{footer}</div>
              )}
            </FieldGroup>
          </CollapsibleContent>
        )}
      </FieldSet>
    </Collapsible>
  )
}
