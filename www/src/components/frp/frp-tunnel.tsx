import { useTranslation } from "react-i18next"
import { parseAddress } from "@/lib/address"
import {
  Tooltip,
  TooltipTrigger,
  TooltipContent,
} from "@/components/ui/tooltip"

export function FRPTunnel({ url }: { url: string }) {
  const { t } = useTranslation()
  if (!url) return <span>—</span>
  return (
    <Tooltip>
      <TooltipTrigger
        render={<span tabIndex={0} className="cursor-help whitespace-nowrap" />}
      >
        {parseAddress(url).scheme.toUpperCase()}
      </TooltipTrigger>
      <TooltipContent className="text-ui" side="left">
        <div className="flex min-w-0 flex-col gap-1 text-left">
          <p className="wrap-anywhere">{url}</p>
          <p className="opacity-80">{t("service.tunnelHint")}</p>
        </div>
      </TooltipContent>
    </Tooltip>
  )
}
