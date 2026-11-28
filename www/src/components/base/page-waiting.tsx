import { useTranslation } from "react-i18next"
import { BrandLogo } from "@/components/brand-logo"
import { cn } from "@/lib/utils"

export function PageWaiting({ className }: { className?: string }) {
  const { t } = useTranslation()

  return (
    <div role="status" className={cn("grid place-items-center", className)}>
      <BrandLogo animation="waiting" className="size-12" />
      <span className="sr-only">{t("common.loading")}</span>
    </div>
  )
}
