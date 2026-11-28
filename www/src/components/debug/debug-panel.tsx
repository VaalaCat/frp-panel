import type { ComponentProps, ReactNode } from "react"
import { useTranslation } from "react-i18next"
import { StatusBadge } from "@/components/base/status-badge"
import { Button } from "@/components/ui/button"
import { Separator } from "@/components/ui/separator"
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@/components/ui/tooltip"
import type { DebugConnection } from "@/lib/debug-logs"
import { cn } from "@/lib/utils"

export function DebugPanelAction({
  label,
  disabledReason,
  className,
  ...props
}: Omit<
  ComponentProps<typeof Button>,
  "variant" | "size" | "title" | "aria-label"
> & { label: string; disabledReason?: string }) {
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <Button
            {...props}
            variant="ghost"
            size="icon"
            focusableWhenDisabled
            aria-label={label}
            aria-description={props.disabled ? disabledReason : undefined}
            className={cn(
              "aria-pressed:bg-muted aria-disabled:opacity-50",
              className
            )}
          />
        }
      />
      <TooltipContent className="flex-col items-start text-ui">
        <span>{label}</span>
        {props.disabled && disabledReason && (
          <span className="opacity-80">{disabledReason}</span>
        )}
      </TooltipContent>
    </Tooltip>
  )
}

export function DebugPanel({
  name,
  connection,
  filters,
  actions,
  footer,
  message,
  children,
}: {
  name: string
  connection: DebugConnection
  filters?: ReactNode
  actions: ReactNode
  footer: ReactNode
  message?: ReactNode
  children: ReactNode
}) {
  const { t } = useTranslation()
  return (
    <section
      className="debug-panel flex h-full min-h-0 min-w-0 flex-col text-table"
      aria-label={name}
    >
      <div className="debug-panel-toolbar flex h-10 shrink-0 items-center gap-1 overflow-x-auto p-1">
        <StatusBadge
          className="h-8 px-2.5"
          tone={
            connection === "connected"
              ? "success"
              : connection === "connecting"
                ? "warning"
                : connection === "error"
                  ? "destructive"
                  : "neutral"
          }
        >
          {t(`debug.status.${connection}`)}
        </StatusBadge>
        {filters}
        <div className="ml-auto flex shrink-0 items-center gap-1">
          {actions}
        </div>
      </div>
      <Separator className="relative -mb-px" aria-hidden="true" />
      {message}
      {children}
      <div className="flex min-h-6 shrink-0 items-center justify-between gap-2 border-t px-2 text-ui color-muted">
        {footer}
      </div>
    </section>
  )
}
