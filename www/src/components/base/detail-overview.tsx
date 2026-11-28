import { useId, type ReactNode } from "react"
import { useTranslation } from "react-i18next"
import { ChevronDownIcon } from "lucide-react"
import { cn } from "@/lib/utils"
import { Button } from "@/components/ui/button"
import {
  Card,
  CardHeader,
  CardTitle,
  CardContent,
  CardAction,
} from "@/components/ui/card"
import {
  Collapsible,
  CollapsibleTrigger,
  CollapsibleContent,
} from "@/components/ui/collapsible"

export function OverviewLayout({
  children,
  aside,
  balanced = false,
}: {
  children: ReactNode
  aside: ReactNode
  balanced?: boolean
}) {
  return (
    <div
      className={cn(
        "grid min-w-0 gap-4",
        balanced
          ? "items-stretch lg:grid-cols-2 [&>div>[data-slot=card]]:flex-1"
          : "items-start lg:grid-cols-[minmax(0,2fr)_minmax(0,1fr)]"
      )}
    >
      <div className="flex min-w-0 flex-col gap-4">{children}</div>
      <div className="flex min-w-0 flex-col gap-4">{aside}</div>
    </div>
  )
}

export function OverviewSection({
  title,
  actions,
  children,
}: {
  title: string
  actions?: ReactNode
  children: ReactNode
}) {
  const titleId = useId()
  return (
    <Card className="min-w-0" role="region" aria-labelledby={titleId}>
      <CardHeader className="max-sm:has-data-[slot=card-action]:grid-cols-1">
        <CardTitle className="text-section">
          <h2 id={titleId} className="text-section">
            {title}
          </h2>
        </CardTitle>
        {actions && (
          <CardAction className="flex flex-wrap gap-2 max-sm:col-start-1 max-sm:row-span-1 max-sm:row-start-2 max-sm:justify-self-start">
            {actions}
          </CardAction>
        )}
      </CardHeader>
      <CardContent className="flex min-w-0 flex-col gap-4 text-table">
        {children}
      </CardContent>
    </Card>
  )
}

export function ResourceDetails({ children }: { children: ReactNode }) {
  const { t } = useTranslation()
  return (
    <Collapsible>
      <Card className="min-w-0">
        <CardHeader>
          <h2 className="text-section">
            <CollapsibleTrigger
              render={
                <Button
                  variant="ghost"
                  className="w-full justify-between text-section"
                />
              }
            >
              {t("common.resourceDetails")}
              <ChevronDownIcon
                data-icon="inline-end"
                className="in-aria-expanded:rotate-180"
              />
            </CollapsibleTrigger>
          </h2>
        </CardHeader>
        <CollapsibleContent>
          <CardContent className="flex min-w-0 flex-col gap-4 text-table">
            {children}
          </CardContent>
        </CollapsibleContent>
      </Card>
    </Collapsible>
  )
}
