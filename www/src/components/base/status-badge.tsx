import type { ReactNode } from "react"
import { useTranslation } from "react-i18next"
import { cn, updateOverflowTitle } from "@/lib/utils"
import {
  statusLines,
  type ResourceStatus,
  type StatusTone,
} from "@/lib/resource-status"
import { Badge } from "@/components/ui/badge"
import {
  Tooltip,
  TooltipTrigger,
  TooltipContent,
} from "@/components/ui/tooltip"

export function StatusBadge({
  tone,
  confirmed = true,
  children,
  description,
  className,
}: {
  tone: StatusTone
  /** false：状态未确认，状态点只画边框。 */
  confirmed?: boolean
  children: ReactNode
  description?: ReactNode
  className?: string
}) {
  const badge = (
    <Badge
      variant="outline"
      className={cn("text-ui", className)}
      data-status-tone={tone}
      data-status-confirmed={confirmed}
    >
      <span
        aria-hidden="true"
        className={cn(
          "size-1.5 shrink-0 rounded-full border border-current",
          confirmed && "bg-current"
        )}
      />
      {children}
    </Badge>
  )
  if (!description) return badge
  return (
    <Tooltip>
      <TooltipTrigger
        render={<span tabIndex={0} className="inline-flex cursor-help" />}
      >
        {badge}
      </TooltipTrigger>
      <TooltipContent
        className="flex-col items-start text-ui wrap-anywhere"
        side="left"
      >
        {description}
      </TooltipContent>
    </Tooltip>
  )
}

export function ResourceStatusBadge({
  status,
  details,
  inline = false,
  className,
}: {
  status: ResourceStatus
  /** 追加在明细后面，例如报告时间、版本；每行用一个 <p>。 */
  details?: ReactNode
  /** 明细显示在徽标右侧，不放进 tooltip。 */
  inline?: boolean
  className?: string
}) {
  const { t } = useTranslation()
  // 徽标已经显示标签，tooltip 和行内只放明细。
  const lines = statusLines(status, t).slice(1)
  const description =
    lines.length > 0 || details ? (
      <>
        {lines.map((line, index) => (
          <p key={index}>{line}</p>
        ))}
        {details}
      </>
    ) : undefined
  const badge = (
    <StatusBadge
      tone={status.tone}
      confirmed={status.confirmed}
      description={inline ? undefined : description}
      className={cn(inline && description && "max-w-1/2", className)}
    >
      <span
        className="truncate"
        onMouseEnter={updateOverflowTitle}
        onFocus={updateOverflowTitle}
      >
        {t(status.labelKey)}
      </span>
    </StatusBadge>
  )
  if (!inline || !description) return badge
  return (
    <div className="flex min-w-0 items-baseline gap-2">
      {badge}
      <div className="min-w-0 flex-1 text-ui wrap-anywhere">{description}</div>
    </div>
  )
}
